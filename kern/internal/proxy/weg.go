package proxy

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxKopf     = 64 << 10
	kopfZeit    = 10 * time.Second
	ruheZeit    = 10 * time.Minute // Tunnel ohne jeden Verkehr
	schreibZeit = 2 * time.Minute  // Gegenstelle nimmt nichts ab
)

type ctxLeitung struct{}
type ctxVorgang struct{}

// vorgang begleitet eine weitergeleitete Anfrage.
type vorgang struct {
	ip  netip.Addr
	typ typen
	u   *url.URL
}

func (d *Dienst) baueWeg() {
	d.transport = &http.Transport{
		// Kein Proxy aus der Umgebung und kein eigenes Entpacken.
		Proxy: nil, DisableCompression: true, DialContext: d.waehle, ForceAttemptHTTP2: true,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 5 * time.Minute, ExpectContinueTimeout: time.Second,
		MaxIdleConns: 200, MaxIdleConnsPerHost: 8, IdleConnTimeout: 90 * time.Second, MaxResponseHeaderBytes: 4 * maxKopf,
	}
	// ReverseProxy entfernt die Kopfzeilen, die nur bis zum nächsten Rechner
	// gelten, und reicht WebSocket durch.
	d.rueck = &httputil.ReverseProxy{
		Transport: d.transport,
		ErrorLog:  log.New(io.Discard, "", 0),
		Rewrite: func(p *httputil.ProxyRequest) {
			v := p.In.Context().Value(ctxVorgang{}).(*vorgang)
			p.Out.URL.Scheme, p.Out.URL.Host = v.u.Scheme, v.u.Host
			p.Out.URL.RawQuery = p.In.URL.RawQuery
			p.Out.Host = p.In.Host
			ohneVerbindungsAnmeldung(p.Out.Header, "Authorization")
		},
		ModifyResponse: func(a *http.Response) error {
			v := a.Request.Context().Value(ctxVorgang{}).(*vorgang)
			// Sonst wechselt der Browser zu HTTP/3 am Proxy vorbei.
			a.Header.Del("Alt-Svc")
			ohneVerbindungsAnmeldung(a.Header, "Www-Authenticate")
			d.notiere(v.ip, a.Request.Method, v.u, Erlaubt)
			return nil
		},
		ErrorHandler: d.gescheitert,
	}
}

// ohneVerbindungsAnmeldung entfernt NTLM und Negotiate. Beide melden die ganze
// Verbindung an, und die benutzt der Proxy danach auch für andere Geräte.
func ohneVerbindungsAnmeldung(h http.Header, name string) {
	neu := slices.DeleteFunc(slices.Clone(h.Values(name)), func(s string) bool {
		art, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(s)), " ")
		return strings.HasPrefix(art, "ntlm") || strings.HasPrefix(art, "negotiate")
	})
	if h.Del(name); len(neu) > 0 {
		h[name] = neu
	}
}

func (d *Dienst) aussenServer(l *log.Logger) *http.Server {
	return &http.Server{
		Handler: http.HandlerFunc(d.aussen), ErrorLog: l,
		ReadHeaderTimeout: kopfZeit, IdleTimeout: ruheZeit, MaxHeaderBytes: maxKopf,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, ctxLeitung{}, c)
		},
	}
}

// innenServer spricht mit dem Browser innerhalb geöffneter Verbindungen, auch
// über HTTP/2.
func (d *Dienst) innenServer(l *log.Logger) *http.Server {
	return &http.Server{
		Handler: http.HandlerFunc(d.innenAnfrage), ErrorLog: l,
		ReadHeaderTimeout: kopfZeit, IdleTimeout: ruheZeit, MaxHeaderBytes: maxKopf,
		HTTP2: &http.HTTP2Config{MaxConcurrentStreams: 100},
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, ctxLeitung{}, c.(*tls.Conn).NetConn())
		},
	}
}

