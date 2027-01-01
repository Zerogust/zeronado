package proxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// aufbau ist ein laufender Proxy samt Ersatz für das Internet: Alle Namen
// zeigen auf 93.184.216.34, und diese Adresse führt zu den Testservern.
type aufbau struct {
	*Dienst
	t         *testing.T
	ordner    string
	mu        sync.Mutex
	namen     map[string][]netip.Addr
	ziele     map[string]string // Port -> Testserver
	gewaehlt  []string
	eintraege []Eintrag
	echt      *x509.CertPool // vertraut dem Testserver
}

var draussen = netip.MustParseAddr("93.184.216.34")

func neu(t *testing.T, aendern func(*Einstellungen, *aufbau)) *aufbau {
	t.Helper()
	a := &aufbau{t: t, ordner: t.TempDir(), namen: map[string][]netip.Addr{}, ziele: map[string]string{}, echt: x509.NewCertPool()}
	e := Vorgabe()
	e.An, e.Adresse, e.HTTPS = true, "127.0.0.1:0", true
	e.Geraete, e.Domains = []string{"laptop"}, []string{"example.com"}
	d, err := Oeffne(a.ordner, e)
	if err != nil {
		t.Fatal(err)
	}
	a.Dienst = d
	d.Geraet = func(netip.Addr) string { return "laptop" }
	d.Aufloesen = func(_ context.Context, ip netip.Addr, n string) ([]netip.Addr, error) {
		if !ip.IsLoopback() {
			t.Errorf("%s ohne Gerät nachgeschlagen", n)
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if ips, da := a.namen[n]; da {
			return ips, nil
		}
		return []netip.Addr{draussen}, nil
	}
	d.verbinder = func(ctx context.Context, netz, adresse string) (net.Conn, error) {
		a.mu.Lock()
		a.gewaehlt = append(a.gewaehlt, adresse)
		_, port, _ := net.SplitHostPort(adresse)
		ziel := a.ziele[port]
		a.mu.Unlock()
		if ziel == "" {
			return nil, errors.New("kein Testserver")
		}
		return (&net.Dialer{}).DialContext(ctx, netz, ziel)
	}
	d.Protokoll = func(e Eintrag) { a.mu.Lock(); a.eintraege = append(a.eintraege, e); a.mu.Unlock() }
	d.transport.TLSClientConfig.RootCAs = a.echt
	if aendern != nil {
		aendern(&e, a)
		if err := d.Setze(e); err != nil {
			t.Fatal(err)
		}
	}
	ctx, ende := context.WithCancel(context.Background())
	fertig := make(chan struct{})
	go func() { d.Laufe(ctx); close(fertig) }()
	t.Cleanup(func() { ende(); <-fertig })
	warte(t, func() bool { return d.Zustand().Laeuft })
	return a
}

func warte(t *testing.T, f func() bool) {
	t.Helper()
	for ende := time.Now().Add(5 * time.Second); !f(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(ende) {
			t.Fatal("Zeit abgelaufen")
		}
	}
}

// server startet einen TLS-Server mit einem Zertifikat für die Namen.
func (a *aufbau) server(h http.HandlerFunc, namen ...string) *httptest.Server {
	a.t.Helper()
	s := &stelle{datei: filepath.Join(a.t.TempDir(), "x"), jetzt: time.Now}
	if err := s.erneuere(); err != nil {
		a.t.Fatal(err)
	}
	a.echt.AddCert(s.aktuell())
	z, err := s.zertifikat(namen[0])
	if err != nil {
		a.t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(h)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{*z}}
	srv.EnableHTTP2 = true
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	a.t.Cleanup(srv.Close)
	a.mu.Lock()
	a.ziele["443"] = srv.Listener.Addr().String()
	a.mu.Unlock()
	return srv
}

func (a *aufbau) klar(h http.HandlerFunc) {
	srv := httptest.NewServer(h)
	a.t.Cleanup(srv.Close)
	a.mu.Lock()
	a.ziele["80"] = srv.Listener.Addr().String()
	a.mu.Unlock()
}

func (a *aufbau) proxy() string { return fmt.Sprintf("127.0.0.1:%d", a.Zustand().Port) }

// browser vertraut den genannten Stellen und benutzt den Proxy.
func (a *aufbau) browser(wurzeln *x509.CertPool) *http.Client {
	u := &url.URL{Scheme: "http", Host: a.proxy()}
	tr := &http.Transport{Proxy: http.ProxyURL(u), ForceAttemptHTTP2: true, TLSClientConfig: &tls.Config{RootCAs: wurzeln}}
	a.t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, Timeout: 10 * time.Second}
}

