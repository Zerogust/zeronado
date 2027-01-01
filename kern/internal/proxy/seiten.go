package proxy

import (
	"bytes"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/netip"
	"strconv"
)

// Sperre beschreibt eine blockierte Seite für die Sperrseite. Host und Grund
// können von außen stammen und müssen in HTML maskiert werden.
type Sperre struct {
	Geraet netip.Addr
	Host   string
	Grund  string
	Code   string
}

type seitenText struct{ Titel, Host, Text string }

var vorlage = template.Must(template.New("").Parse(`<!doctype html>
<html lang="de"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.Titel}}</title>
<style>:root{color-scheme:light dark}body{font:16px/1.5 system-ui,sans-serif;max-width:34rem;margin:18vh auto 0;padding:0 1.25rem}h1{font-size:1.4rem;margin:0 0 .25rem}p{margin:.5rem 0}.h{opacity:.7;overflow-wrap:anywhere}</style>
<h1>{{.Titel}}</h1><p class="h">{{.Host}}</p><p>{{.Text}}</p></html>
`))

func baue(s seitenText) []byte {
	var b bytes.Buffer
	_ = vorlage.Execute(&b, s)
	return b.Bytes()
}

// zeige schickt eine Seite. Für Bilder, Skripte und anderes bleibt sie leer.
func zeige(w http.ResponseWriter, typ typen, status int, s seitenText) {
	if typ != tDokument {
		w.WriteHeader(status)
		return
	}
	schicke(w, status, baue(s))
}

func schicke(w http.ResponseWriter, status int, html []byte) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; frame-ancestors 'none'")
	w.WriteHeader(status)
	_, _ = w.Write(html)
}

func (d *Dienst) sperre(w http.ResponseWriter, v *vorgang, grund, code string) {
	if v.typ != tDokument {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s := Sperre{v.ip, v.u.Hostname(), grund, code}
	if d.Sperrseite != nil {
		if html := d.Sperrseite(s); len(html) > 0 {
			schicke(w, http.StatusForbidden, html)
			return
		}
	}
	text := "Der Webfilter in deinem Netz hat diese Seite blockiert."
	if grund != "" {
		text += " Grund: " + grund
	}
	schicke(w, http.StatusForbidden, baue(seitenText{"Diese Seite ist blockiert", s.Host, text}))
}

// direkt beantwortet Aufrufe, die an den Proxy selbst gehen.
func (d *Dienst) direkt(w http.ResponseWriter, r *http.Request) {
	art, inhalt := "", []byte(nil)
	switch r.URL.Path {
	case "/proxy.pac", "/wpad.dat":
		if p := d.PAC(r.Host); p != "" {
			art, inhalt = "application/x-ns-proxy-autoconfig", []byte(p)
		}
	case "/zertifikat.pem":
		art, inhalt = "application/x-pem-file", d.ZertifikatPEM()
	case "/zertifikat.crt":
		art, inhalt = "application/x-x509-ca-cert", d.ZertifikatDER()
	}
	if inhalt == nil || r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", art)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(inhalt)))
	_, _ = w.Write(inhalt)
}

// PAC liefert die Datei für die automatische Proxy-Einstellung im Gerät.
// aufruf ist der Name, unter dem das Gerät den Server erreicht. Er zählt nur,
// wenn in den Einstellungen kein Server steht. Ist der Proxy nicht erreichbar,
// geht das Gerät direkt ins Internet.
func (d *Dienst) PAC(aufruf string) string {
	e := d.e.Load()
	if e.Server != "" {
		aufruf = e.Server
	}
	host, _, ok := teile(aufruf, "1")
	if !ok {
		return ""
	}
	d.mu.Lock()
	port := strconv.Itoa(d.port)
	d.mu.Unlock()
	if port == "0" {
		_, port, _ = net.SplitHostPort(e.Adresse)
	}
	return fmt.Sprintf(`function FindProxyForURL(url, host) {
  if (isPlainHostName(host) || /(^|\.)(local|lan|home|internal|fritz\.box|home\.arpa)$/i.test(host) ||
      /^(127|10|169\.254|192\.168|172\.(1[6-9]|2\d|3[01]))\.[\d.]+$/.test(host) || host.indexOf(":") >= 0)
    return "DIRECT";
  return "PROXY %s; DIRECT";
}
`, net.JoinHostPort(host, port))
}
