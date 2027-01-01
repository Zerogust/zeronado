package verschluesselt

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
)

const (
	name = "dns.test.example"
	k1   = "aaaaaaaaaaaaaaaabbbbbbbbbbbbbbbb"
	k2   = "ccccccccccccccccdddddddddddddddd"
	ende = 5 * time.Second
)

// zertifikat schreibt ein selbst signiertes Zertifikat und liefert seine Pfade.
func zertifikat(t *testing.T, ordner string, namen ...string) (Zertifikat, *x509.CertPool) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	nr, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	v := &x509.Certificate{SerialNumber: nr, Subject: pkix.Name{CommonName: namen[0]}, DNSNames: namen, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, v, v, k.Public(), k)
	if err != nil {
		t.Fatal(err)
	}
	sl, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	z := Zertifikat{Art: ZertDatei, Kette: filepath.Join(ordner, "kette.pem"), Schluessel: filepath.Join(ordner, "schluessel.pem")}
	kette := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	for p, b := range map[string][]byte{z.Kette: kette, z.Schluessel: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: sl})} {
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(kette)
	return z, pool
}

// freierPort reserviert kurz einen Port und gibt ihn wieder her.
func freierPort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

type umgebung struct {
	*Dienst
	e       Einstellungen
	pool    *x509.CertPool
	kennung atomic.Value
}

func antwort(m *dns.Msg) *dns.Msg {
	a := new(dns.Msg).SetReply(m)
	a.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: m.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 77}, A: net.IPv4(192, 0, 2, 1)}}
	return a
}

func starte(t *testing.T, aendere func(*Einstellungen)) *umgebung {
	t.Helper()
	u := &umgebung{e: Vorgabe()}
	u.e.Zertifikat, u.pool = zertifikat(t, t.TempDir(), name, "*."+name)
	u.e.An, u.e.Name, u.e.DoH, u.e.DoT = true, name, freierPort(t), freierPort(t)
	u.e.Zugaenge = []Zugang{{ID: "1", Name: "Handy", Kennung: k1, An: true}, {ID: "2", Name: "Aus", Kennung: k2}}
	if aendere != nil {
		aendere(&u.e)
	}
	u.Dienst = Neu(t.TempDir(), func(_ context.Context, ip netip.Addr, kennung string, m *dns.Msg) (*dns.Msg, error) {
		u.kennung.Store(ip.String() + " " + kennung)
		switch m.Question[0].Name {
		case "fehler.example.":
			return nil, errors.New("absichtlich")
		case "absturz.example.":
			panic("absichtlich")
		case "langsam.example.":
			time.Sleep(300 * time.Millisecond)
		}
		return antwort(m), nil
	})
	if err := u.Setze(u.e); err != nil {
		t.Fatal(err)
	}
	ctx, stopp := context.WithCancel(context.Background())
	fertig := make(chan struct{})
	go func() { u.Laufe(ctx); close(fertig) }()
	t.Cleanup(func() {
		stopp()
		select {
		case <-fertig:
		case <-time.After(ende):
			t.Error("Laufe endet nicht")
		}
	})
	u.warte(t, func(z Zustand) bool { return z.DoH && z.DoT && z.HTTP3 && z.DoQ || z.Fehler != "" })
	return u
}

func (u *umgebung) warte(t *testing.T, gut func(Zustand) bool) {
	t.Helper()
	for bis := time.Now().Add(ende); !gut(u.Zustand()); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(bis) {
			t.Fatalf("Zustand bleibt %+v", u.Zustand())
		}
	}
}

func (u *umgebung) client(t *testing.T) *http.Client {
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: u.pool, ServerName: name}, ForceAttemptHTTP2: true}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Timeout: ende, Transport: tr}
}

func anfrage(t *testing.T, domain string) (*dns.Msg, []byte) {
	t.Helper()
	m := new(dns.Msg).SetQuestion(domain, dns.TypeA)
	b, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return m, b
}