// aussen nimmt alles entgegen, was am Port ankommt.
func (d *Dienst) aussen(w http.ResponseWriter, r *http.Request) {
	l := r.Context().Value(ctxLeitung{}).(*leitung)
	w = &schreiber{w, http.NewResponseController(w)}
	switch {
	case !d.erlaubt(l.ip):
		w.Header().Set("Connection", "close")
		d.lehneAb(w, l.ip, r.Method, nil, "Dieses Gerät darf den Webfilter nicht benutzen.")
	case r.Method == http.MethodConnect:
		d.verbinde(w, r, l)
	case !r.URL.IsAbs():
		d.direkt(w, r)
	case r.URL.Scheme != "http":
		http.Error(w, "Nur http:// und CONNECT werden unterstützt.", http.StatusBadRequest)
	default:
		host, port, ok := teile(r.Host, "80")
		if !ok {
			http.Error(w, "Ungültige Adresse.", http.StatusBadRequest)
			return
		}
		// Niedrige Ports gehören anderen Diensten, etwa der Post auf 25.
		if n, _ := strconv.Atoi(port); n != 80 && n < 1024 && !slices.Contains(d.e.Load().Ports, n) {
			d.lehneAb(w, l.ip, r.Method, &url.URL{Host: host, Path: r.URL.Path}, "Dieser Port ist nicht erlaubt.")
			return
		}
		d.leite(w, r, l.ip, "http", host, port)
	}
}

// innenAnfrage bearbeitet eine Anfrage aus einer geöffneten Verbindung.
func (d *Dienst) innenAnfrage(w http.ResponseWriter, r *http.Request) {
	l := r.Context().Value(ctxLeitung{}).(*leitung)
	w = &schreiber{w, http.NewResponseController(w)}
	// Wurde die Freigabe inzwischen zurückgenommen, liest hier niemand mehr mit.
	if !d.erlaubt(l.ip) || !d.oeffnet(l.ip, l.host, l.port) {
		_ = l.Close()
		return
	}
	// Der Name muss zu dem passen, was beim Öffnen geprüft wurde.
	host, port, ok := teile(r.Host, "443")
	if !ok || host != l.host || port != l.port {
		http.Error(w, "Falscher Server.", http.StatusMisdirectedRequest)
		return
	}
	d.leite(w, r, l.ip, "https", host, port)
}

// leite prüft eine lesbare Anfrage und gibt sie weiter.
func (d *Dienst) leite(w http.ResponseWriter, r *http.Request, ip netip.Addr, schema, host, port string) {
	if r.Method == http.MethodTrace || r.Method == http.MethodConnect || r.URL.Path != "" && r.URL.Path[0] != '/' {
		http.Error(w, "Nicht unterstützt.", http.StatusMethodNotAllowed)
		return
	}
	d.anfragen.Add(1)
	v := &vorgang{ip: ip, typ: typVon(r), u: &url.URL{Scheme: schema, Host: hostPort(schema, host, port), Path: r.URL.Path, RawPath: r.URL.RawPath, RawQuery: r.URL.RawQuery}}
	seite := host
	if v.typ != tDokument {
		seite = seiteVon(r)
	}
	if block, grund, code := d.blockt(ip, v.u, v.typ, seite, herkunft(r)); block {
		d.blockiert.Add(1)
		d.notiere(ip, r.Method, v.u, Blockiert)
		d.sperre(w, v, grund, code)
		return
	}
	d.rueck.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxVorgang{}, v)))
}

func hostPort(schema, host, port string) string {
	if schema == "http" && port == "80" || schema == "https" && port == "443" {
		if strings.Contains(host, ":") {
			return "[" + host + "]"
		}
		return host
	}
	return net.JoinHostPort(host, port)
}

func (d *Dienst) blockt(ip netip.Addr, u *url.URL, typ typen, seite string, fremd int8) (bool, string, string) {
	if d.Pruefe != nil {
		k := *u
		if b, grund, code := d.Pruefe(ip, &k); b {
			return true, grund, code
		}
	}
	if w := d.regeln.Load(); w != nil {
		a := neueAnfrage(u, typ, seite)
		if a.fremd == 0 {
			a.fremd = fremd
		}
		if r := w.pruefe(a); r != "" {
			return true, "Filterregel " + r, "regel"
		}
	}
	return false, "", ""
}