// vertraut ist ein Gerät, auf dem das eigene Zertifikat installiert ist.
func (a *aufbau) vertraut() *x509.CertPool {
	p := x509.NewCertPool()
	if !p.AppendCertsFromPEM(a.ZertifikatPEM()) {
		a.t.Fatal("kein Zertifikat")
	}
	return p
}

type antwort struct {
	*http.Response
	text string
}

func hole(t *testing.T, c *http.Client, adresse string, kopf ...string) antwort {
	t.Helper()
	r, err := http.NewRequest(http.MethodGet, adresse, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(kopf); i += 2 {
		r.Header.Set(kopf[i], kopf[i+1])
	}
	a, err := c.Do(r)
	if err != nil {
		t.Fatalf("%s: %v", adresse, err)
	}
	defer a.Body.Close()
	b, err := io.ReadAll(a.Body)
	if err != nil {
		t.Fatal(err)
	}
	return antwort{a, string(b)}
}

func hallo(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "hallo %s %s", r.Host, r.Proto) }

func TestOeffnen(t *testing.T) {
	t.Parallel()
	a := neu(t, nil)
	a.server(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Alt-Svc", `h3=":443"`)
		w.Header().Add("Www-Authenticate", "NTLM")
		w.Header().Add("Www-Authenticate", "Basic realm=x")
		hallo(w, r)
		fmt.Fprintf(w, " %s %s", r.URL.RawQuery, r.Header.Get("X-Forwarded-For"))
	}, "www.example.com")
	x := hole(t, a.browser(a.vertraut()), "https://www.example.com/a;b?x=1;y=%zz&geheim=ja")
	if x.text != "hallo www.example.com HTTP/2.0 x=1;y=%zz&geheim=ja " || x.ProtoMajor != 2 {
		t.Errorf("%s: %q", x.Proto, x.text)
	}
	if w := x.Header.Values("Www-Authenticate"); x.Header.Get("Alt-Svc") != "" || len(w) != 1 || w[0] != "Basic realm=x" {
		t.Errorf("Kopfzeilen: %v", x.Header)
	}
	blatt := x.TLS.PeerCertificates[0]
	if x.TLS.Version != tls.VersionTLS13 || time.Until(blatt.NotAfter) > blattDauer || !slices.Equal(blatt.DNSNames, []string{"www.example.com"}) {
		t.Errorf("Blatt: %v bis %v", blatt.DNSNames, blatt.NotAfter)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.eintraege) != 1 || a.eintraege[0].Pfad != "/a;b" || a.eintraege[0].Host != "www.example.com" || a.eintraege[0].Entscheidung != Erlaubt {
		t.Errorf("Protokoll: %+v", a.eintraege)
	}
	if roh, _ := json.Marshal(a.eintraege); strings.Contains(string(roh), "geheim") {
		t.Errorf("Abfrageteil im Protokoll: %s", roh)
	}
}

// Das Gerät sieht beim Durchreichen das echte Zertifikat und braucht das
// eigene nicht.
func TestDurchreichen(t *testing.T) {
	t.Parallel()
	for _, f := range []struct {
		name, host string
		aendern    func(*Einstellungen, *aufbau)
	}{
		{"Domain nicht gewählt", "www.example.org", nil},
		{"ähnlicher Name", "badexample.com", nil},
		{"Gerät nicht freigeschaltet", "www.example.com", func(_ *Einstellungen, a *aufbau) { a.Geraet = func(netip.Addr) string { return "handy" } }},
		{"Gerät unbekannt", "www.example.com", func(_ *Einstellungen, a *aufbau) { a.Geraet = func(netip.Addr) string { return "" } }},
		{"HTTPS aus", "www.example.com", func(e *Einstellungen, _ *aufbau) { e.HTTPS = false }},
		{"eigene Ausnahme", "x.shop.example.com", func(e *Einstellungen, _ *aufbau) { e.Ausnahmen = []string{"*.Shop.example.com"} }},
		{"Ausnahme aus Kategorie", "www.example.com", func(_ *Einstellungen, a *aufbau) {
			a.Ausnahme = func(d string) bool { return d == "www.example.com" }
		}},
		{"feste Ausnahme trotz Auswahl", "www.paypal.com", func(e *Einstellungen, _ *aufbau) { e.Domains = []string{"paypal.com"} }},
		{"feste Ausnahme bei alle", "meine.sparkasse-irgendwo.example", func(e *Einstellungen, _ *aufbau) { e.Auswahl = AuswahlAlle }},
	} {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			a := neu(t, f.aendern)
			a.server(hallo, f.host)
			if x := hole(t, a.browser(a.echt), "https://"+f.host+"/pfad"); !strings.HasPrefix(x.text, "hallo "+f.host) {
				t.Errorf("%q", x.text)
			}
			z := a.Zustand().Zaehler
			a.mu.Lock()
			defer a.mu.Unlock()
			if z.Durchgereicht != 1 || z.Geoeffnet != 0 || len(a.eintraege) != 1 || a.eintraege[0].Pfad != "" || a.eintraege[0].Entscheidung != Durchgereicht {
				t.Errorf("%+v %+v", z, a.eintraege)
			}
		})
	}
}

