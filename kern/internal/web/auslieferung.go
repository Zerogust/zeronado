package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

// Die Oberfläche steckt im Programm und ändert sich zur Laufzeit nicht. Sie
// wird einmal gepackt, danach fragt der Browser nur noch, ob seine Fassung
// noch stimmt.

type datei struct {
	roh, gepackt []byte
	art, marke   string
}

func dateien(f fs.FS) http.Handler {
	alle := map[string]datei{}
	err := fs.WalkDir(f, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		roh, err := fs.ReadFile(f, p)
		if err != nil {
			return err
		}
		art := mime.TypeByExtension(path.Ext(p))
		// Auf manchen Systemen verbiegt die Registry diese Angaben.
		switch path.Ext(p) {
		case ".js":
			art = "text/javascript; charset=utf-8"
		case ".css":
			art = "text/css; charset=utf-8"
		case ".webmanifest":
			art = "application/manifest+json"
		}
		x := datei{roh: roh, art: art}
		if g := packe(roh, gzip.BestCompression); len(g) < len(roh)*9/10 {
			x.gepackt = g
		}
		h := sha256.Sum256(roh)
		x.marke = hex.EncodeToString(h[:8])
		alle["/"+p] = x
		return nil
	})
	if err != nil {
		panic(err)
	}
	alle["/"] = alle["/index.html"]
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		x, ok := alle[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Hier gibt es nur etwas zu lesen.", http.StatusMethodNotAllowed)
			return
		}
		h, inhalt, marke := w.Header(), x.roh, x.marke
		h.Set("Content-Type", x.art)
		h.Set("Vary", "Accept-Encoding")
		if x.gepackt != nil && nimmtGzip(r) {
			h.Set("Content-Encoding", "gzip")
			inhalt, marke = x.gepackt, marke+"g"
		}
		h.Set("ETag", `"`+marke+`"`)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(inhalt))
	})
}

func nimmtGzip(r *http.Request) bool {
	for t := range strings.SplitSeq(r.Header.Get("Accept-Encoding"), ",") {
		n, q, _ := strings.Cut(strings.TrimSpace(t), ";")
		if n == "gzip" && strings.TrimLeft(strings.TrimSpace(q), "q=0.") != "" || n == "gzip" && q == "" {
			return true
		}
	}
	return false
}

func packe(b []byte, stufe int) []byte {
	var aus bytes.Buffer
	z, _ := gzip.NewWriterLevel(&aus, stufe)
	_, _ = z.Write(b)
	_ = z.Close()
	return aus.Bytes()
}

// packer kennzeichnet, dass der Browser gepackte Antworten annimmt.
type packer struct{ http.ResponseWriter }

func (p packer) Unwrap() http.ResponseWriter { return p.ResponseWriter }

func schreibeJSON(w http.ResponseWriter, status int, aus any) {
	var b bytes.Buffer
	_ = json.NewEncoder(&b).Encode(aus)
	h, inhalt := w.Header(), b.Bytes()
	h.Set("Content-Type", "application/json; charset=utf-8")
	if _, ok := w.(packer); ok && len(inhalt) > 2000 {
		h.Set("Content-Encoding", "gzip")
		h.Set("Vary", "Accept-Encoding")
		inhalt = packe(inhalt, gzip.BestSpeed)
	}
	w.WriteHeader(status)
	_, _ = w.Write(inhalt)
}
