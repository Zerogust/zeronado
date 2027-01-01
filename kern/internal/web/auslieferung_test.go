package web

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestAuslieferung(t *testing.T) {
	js := strings.Repeat("const a = 1;\n", 300)
	h := dateien(fstest.MapFS{"index.html": {Data: []byte("<p>hallo")}, "app.js": {Data: []byte(js)}})
	hole := func(weg, gzipKopf, marke string) *http.Response {
		r := httptest.NewRequest("GET", weg, nil)
		r.Header.Set("Accept-Encoding", gzipKopf)
		if marke != "" {
			r.Header.Set("If-None-Match", marke)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Result()
	}
	a := hole("/app.js", "gzip, br", "")
	z, err := gzip.NewReader(a.Body)
	if err != nil || a.Header.Get("Content-Encoding") != "gzip" || !strings.HasPrefix(a.Header.Get("Content-Type"), "text/javascript") {
		t.Fatal(err, a.Header)
	}
	if b, _ := io.ReadAll(z); string(b) != js {
		t.Error("Inhalt verändert")
	}
	if b := hole("/app.js", "gzip", a.Header.Get("ETag")); b.StatusCode != 304 {
		t.Error(b.StatusCode)
	}
	for _, k := range []string{"", "gzip;q=0", "br"} {
		if b := hole("/app.js", k, ""); b.Header.Get("Content-Encoding") != "" || b.Header.Get("ETag") == a.Header.Get("ETag") {
			t.Error(k, b.Header)
		}
	}
	if b := hole("/", "", ""); b.StatusCode != 200 || !strings.HasPrefix(b.Header.Get("Content-Type"), "text/html") {
		t.Error(b.Status, b.Header)
	}
	if b := hole("/gibtsnicht", "", ""); b.StatusCode != 404 {
		t.Error(b.Status)
	}
}