func TestAlleAusserAusnahmen(t *testing.T) {
	t.Parallel()
	a := neu(t, func(e *Einstellungen, _ *aufbau) { e.Auswahl, e.Domains = AuswahlAlle, nil })
	a.server(hallo, "irgendwas.example")
	hole(t, a.browser(a.vertraut()), "https://irgendwas.example/")
	if z := a.Zustand().Zaehler; z.Geoeffnet != 1 {
		t.Errorf("%+v", z)
	}
}

func TestUngueltigesZertifikat(t *testing.T) {
	t.Parallel()
	for _, f := range []struct {
		name, zert, text string
		fremd            bool
	}{{"falscher Name", "andere.example.net", "anderen Namen", false}, {"unbekannte Stelle", "www.example.com", "keiner anerkannten Stelle", true}} {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			a := neu(t, nil)
			gesehen := false
			a.server(func(http.ResponseWriter, *http.Request) { gesehen = true }, f.zert)
			if f.fremd {
				a.transport.TLSClientConfig.RootCAs = x509.NewCertPool()
			}
			x := hole(t, a.browser(a.vertraut()), "https://www.example.com/", "Accept", "text/html")
			if x.StatusCode != http.StatusBadGateway || !strings.Contains(x.text, f.text) || gesehen {
				t.Errorf("%d %q", x.StatusCode, x.text)
			}
			if z := a.Zustand().Zaehler; z.ZertifikatFalsch != 1 {
				t.Errorf("%+v", z)
			}
		})
	}
}

func TestSperren(t *testing.T) {
	t.Parallel()
	a := neu(t, func(_ *Einstellungen, a *aufbau) {
		a.Pruefe = func(ip netip.Addr, u *url.URL) (bool, string, string) {
			return ip.IsLoopback() && (u.Path == "/verboten" || u.Host == "gesperrt.example"), "<b>Hausregel</b>", "regel"
		}
	})
	a.SetzeRegeln(werk(t, "||www.example.com/ads/*$script,image", "@@||www.example.com/ads/ok.js", "||tracker.example^"))
	a.server(hallo, "www.example.com")
	a.klar(hallo)
	c := a.browser(a.vertraut())
	x := hole(t, c, "https://www.example.com/verboten?a=1", "Sec-Fetch-Dest", "document")
	if x.StatusCode != http.StatusForbidden || !strings.Contains(x.text, "&lt;b&gt;Hausregel") || x.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Sperrseite: %d %q", x.StatusCode, x.text)
	}
	for _, f := range []struct {
		url, dest string
		status    int
	}{
		{"https://www.example.com/verboten", "image", 204},
		{"https://www.example.com/ads/x.js", "script", 204},
		{"https://www.example.com/ads/ok.js", "script", 200},
		{"https://www.example.com/ads/x.css", "style", 200},
		{"http://tracker.example/x.gif", "", 204},
		{"http://harmlos.example/x.gif", "", 200},
	} {
		if x := hole(t, c, f.url, "Sec-Fetch-Dest", f.dest); x.StatusCode != f.status || f.status == 204 && x.text != "" {
			t.Errorf("%s: %d %q", f.url, x.StatusCode, x.text)
		}
	}
	// Ungeöffnet gibt es nur eine Absage.
	for _, h := range []string{"gesperrt.example", "x.tracker.example"} {
		if _, err := c.Get("https://" + h + "/"); err == nil || !strings.Contains(err.Error(), "Forbidden") {
			t.Errorf("%s: %v", h, err)
		}
	}
	a.Sperrseite = func(s Sperre) []byte { return []byte("eigene Seite " + s.Host + s.Code) }
	if x := hole(t, c, "http://gesperrt.example/", "Accept", "text/html"); x.text != "eigene Seite gesperrt.exampleregel" {
		t.Errorf("%q", x.text)
	}
}