func hole(t *testing.T, c *http.Client, art, url, typ string, b []byte) (*http.Response, []byte) {
	t.Helper()
	r, err := http.NewRequest(art, url, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", typ)
	a, err := c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Body.Close()
	x, err := io.ReadAll(a.Body)
	if err != nil {
		t.Fatal(err)
	}
	return a, x
}

func TestDoH(t *testing.T) {
	t.Parallel()
	u := starte(t, nil)
	c, basis := u.client(t), "https://"+u.e.DoH+"/dns-query/"
	m, b := anfrage(t, "seite.example.")
	get := "?dns=" + base64.RawURLEncoding.EncodeToString(b)
	for _, art := range []string{http.MethodGet, http.MethodPost} {
		url, inhalt := basis+k1, b
		if art == http.MethodGet {
			url, inhalt = url+get, nil
		}
		a, x := hole(t, c, art, url, dnsTyp, inhalt)
		r := new(dns.Msg)
		if err := r.Unpack(x); a.StatusCode != 200 || err != nil || r.Id != m.Id || len(r.Answer) != 1 {
			t.Fatalf("%s: %s %v", art, a.Status, err)
		}
		if a.ProtoMajor != 2 || a.Header.Get("Content-Type") != dnsTyp || a.Header.Get("Cache-Control") != "private, max-age=77" {
			t.Errorf("%s: %s %v", art, a.Proto, a.Header)
		}
	}
	if u.kennung.Load() != "127.0.0.1 "+k1 {
		t.Errorf("Rückruf bekam %q", u.kennung.Load())
	}
	for _, x := range []struct {
		art, url, typ string
		b             []byte
		status        int
	}{
		{"GET", "https://" + u.e.DoH + "/dns-query" + get, "", nil, 404},
		{"GET", basis + get, "", nil, 404},
		{"GET", basis + k2 + get, "", nil, 404},
		{"GET", basis + k1 + "/x" + get, "", nil, 404},
		{"GET", "https://" + u.e.DoH + "/", "", nil, 404},
		{"GET", "https://" + u.e.DoH + "/dns-queryx/" + k1 + get, "", nil, 404},
		{"GET", basis + k1, "", nil, 400},
		{"GET", basis + k1 + "?dns=%25", "", nil, 400},
		{"GET", basis + k1 + "?dns=" + strings.Repeat("A", 6000), "", nil, 413},
		{"POST", basis + k1, "text/plain", b, 415},
		{"POST", basis + k1, dnsTyp, make([]byte, maxAnfrage+1), 413},
		{"POST", basis + k1, dnsTyp, []byte("Unsinn"), 400},
		{"DELETE", basis + k1, "", nil, 405},
	} {
		if a, i := hole(t, c, x.art, x.url, x.typ, x.b); a.StatusCode != x.status || bytes.Contains(i, []byte("example")) {
			t.Errorf("%s %s: %s statt %d", x.art, x.url, a.Status, x.status)
		}
	}
	for domain, rcode := range map[string]int{"fehler.example.": dns.RcodeServerFailure, "absturz.example.": dns.RcodeServerFailure} {
		_, b := anfrage(t, domain)
		a, x := hole(t, c, "POST", basis+k1, dnsTyp, b)
		r := new(dns.Msg)
		if err := r.Unpack(x); err != nil || r.Rcode != rcode || a.Header.Get("Cache-Control") != "private, max-age=0" {
			t.Errorf("%s: %v %v", domain, r, err)
		}
	}
	if z := u.Zustand(); z.Abgelehnt == 0 || z.Anfragen < 4 || !z.Zertifikat.Platzhalter || z.Fehler != "" || z.Zertifikat.Fehler != "" {
		t.Errorf("%+v", z)
	}
}

func (u *umgebung) dot(t *testing.T, sni string) *dns.Conn {
	t.Helper()
	cfg := &tls.Config{RootCAs: u.pool, ServerName: sni, NextProtos: []string{"dot"}}
	if sni == "" {
		cfg.InsecureSkipVerify = true // ohne Namen lässt sich hier nichts prüfen
	}
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: ende}, "tcp", u.e.DoT, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(ende))
	return &dns.Conn{Conn: c}
}