// verbinde bearbeitet CONNECT: durchreichen oder öffnen.
func (d *Dienst) verbinde(w http.ResponseWriter, r *http.Request, l *leitung) {
	d.anfragen.Add(1)
	host, port, ok := teile(r.Host, "443")
	if !ok {
		http.Error(w, "Ungültige Adresse.", http.StatusBadRequest)
		return
	}
	u := &url.URL{Scheme: "https", Host: hostPort("https", host, port), Path: "/"}
	if n, _ := strconv.Atoi(port); n != 443 && !slices.Contains(d.e.Load().Ports, n) {
		d.lehneAb(w, l.ip, r.Method, u, "Dieser Port ist nicht erlaubt.")
		return
	}
	if d.oeffnet(l.ip, host, port) {
		d.oeffne(w, l, host, port)
		return
	}
	if block, _, _ := d.blockt(l.ip, u, tDokument, host, 0); block {
		// Ohne Öffnen lässt sich keine Sperrseite zeigen.
		d.blockiert.Add(1)
		d.notiere(l.ip, r.Method, u, Blockiert)
		http.Error(w, "Vom Webfilter blockiert.", http.StatusForbidden)
		return
	}
	ziel, err := d.waehle(r.Context(), "tcp", net.JoinHostPort(host, port))
	if errors.Is(err, errZiel) {
		d.lehneAb(w, l.ip, r.Method, u, "Dieses Ziel ist über den Webfilter nicht erreichbar.")
		return
	}
	if err != nil {
		d.fehlerZahl.Add(1)
		d.notiere(l.ip, r.Method, u, Gescheitert)
		http.Error(w, "Der Server ist nicht erreichbar.", http.StatusBadGateway)
		return
	}
	defer ziel.Close()
	if !uebernimm(w, l) {
		return
	}
	defer l.Close()
	d.durch.Add(1)
	d.notiere(l.ip, r.Method, u, Durchgereicht)
	verbinde(l, ziel)
}

// uebernimm löst die Verbindung vom Server und bestätigt CONNECT.
func uebernimm(w http.ResponseWriter, l *leitung) bool {
	_, puffer, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return false
	}
	if n := puffer.Reader.Buffered(); n > 0 {
		b, _ := puffer.Reader.Peek(n)
		l.rest = &vorab{slices.Clone(b)}
	}
	_ = l.SetDeadline(time.Now().Add(kopfZeit))
	_, err = io.WriteString(l, "HTTP/1.1 200 Connection established\r\n\r\n")
	_ = l.SetDeadline(time.Time{})
	if err != nil {
		_ = l.Close()
	}
	return err == nil
}

func (d *Dienst) oeffne(w http.ResponseWriter, l *leitung, host, port string) {
	zert, err := d.stelle.zertifikat(host)
	d.mu.Lock()
	innen := d.innen
	d.mu.Unlock()
	if err != nil || innen == nil {
		d.fehlerZahl.Add(1)
		http.Error(w, "Die Verbindung lässt sich nicht öffnen.", http.StatusInternalServerError)
		return
	}
	if !uebernimm(w, l) {
		return
	}
	d.mu.Lock()
	l.host, l.port = host, port
	d.mu.Unlock()
	d.geoeffnet.Add(1)
	innen.gib(tls.Server(l, &tls.Config{
		MinVersion: tls.VersionTLS12, NextProtos: []string{"h2", "http/1.1"},
		GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
			if n := strings.TrimSuffix(strings.ToLower(h.ServerName), "."); n != "" && n != host {
				return nil, errors.New("anderer Name als bei CONNECT")
			}
			return zert, nil
		},
	}))
}

// verbinde kopiert in beide Richtungen, bis eine Seite aufhört.
func verbinde(a, b net.Conn) {
	var letzte atomic.Int64
	letzte.Store(time.Now().UnixNano())
	var beide sync.WaitGroup
	beide.Go(func() { kopiere(a, b, &letzte) })
	beide.Go(func() { kopiere(b, a, &letzte) })
	beide.Wait()
}

var puffer = sync.Pool{New: func() any { return new([32 << 10]byte) }}