func TestZielschutz(t *testing.T) {
	t.Parallel()
	a := neu(t, func(e *Einstellungen, _ *aufbau) { e.Ports = []int{8443} })
	a.klar(hallo)
	a.server(hallo, "www.example.com")
	c := a.browser(a.vertraut())
	a.mu.Lock()
	for n, ip := range map[string]string{"schleife.example": "127.0.0.1", "null.example": "0.0.0.0", "router.example": "192.168.1.1", "v6.example": "::1", "verpackt.example": "::ffff:127.0.0.1", "nat.example": "64:ff9b::7f00:1", "sechs.example": "2002:7f00:1::1", "meta.example": "169.254.169.254", "intern.example.com": "10.0.0.1"} {
		a.namen[n] = []netip.Addr{netip.MustParseAddr(ip)}
	}
	a.mu.Unlock()
	for _, h := range []string{"127.0.0.1", "[::1]", "10.1.2.3", "schleife.example", "null.example", "router.example", "v6.example", "verpackt.example", "nat.example", "sechs.example", "meta.example", "intern.example.com"} {
		if x := hole(t, c, "http://"+h+"/"); x.StatusCode != http.StatusForbidden {
			t.Errorf("http %s: %d", h, x.StatusCode)
		}
		if s := connect(t, a, h+":443"); h != "intern.example.com" && s != http.StatusForbidden {
			t.Errorf("CONNECT %s: %d", h, s)
		}
	}
	if x := hole(t, c, "https://intern.example.com/"); x.StatusCode != http.StatusForbidden {
		t.Errorf("geöffnet und intern: %d", x.StatusCode)
	}
	for h, soll := range map[string]int{"www.example.org:22": 403, "www.example.org:80": 403, "www.example.org:0": 400, "www.exa%mple.org:443": 400} {
		if s := connect(t, a, h); s != soll {
			t.Errorf("CONNECT %s: %d", h, s)
		}
	}
	if x := hole(t, c, "http://www.example.org:25/"); x.StatusCode != http.StatusForbidden {
		t.Errorf("Port 25: %d", x.StatusCode)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.gewaehlt) != 0 {
		t.Errorf("verbunden mit %v", a.gewaehlt)
	}
}