func TestDoT(t *testing.T) {
	t.Parallel()
	u := starte(t, nil)
	c := u.dot(t, k1+"."+name)
	// Die langsame Anfrage zuerst: Die zweite Antwort darf sie überholen.
	langsam, _ := anfrage(t, "langsam.example.")
	schnell, _ := anfrage(t, "schnell.example.")
	schnell.SetEdns0(1232, false)
	schnell.IsEdns0().Option = []dns.EDNS0{&dns.EDNS0_PADDING{Padding: make([]byte, 20)}}
	schnell.Id = langsam.Id + 1
	for _, m := range []*dns.Msg{langsam, schnell} {
		if err := c.WriteMsg(m); err != nil {
			t.Fatal(err)
		}
	}
	b := make([]byte, 65535)
	n, err := c.Read(b)
	r := new(dns.Msg)
	if err != nil || r.Unpack(b[:n]) != nil || r.Id != schnell.Id || len(r.Answer) != 1 {
		t.Fatalf("%v %v", r, err)
	}
	if n%468 != 0 {
		t.Errorf("Antwort hat %d Bytes und ist nicht aufgefüllt", n)
	}
	if r, err := c.ReadMsg(); err != nil || r.Id != langsam.Id {
		t.Fatalf("%v %v", r, err)
	}
	if u.kennung.Load() != "127.0.0.1 "+k1 {
		t.Errorf("Rückruf bekam %q", u.kennung.Load())
	}

	for _, sni := range []string{"", name, k2 + "." + name, "falsch." + name} {
		c := u.dot(t, sni)
		_ = c.WriteMsg(schnell)
		if r, err := c.ReadMsg(); err == nil {
			t.Errorf("SNI %q bekam eine Antwort: %v", sni, r)
		}
	}

	// Ein entzogener Zugang gilt auch auf der offenen Verbindung nicht mehr.
	e := u.e
	e.Zugaenge = nil
	if err := u.Setze(e); err != nil {
		t.Fatal(err)
	}
	_ = c.WriteMsg(schnell)
	if _, err := c.ReadMsg(); err == nil {
		t.Error("Entzogener Zugang bekam eine Antwort")
	}
}

func TestErlaubtesNetzUndGrenze(t *testing.T) {
	t.Parallel()
	u := starte(t, func(e *Einstellungen) { e.Erlaubt, e.Limit = []string{"127.0.0.0/8"}, 3 })
	c := u.dot(t, name)
	m, b := anfrage(t, "seite.example.")
	rcodes := []int{}
	for range 4 {
		_ = c.WriteMsg(m)
		r, err := c.ReadMsg()
		if err != nil {
			t.Fatal(err)
		}
		rcodes = append(rcodes, r.Rcode)
	}
	// Springt dabei die Minute um, beginnt das Zählen neu.
	if rcodes[0] != 0 || rcodes[3] != dns.RcodeRefused && time.Now().Second() > 5 {
		t.Errorf("%v", rcodes)
	}
	if u.kennung.Load() != "127.0.0.1 " {
		t.Errorf("Rückruf bekam %q", u.kennung.Load())
	}
	if a, _ := hole(t, u.client(t), "POST", "https://"+u.e.DoH+"/dns-query", dnsTyp, b); a.StatusCode != http.StatusTooManyRequests && time.Now().Second() > 5 {
		t.Errorf("%s", a.Status)
	}
}

func TestGrenzen(t *testing.T) {
	t.Parallel()
	g := grenze{}
	ip := netip.MustParseAddr("2001:db8::1")
	for i := range 10 {
		g.minute = time.Now().Unix() / 60
		if g.zahl == nil {
			g.zahl = map[string]int{}
		}
		if frei := g.frei(ip, k1, 5); frei != (i < 5) {
			t.Errorf("Anfrage %d: %v", i, frei)
		}
	}
	if absender(ip) != absender(netip.MustParseAddr("2001:db8::ffff")) || absender(ip) == absender(netip.MustParseAddr("2001:db8:0:1::1")) {
		t.Error("IPv6 zählt je /64")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	l := &begrenzt{Listener: ln}
	an := make(chan net.Conn, 2*maxJeIP)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			an <- c
		}
	}()
	waehle := func() {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
	}
	for range maxJeIP {
		waehle()
	}
	erste := <-an
	for range maxJeIP - 1 {
		<-an
	}
	waehle()
	select {
	case <-an:
		t.Error("Eine Verbindung zu viel")
	case <-time.After(200 * time.Millisecond):
	}
	_, _ = erste.Close(), erste.Close() // doppelt schließen zählt nur einmal
	waehle()
	select {
	case <-an:
	case <-time.After(ende):
		t.Error("Der freie Platz wird nicht vergeben")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.gesamt != maxJeIP {
		t.Errorf("%d Verbindungen gezählt", l.gesamt)
	}
}