func kopiere(ziel, quelle net.Conn, letzte *atomic.Int64) {
	p := puffer.Get().(*[32 << 10]byte)
	defer puffer.Put(p)
	for {
		_ = quelle.SetReadDeadline(time.Now().Add(ruheZeit))
		n, err := quelle.Read(p[:])
		if n > 0 {
			letzte.Store(time.Now().UnixNano())
			_ = ziel.SetWriteDeadline(time.Now().Add(schreibZeit))
			if _, err := ziel.Write(p[:n]); err != nil {
				break
			}
		}
		switch {
		case err == nil:
			continue
		case errors.Is(err, io.EOF):
			if endeSchreiben(ziel) == nil {
				return
			}
		case errors.Is(err, os.ErrDeadlineExceeded) && time.Since(time.Unix(0, letzte.Load())) < ruheZeit:
			continue // die andere Richtung ist noch in Betrieb
		}
		break
	}
	_ = ziel.Close()
	_ = quelle.Close()
}

// gescheitert erklärt, warum es keine Antwort vom Server gibt.
func (d *Dienst) gescheitert(w http.ResponseWriter, r *http.Request, err error) {
	v := r.Context().Value(ctxVorgang{}).(*vorgang)
	if r.Context().Err() != nil { // Der Browser hat abgebrochen.
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	if errors.Is(err, errZiel) {
		d.lehneAb(w, v.ip, r.Method, v.u, "Dieses Ziel ist über den Webfilter nicht erreichbar.")
		return
	}
	d.fehlerZahl.Add(1)
	d.notiere(v.ip, r.Method, v.u, Gescheitert)
	var zert *tls.CertificateVerificationError
	if errors.As(err, &zert) {
		d.zertFalsch.Add(1)
		zeige(w, v.typ, http.StatusBadGateway, seitenText{"Diese Verbindung ist nicht sicher", v.u.Hostname(), zertGrund(zert.Err) + " Der Webfilter hat die Seite deshalb nicht geladen."})
		return
	}
	zeige(w, v.typ, http.StatusBadGateway, seitenText{"Die Seite ist nicht erreichbar", v.u.Hostname(), "Der Server antwortet nicht oder die Verbindung ist gescheitert. Versuche es später noch einmal."})
}

func zertGrund(err error) string {
	var (
		name   x509.HostnameError
		fremd  x509.UnknownAuthorityError
		falsch x509.CertificateInvalidError
	)
	switch {
	case errors.As(err, &name):
		return "Das Zertifikat des Servers gehört zu einem anderen Namen."
	case errors.As(err, &fremd):
		return "Das Zertifikat des Servers stammt von keiner anerkannten Stelle."
	case errors.As(err, &falsch) && falsch.Reason == x509.Expired:
		return "Das Zertifikat des Servers ist abgelaufen oder noch nicht gültig."
	}
	return "Das Zertifikat des Servers ist ungültig."
}

func (d *Dienst) lehneAb(w http.ResponseWriter, ip netip.Addr, methode string, u *url.URL, text string) {
	d.abgelehnt.Add(1)
	if u != nil {
		d.notiere(ip, methode, u, Abgelehnt)
	}
	http.Error(w, text, http.StatusForbidden)
}

// notiere gibt nur weiter, was Eintrag vorsieht.
func (d *Dienst) notiere(ip netip.Addr, methode string, u *url.URL, entscheidung string) {
	if d.Protokoll == nil {
		return
	}
	pfad := u.EscapedPath()
	if methode == http.MethodConnect {
		pfad = ""
	}
	d.Protokoll(Eintrag{time.Now(), ip, methode[:min(len(methode), 20)], u.Hostname(), pfad[:min(len(pfad), 300)], entscheidung})
}

// schreiber gibt auf, wenn das Gerät nichts mehr abnimmt. Dazwischen gilt
// keine Frist, sonst brächen lange wartende Seiten ab.
type schreiber struct {
	http.ResponseWriter
	c *http.ResponseController
}

func (s *schreiber) Write(b []byte) (int, error) {
	_ = s.c.SetWriteDeadline(time.Now().Add(schreibZeit))
	n, err := s.ResponseWriter.Write(b)
	_ = s.c.SetWriteDeadline(time.Time{})
	return n, err
}

func (s *schreiber) FlushError() error {
	_ = s.c.SetWriteDeadline(time.Now().Add(schreibZeit))
	err := s.c.Flush()
	_ = s.c.SetWriteDeadline(time.Time{})
	return err
}

func (s *schreiber) Unwrap() http.ResponseWriter { return s.ResponseWriter }