// Rebinding: Beim zweiten Nachschlagen zeigt der Name nach innen.
func TestRebinding(t *testing.T) {
	t.Parallel()
	a := neu(t, nil)
	a.klar(hallo)
	fragen := 0
	a.Aufloesen = func(context.Context, netip.Addr, string) ([]netip.Addr, error) {
		if fragen++; fragen == 1 {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1"), draussen}, nil
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	c := a.browser(nil)
	if x := hole(t, c, "http://wechsel.example/"); x.StatusCode != http.StatusOK {
		t.Errorf("%d", x.StatusCode)
	}
	a.transport.CloseIdleConnections()
	if x := hole(t, c, "http://wechsel.example/"); x.StatusCode != http.StatusForbidden {
		t.Errorf("nach dem Wechsel: %d", x.StatusCode)
	}
	if want := []string{"93.184.216.34:80"}; !slices.Equal(a.gewaehlt, want) {
		t.Errorf("verbunden mit %v", a.gewaehlt)
	}
}

func TestInterneZiele(t *testing.T) {
	t.Parallel()
	a := neu(t, func(e *Einstellungen, _ *aufbau) { e.InterneZiele, e.Server = true, "10.9.9.9" })
	for ip, soll := range map[string]bool{"10.0.0.1": true, "10.9.9.9": false, "127.0.0.1": false, "169.254.1.1": false, "8.8.8.8": true} {
		if ist := a.zielErlaubt(netip.MustParseAddr(ip)); ist != soll {
			t.Errorf("%s: %v", ip, ist)
		}
	}
	for _, p := range a.eigene.lies() {
		if a.zielErlaubt(p.Addr()) {
			t.Errorf("eigene Adresse %s erreichbar", p.Addr())
		}
	}
}

func connect(t *testing.T, a *aufbau, ziel string) int {
	t.Helper()
	c, r := roh(t, a, ziel)
	defer c.Close()
	x, err := http.ReadResponse(r, &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatalf("%s: %v", ziel, err)
	}
	return x.StatusCode
}

func roh(t *testing.T, a *aufbau, ziel string) (net.Conn, *bufio.Reader) {
	t.Helper()
	c, err := net.Dial("tcp", a.proxy())
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", ziel, ziel)
	return c, bufio.NewReader(c)
}

func TestFremderNameInnen(t *testing.T) {
	t.Parallel()
	a := neu(t, nil)
	a.server(hallo, "www.example.com")
	c, r := roh(t, a, "www.example.com:443")
	defer c.Close()
	if x, err := http.ReadResponse(r, nil); err != nil || x.StatusCode != 200 {
		t.Fatal(x, err)
	}
	s := tls.Client(c, &tls.Config{RootCAs: a.vertraut(), ServerName: "www.example.com"})
	fmt.Fprint(s, "GET / HTTP/1.1\r\nHost: www.paypal.com\r\n\r\n")
	if x, err := http.ReadResponse(bufio.NewReader(s), nil); err != nil || x.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("%v %v", x, err)
	}
	// Anderer Name im Handschlag.
	c, r = roh(t, a, "www.example.com:443")
	defer c.Close()
	if _, err := http.ReadResponse(r, nil); err != nil {
		t.Fatal(err)
	}
	if err := tls.Client(c, &tls.Config{InsecureSkipVerify: true, ServerName: "www.paypal.com"}).Handshake(); err == nil {
		t.Error("Handschlag mit fremdem Namen angenommen")
	}
}

func TestKopfzeilen(t *testing.T) {
	t.Parallel()
	a := neu(t, nil)
	a.klar(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", "X-Antwort")
		w.Header().Set("X-Antwort", "1")
		_ = json.NewEncoder(w).Encode(r.Header)
	})
	c, err := net.Dial("tcp", a.proxy())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprint(c, "GET http://www.example.org/ HTTP/1.1\r\nHost: x\r\nProxy-Connection: keep-alive\r\nProxy-Authorization: Basic abc\r\nConnection: X-Weg\r\nX-Weg: 1\r\nX-Bleibt: 1\r\nAuthorization: Negotiate abc\r\n\r\n")
	x, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	var h http.Header
	if err := json.NewDecoder(x.Body).Decode(&h); err != nil {
		t.Fatal(err)
	}
	if len(h) != 1 || h.Get("X-Bleibt") != "1" || x.Header.Get("X-Antwort") != "" {
		t.Errorf("hin %v, zurück %v", h, x.Header)
	}
}

func TestWebSocket(t *testing.T) {
	t.Parallel()
	a := neu(t, nil)
	a.server(func(w http.ResponseWriter, r *http.Request) {
		summe := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		c, b, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		fmt.Fprintf(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Accept: %s\r\n\r\n", base64.StdEncoding.EncodeToString(summe[:]))
		_, _ = io.Copy(c, b)
	}, "ws.example.com")
	c, r := roh(t, a, "ws.example.com:443")
	defer c.Close()
	if x, err := http.ReadResponse(r, nil); err != nil || x.StatusCode != 200 {
		t.Fatal(x, err)
	}
	s := tls.Client(c, &tls.Config{RootCAs: a.vertraut(), ServerName: "ws.example.com"})
	fmt.Fprint(s, "GET /ws HTTP/1.1\r\nHost: ws.example.com\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n")
	b := bufio.NewReader(s)
	x, err := http.ReadResponse(b, nil)
	if err != nil || x.StatusCode != http.StatusSwitchingProtocols || x.Header.Get("Sec-WebSocket-Accept") != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatal(x, err)
	}
	rahmen := []byte{0x81, 0x83, 1, 2, 3, 4, 'a' ^ 1, 'b' ^ 2, 'c' ^ 3}
	zurueck := make([]byte, len(rahmen))
	if _, err := s.Write(rahmen); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(b, zurueck); err != nil || !bytes.Equal(rahmen, zurueck) {
		t.Errorf("% x %v", zurueck, err)
	}
}