func TestZertifikatWechsel(t *testing.T) {
	t.Parallel()
	ordner := t.TempDir()
	d := Neu(ordner, nil)
	e := Vorgabe()
	if _, err := d.TLS().GetCertificate(&tls.ClientHelloInfo{}); err == nil {
		t.Error("Zertifikat ohne Einrichtung")
	}
	e.Zertifikat, _ = zertifikat(t, ordner, "alt.example")
	if err := d.Setze(e); err != nil { // auch ausgeschaltet, für die Oberfläche
		t.Fatal(err)
	}
	jetzt := func() string {
		d.zert.mu.Lock()
		d.zert.geprueft = time.Time{}
		d.zert.mu.Unlock()
		z, err := d.TLS().GetCertificate(&tls.ClientHelloInfo{})
		if err != nil {
			t.Fatal(err)
		}
		return z.Leaf.DNSNames[0]
	}
	if n := jetzt(); n != "alt.example" {
		t.Error(n)
	}
	if err := os.WriteFile(e.Zertifikat.Kette, []byte("halb geschrieben"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n := jetzt(); n != "alt.example" || d.Zustand().Zertifikat.Fehler == "" {
		t.Errorf("%s %+v", n, d.Zustand())
	}
	zertifikat(t, ordner, "neuer-name.example")
	if n := jetzt(); n != "neuer-name.example" || d.Zustand().Zertifikat.Fehler != "" {
		t.Errorf("%s %+v", n, d.Zustand())
	}
}

// Der Dienst fragt hier einen Zertifikatsdienst auf 127.0.0.1, der nicht
// antwortet. An Let's Encrypt geht nichts.
func TestACME(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var versuche atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			versuche.Add(1)
			_ = c.Close()
		}
	}()
	d := Neu(t.TempDir(), nil)
	e := Vorgabe()
	e.Name, e.DoT = name, ""
	e.Zertifikat = Zertifikat{Art: ZertACME, Zugestimmt: true, Verzeichnis: "https://" + ln.Addr().String()}
	if err := d.Setze(e); err != nil {
		t.Fatal(err)
	}
	for _, sni := range []string{name, k1 + "." + name, ""} {
		if _, err := d.TLS().GetCertificate(&tls.ClientHelloInfo{ServerName: sni}); err == nil {
			t.Error("Zertifikat aus dem Nichts")
		}
	}
	if n := versuche.Load(); n < 1 || n > 10 {
		t.Errorf("%d Versuche", n)
	}
	vorher := versuche.Load()
	_, _ = d.TLS().GetCertificate(&tls.ClientHelloInfo{ServerName: name})
	if versuche.Load() != vorher || !strings.Contains(d.Zustand().Zertifikat.Fehler, "Let's Encrypt") {
		t.Errorf("Nach einem Fehler muss Ruhe sein: %+v", d.Zustand())
	}
	if d.zert.acme.HostPolicy(t.Context(), k1+"."+name) == nil {
		t.Error("Eine Kennung darf nie in ein öffentliches Zertifikat")
	}
}

func TestPortwechsel(t *testing.T) {
	t.Parallel()
	u := starte(t, nil)
	e := u.e
	e.DoH, e.DoT = freierPort(t), ""
	if err := u.Setze(e); err != nil {
		t.Fatal(err)
	}
	u.warte(t, func(z Zustand) bool {
		c, err := net.Dial("tcp", e.DoH)
		if err == nil {
			_ = c.Close()
		}
		return err == nil && z.DoH && !z.DoT
	})
	belegt, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer belegt.Close()
	e.DoT = belegt.Addr().String()
	if err := u.Setze(e); err != nil {
		t.Fatal(err)
	}
	u.warte(t, func(z Zustand) bool { return z.DoH && !z.DoT && strings.Contains(z.Fehler, "nicht öffnen") })
	e.An = false
	if err := u.Setze(e); err != nil {
		t.Fatal(err)
	}
	u.warte(t, func(z Zustand) bool { return !z.DoH && !z.DoT && !z.HTTP3 && !z.DoQ && z.Fehler == "" })
}

func TestPruefe(t *testing.T) {
	t.Parallel()
	gut := func() Einstellungen {
		e := Vorgabe()
		e.An, e.Name, e.Zertifikat.Kette, e.Zertifikat.Schluessel = true, name, "a", "b"
		e.Zugaenge = []Zugang{{ID: "1", Kennung: NeueKennung(), An: true}}
		return e
	}
	if e := gut(); e.Pruefe() != nil {
		t.Fatal(e.Pruefe())
	}
	if e := Vorgabe(); e.Pruefe() != nil {
		t.Error(e.Pruefe())
	}
	for was, f := range map[string]func(*Einstellungen){
		"Name":           func(e *Einstellungen) { e.Name = "Kein Name" },
		"ohne Name":      func(e *Einstellungen) { e.Name = "" },
		"Kennung":        func(e *Einstellungen) { e.Zugaenge[0].Kennung = "kurz" },
		"doppelt":        func(e *Einstellungen) { e.Zugaenge = append(e.Zugaenge, e.Zugaenge[0]) },
		"offenes Netz":   func(e *Einstellungen) { e.Erlaubt = []string{"0.0.0.0/0"} },
		"offenes Netz 6": func(e *Einstellungen) { e.Erlaubt = []string{"::/0"} },
		"Port":           func(e *Einstellungen) { e.DoT = "853" },
		"alles aus":      func(e *Einstellungen) { e.DoT, e.DoH = "", "" },
		"Grenze":         func(e *Einstellungen) { e.Limit = 0 },
		"Zertifikat":     func(e *Einstellungen) { e.Zertifikat = Zertifikat{Art: ZertDatei} },
		"Art":            func(e *Einstellungen) { e.Zertifikat.Art = "" },
		"ACME mit DoT":   func(e *Einstellungen) { e.Zertifikat = Zertifikat{Art: ZertACME, Zugestimmt: true} },
		"ACME ohne Ja":   func(e *Einstellungen) { e.DoT, e.Zertifikat = "", Zertifikat{Art: ZertACME} },
	} {
		if e := gut(); func() error { f(&e); return e.Pruefe() }() == nil {
			t.Errorf("%s: kein Fehler", was)
		}
	}
}

func TestProfil(t *testing.T) {
	t.Parallel()
	e := Vorgabe()
	e.Name, e.DoHPort = name, 8443
	z := Zugang{Name: "Robins <iPhone> & mehr", Kennung: k1}
	doh, err := e.Profil(z, ProfilDoH, []string{"Heim & Hof"})
	if err != nil {
		t.Fatal(err)
	}
	dot, err := e.Profil(z, ProfilDoT, nil)
	if err != nil {
		t.Fatal(err)
	}
	for b, teile := range map[string][]string{
		string(doh): {"<key>DNSProtocol</key>\n<string>HTTPS</string>", "<key>ServerURL</key>\n<string>https://" + name + ":8443/dns-query/" + k1 + "</string>", "Robins &lt;iPhone&gt; &amp; mehr", "<string>Heim &amp; Hof</string>", "Disconnect"},
		string(dot): {"<string>TLS</string>", "<key>ServerName</key>\n<string>" + e.AndroidName(z) + "</string>", "com.apple.dnsSettings.managed"},
	} {
		for _, x := range teile {
			if !strings.Contains(b, x) {
				t.Errorf("%q fehlt in %s", x, b)
			}
		}
		for d := xml.NewDecoder(strings.NewReader(b)); ; {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatal(err)
			}
		}
	}
	if strings.Contains(string(dot), "OnDemandRules") {
		t.Error("Ohne WLAN gibt es keine Regeln")
	}
	if noch, _ := e.Profil(z, ProfilDoH, []string{"Heim & Hof"}); !bytes.Equal(noch, doh) {
		t.Error("Dasselbe Profil muss gleich bleiben")
	}
	if e.DoHPort = 443; e.DoHAdresse(z) != "https://"+name+"/dns-query/"+k1 {
		t.Error(e.DoHAdresse(z))
	}
	if _, err := e.Profil(Zugang{}, ProfilDoH, nil); err == nil {
		t.Error("Profil ohne Kennung")
	}
	if _, err := e.Profil(z, "UDP", nil); err == nil {
		t.Error("Unbekannte Art")
	}
}