func TestZugriffUndGrenzen(t *testing.T) {
	t.Parallel()
	a := neu(t, func(e *Einstellungen, _ *aufbau) { e.MaxVerbindungen = 10 })
	var offen []net.Conn
	for range 10 {
		c, err := net.Dial("tcp", a.proxy())
		if err != nil {
			t.Fatal(err)
		}
		offen = append(offen, c)
	}
	warte(t, func() bool { return a.Zustand().Verbindungen == 10 })
	zuViel := func() bool {
		c, err := net.Dial("tcp", a.proxy())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprint(c, "GET /proxy.pac HTTP/1.0\r\n\r\n")
		_, err = http.ReadResponse(bufio.NewReader(c), nil)
		return err != nil
	}
	if !zuViel() {
		t.Error("elfte Verbindung angenommen")
	}
	for _, c := range offen {
		_ = c.Close()
	}
	warte(t, func() bool { return a.Zustand().Verbindungen == 0 })

	b := neu(t, func(_ *Einstellungen, a *aufbau) { a.Erlaubt = func(netip.Addr) bool { return false } })
	if _, err := b.browser(nil).Get("http://www.example.org/"); err == nil {
		t.Error("fremdes Netz angenommen")
	}
	if z := b.Zustand(); z.Zaehler.Abgelehnt == 0 || z.Verbindungen != 0 {
		t.Errorf("%+v", z)
	}
}

func TestDirekt(t *testing.T) {
	t.Parallel()
	a := neu(t, nil)
	c := &http.Client{}
	x := hole(t, c, "http://"+a.proxy()+"/proxy.pac")
	if x.Header.Get("Content-Type") != "application/x-ns-proxy-autoconfig" || !strings.Contains(x.text, `"PROXY `+a.proxy()+`; DIRECT"`) {
		t.Errorf("%q", x.text)
	}
	if p := a.PAC(`x"; alert(1)//`); p != "" {
		t.Errorf("fremder Text in der PAC-Datei: %q", p)
	}
	if x := hole(t, c, "http://"+a.proxy()+"/zertifikat.crt"); x.text != string(a.ZertifikatDER()) || x.text == "" {
		t.Error("Zertifikat fehlt")
	}
	for _, p := range []string{"/zertifikat.pem", "/proxy-stelle.pem", "/", "/../proxy-stelle.pem"} {
		if x := hole(t, c, "http://"+a.proxy()+p); strings.Contains(x.text, "PRIVATE") || (p != "/zertifikat.pem") != (x.StatusCode == 404) {
			t.Errorf("%s: %d %q", p, x.StatusCode, x.text)
		}
	}
}

func TestLaufenderBetrieb(t *testing.T) {
	t.Parallel()
	a := neu(t, nil)
	a.server(hallo, "www.example.com")
	c := a.browser(a.vertraut())
	hole(t, c, "https://www.example.com/")
	e := *a.e.Load()
	e.Geraete = nil
	if err := a.Setze(e); err != nil {
		t.Fatal(err)
	}
	// Die geöffnete Verbindung ist weg, neue bleiben zu.
	warte(t, func() bool { return a.Zustand().Verbindungen == 0 })
	if _, err := c.Get("https://www.example.com/"); err == nil {
		t.Error("weiter geöffnet, obwohl das Gerät nicht mehr gewählt ist")
	}
	e.An = false
	if err := a.Setze(e); err != nil {
		t.Fatal(err)
	}
	warte(t, func() bool { z := a.Zustand(); return !z.Laeuft && z.Verbindungen == 0 })
	e.An = true
	if err := a.Setze(e); err != nil {
		t.Fatal(err)
	}
	warte(t, func() bool { return a.Zustand().Laeuft })
	e.Auswahl = "x"
	if a.Setze(e) == nil {
		t.Error("ungültige Einstellung angenommen")
	}
	// Belegter Port.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	e.Auswahl, e.Adresse = AuswahlListe, l.Addr().String()
	if err := a.Setze(e); err != nil {
		t.Fatal(err)
	}
	warte(t, func() bool { z := a.Zustand(); return !z.Laeuft && z.Fehler != "" })
}

func TestStelle(t *testing.T) {
	t.Parallel()
	ordner := t.TempDir()
	datei := filepath.Join(ordner, "proxy-stelle.pem")
	e := Vorgabe()
	d, err := Oeffne(ordner, e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(datei); !errors.Is(err, os.ErrNotExist) || d.ZertifikatPEM() != nil {
		t.Fatal("Schlüssel ohne Einschalten angelegt")
	}
	e.An, e.HTTPS = true, true
	if err := d.Setze(e); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(datei)
	if err != nil {
		t.Fatal(err)
	}
	// Windows kennt keine Rechte für Gruppe und andere.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("Rechte %v", info.Mode())
	}
	if l, _ := os.ReadDir(ordner); len(l) != 1 {
		t.Errorf("übrige Dateien: %v", l)
	}
	b, rest := pem.Decode(d.ZertifikatPEM())
	if b == nil || b.Type != "CERTIFICATE" || len(rest) != 0 {
		t.Fatal("PEM enthält mehr als das Zertifikat")
	}
	if roh, _ := json.Marshal(d.Zustand()); strings.Contains(string(roh), "PRIVATE") || !strings.Contains(string(roh), `"ablauf":"20`) {
		t.Errorf("%s", roh)
	}
	alt := d.Zustand().Fingerabdruck
	if len(alt) != 32*3-1 {
		t.Errorf("Fingerabdruck %q", alt)
	}
	zweiter, err := Oeffne(ordner, e)
	if err != nil || zweiter.Zustand().Fingerabdruck != alt {
		t.Fatal("nach dem Neustart anders", err)
	}
	if err := d.ErneuereStelle(); err != nil || d.Zustand().Fingerabdruck == alt {
		t.Error("nicht erneuert", err)
	}

	for i := range maxBlaetter + 5 {
		d.stelle.blaetter[fmt.Sprintf("h%d.example", i)] = &blatt{zuletzt: time.Unix(int64(i), 0)}
		if len(d.stelle.blaetter) == maxBlaetter {
			break
		}
	}
	x, err := d.stelle.zertifikat("neu.example.com")
	if err != nil || len(d.stelle.blaetter) != maxBlaetter || d.stelle.blaetter["h0.example"] != nil {
		t.Error("Zwischenspeicher wächst", err)
	}
	if y, _ := d.stelle.zertifikat("neu.example.com"); x != y {
		t.Error("nicht zwischengespeichert")
	}
	// Abgelaufen heißt: nichts mehr öffnen.
	e.Geraete, e.Domains = []string{"10.0.0.5"}, []string{"example.com"}
	if err := d.Setze(e); err != nil {
		t.Fatal(err)
	}
	ip := netip.MustParseAddr("10.0.0.5")
	if !d.oeffnet(ip, "www.example.com", "443") {
		t.Error("wird nicht geöffnet")
	}
	d.stelle.jetzt = func() time.Time { return time.Now().Add(stelleDauer + time.Hour) }
	if d.oeffnet(ip, "www.example.com", "443") {
		t.Error("öffnet mit abgelaufener Stelle")
	}

	if err := os.WriteFile(datei, []byte("kaputt"), 0o600); err != nil {
		t.Fatal(err)
	}
	k, err := Oeffne(ordner, e)
	if err != nil || k.oeffnet(ip, "www.example.com", "443") || k.Zustand().Fehler == "" {
		t.Error("beschädigte Datei nicht gemeldet", err)
	}
	if roh, _ := os.ReadFile(datei); string(roh) != "kaputt" {
		t.Error("beschädigte Datei ungefragt ersetzt")
	}
	if err := k.ErneuereStelle(); err != nil || k.Zustand().Fehler != "" {
		t.Error(err)
	}
}

func TestTeile(t *testing.T) {
	t.Parallel()
	for s, soll := range map[string]string{
		"WWW.Example.com.": "www.example.com|443", "a.example:8443": "a.example|8443", "[::1]:443": "::1|443", "::1": "::1|443", "1.2.3.4:80": "1.2.3.4|80",
		"a..b": "", "": "", "a b.example": "", "a.example:": "", "a.example:x": "", "a.example:70000": "", "ä.example": "", "a@b.example": "", "[fe80::1%eth0]:443": "fe80::1|443",
	} {
		h, p, ok := teile(s, "443")
		if ist := h + "|" + p; ok != (soll != "") || ok && ist != soll {
			t.Errorf("%q: %q %v", s, ist, ok)
		}
	}
}

func FuzzRegel(f *testing.F) {
	f.Add("||a.example^*b|$script,domain=x.*", "https://a.example/b")
	f.Fuzz(func(t *testing.T, regel, adresse string) {
		w := NeuesRegelwerk()
		_ = w.Lies(strings.NewReader(regel))
		if u, err := url.Parse(adresse); err == nil {
			w.pruefe(neueAnfrage(u, tSkript, "x.example"))
		}
	})
}
