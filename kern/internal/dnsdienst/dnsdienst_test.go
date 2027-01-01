package dnsdienst

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"math/big"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/middleware"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/listen"
	"dnsblocker/internal/regeln"
)

// selbstTest steht in Tests für den eigenen Server.
var selbstTest string

type leitung struct {
	antwort *dns.Msg
	zahl    int
}

func (l *leitung) LocalAddr() net.Addr { return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 53} }
func (l *leitung) RemoteAddr() net.Addr {
	return &net.UDPAddr{IP: net.IPv4(192, 168, 1, 9), Port: 4000}
}
func (l *leitung) Close() error { return nil }
func (l *leitung) WriteMsg(m *dns.Msg) error {
	l.antwort, l.zahl = m, l.zahl+1
	return nil
}
func (l *leitung) Write(b []byte) (int, error) {
	m := new(dns.Msg)
	if err := m.Unpack(b); err != nil {
		return 0, err
	}
	return len(b), l.WriteMsg(m)
}

func rr(t *testing.T, s string) dns.RR {
	t.Helper()
	r, err := dns.NewRR(s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// anbieter startet einen echten DNS-over-TLS-Server mit eigenem Zertifikat.
func anbieter(t *testing.T, rcode int) (adresse string, pool *x509.CertPool, fragen *atomic.Int32) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	v := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"dns.test.example"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, v, v, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	pool = x509.NewCertPool()
	pool.AddCert(c)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	if err != nil {
		t.Fatal(err)
	}
	fragen = new(atomic.Int32)
	s := &dns.Server{Listener: ln, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		fragen.Add(1)
		m := new(dns.Msg)
		m.SetRcode(r, rcode)
		m.AuthenticatedData = true
		if rcode == dns.RcodeSuccess {
			m.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: r.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60}, A: net.IPv4(203, 0, 113, 7)}}
		}
		_ = w.WriteMsg(m)
	})}
	go func() { _ = s.ActivateAndServe() }()
	t.Cleanup(func() { _ = s.Shutdown() })
	return ln.Addr().String(), pool, fragen
}

func zustand(t *testing.T, a ...einstellungen.Anbieter) *atomic.Pointer[regeln.Zustand] {
	t.Helper()
	e := einstellungen.Vorgabe()
	e.Aufloesung.Anbieter, e.Aufloesung.WartezeitMS = a, 400
	x := werbung(t, len(e.Listen))
	z := new(atomic.Pointer[regeln.Zustand])
	z.Store(regeln.Neu(e, x, nil))
	return z
}

// erneuere baut den Zustand nach geänderten Einstellungen neu.
func erneuere(t *testing.T, z *atomic.Pointer[regeln.Zustand]) {
	t.Helper()
	z.Store(regeln.Neu(z.Load().Einstellungen(), werbung(t, len(z.Load().Einstellungen().Listen)), nil))
}

func werbung(t *testing.T, listenZahl int) *listen.Index {
	t.Helper()
	x := listen.NeuerIndex(listenZahl)
	if err := x.Lies(0, strings.NewReader("||werbung.example^\n")); err != nil {
		t.Fatal(err)
	}
	return x
}

// stelle schickt eine Frage durch die echte Kette, eigen ersetzt sdns.
func stelle(z *atomic.Pointer[regeln.Zustand], r *Reserve, name string, typ uint16, eigen func(context.Context, *middleware.Chain)) (*leitung, Eintrag) {
	p := NeuesProtokoll(4)
	r.Zustand = z
	ch := middleware.NewChain([]middleware.Handler{&Wache{Zustand: z, Protokoll: p, Jetzt: time.Now, selbst: selbstTest}, r, middleware.HandlerFunc(eigen)})
	q := new(dns.Msg)
	q.SetQuestion(name, typ)
	l := new(leitung)
	ch.Reset(l, q)
	ctx, stopp := context.WithTimeout(context.Background(), 8*time.Second)
	defer stopp()
	ch.Next(ctx)
	if e := p.Letzte(1, 0, nil); len(e) == 1 {
		return l, e[0]
	}
	return l, Eintrag{}
}

func antworte(rcode int, rrs ...dns.RR) func(context.Context, *middleware.Chain) {
	return func(_ context.Context, ch *middleware.Chain) {
		m := new(dns.Msg)
		m.SetRcode(ch.Request.Msg(), rcode)
		m.Answer = rrs
		_ = ch.Writer.WriteMsg(m)
	}
}

func TestReserve(t *testing.T) {
	gut, pool, fragen := anbieter(t, dns.RcodeSuccess)
	schlecht, pool2, _ := anbieter(t, dns.RcodeServerFailure)
	a := einstellungen.Anbieter{Name: "A", Adresse: gut, TLSName: "dns.test.example", An: true}
	falsch := a
	falsch.TLSName = "falsch.example"
	aus := a
	aus.An = false
	defekt := einstellungen.Anbieter{Name: "B", Adresse: schlecht, TLSName: "dns.test.example", An: true}

	haengt := func(ctx context.Context, _ *middleware.Chain) { <-ctx.Done() }
	bogus := func(ctx context.Context, ch *middleware.Chain) {
		m := new(dns.Msg)
		m.SetRcode(ch.Request.Msg(), dns.RcodeServerFailure)
		middleware.MarkValidationFailureResponse(ctx, m)
		_ = ch.Writer.WriteMsg(m)
	}
	for _, f := range []struct {
		name     string
		eigen    func(context.Context, *middleware.Chain)
		anbieter []einstellungen.Anbieter
		domain   string
		rcode    int
		weg      string
		gefragt  int32
	}{
		{"eigene Antwort genügt", antworte(dns.RcodeSuccess), []einstellungen.Anbieter{a}, "gut.example.", dns.RcodeSuccess, WegSelbst, 0},
		{"gibt es nicht", antworte(dns.RcodeNameError), []einstellungen.Anbieter{a}, "fehlt.example.", dns.RcodeNameError, WegSelbst, 0},
		{"Fehler", antworte(dns.RcodeServerFailure), []einstellungen.Anbieter{a}, "kaputt.example.", dns.RcodeSuccess, WegReserve, 1},
		{"keine Antwort in der Zeit", haengt, []einstellungen.Anbieter{a}, "langsam.example.", dns.RcodeSuccess, WegReserve, 1},
		{"Fälschung", bogus, []einstellungen.Anbieter{a}, "bogus.example.", dns.RcodeServerFailure, WegSelbst, 0},
		{"blockiert", haengt, []einstellungen.Anbieter{a}, "werbung.example.", dns.RcodeSuccess, WegBlockiert, 0},
		{"zweiter springt ein", antworte(dns.RcodeServerFailure), []einstellungen.Anbieter{falsch, a}, "x.example.", dns.RcodeSuccess, WegReserve, 1},
		{"falsches Zertifikat", antworte(dns.RcodeServerFailure), []einstellungen.Anbieter{falsch}, "x.example.", dns.RcodeServerFailure, WegSelbst, 0},
		{"Anbieter auch gestört", haengt, []einstellungen.Anbieter{defekt}, "x.example.", dns.RcodeServerFailure, WegSelbst, 0},
		{"Anbieter aus", antworte(dns.RcodeServerFailure), []einstellungen.Anbieter{aus}, "x.example.", dns.RcodeServerFailure, WegSelbst, 0},
	} {
		t.Run(f.name, func(t *testing.T) {
			fragen.Store(0)
			w := pool
			if f.anbieter[0].Name == "B" {
				w = pool2
			}
			l, e := stelle(zustand(t, f.anbieter...), &Reserve{Wurzeln: w}, f.domain, dns.TypeA, f.eigen)
			if l.zahl != 1 {
				t.Fatalf("%d Antworten statt einer", l.zahl)
			}
			if l.antwort.Rcode != f.rcode || e.Weg != f.weg || fragen.Load() != f.gefragt {
				t.Errorf("Ergebnis %s, Weg %q, Anbieter %d mal gefragt", dns.RcodeToString[l.antwort.Rcode], e.Weg, fragen.Load())
			}
			if l.antwort.AuthenticatedData {
				t.Error("ungeprüfte Antwort als geprüft weitergegeben")
			}
		})
	}
}

func TestStoerungWartetKuerzer(t *testing.T) {
	adr, pool, _ := anbieter(t, dns.RcodeSuccess)
	z := zustand(t, einstellungen.Anbieter{Name: "A", Adresse: adr, TLSName: "dns.test.example", An: true})
	r := &Reserve{Wurzeln: pool}
	for i := range 4 * stoerungAb { // Unterdomains derselben Domain zählen auch nur einmal.
		stelle(z, r, fmt.Sprintf("n%d.kaputt.example.", i), dns.TypeA, antworte(dns.RcodeServerFailure))
	}
	if r.Gestoert() {
		t.Fatal("eine einzelne kaputte Domain gilt als Störung")
	}
	for i := range stoerungAb {
		stelle(z, r, fmt.Sprintf("x%d.example.", i), dns.TypeA, antworte(dns.RcodeServerFailure))
	}
	if !r.Gestoert() {
		t.Fatal("Störung nicht erkannt")
	}
	if l, _ := stelle(z, r, "x.example.", dns.TypeA, antworte(dns.RcodeSuccess)); l.zahl != 1 || r.Gestoert() {
		t.Error("Störung endet nicht nach eigener Antwort")
	}
}

func TestBlockAntwortUndWeiterleitung(t *testing.T) {
	z := zustand(t)
	nie := func(context.Context, *middleware.Chain) { t.Error("blockierte Anfrage wurde aufgelöst") }
	if l, _ := stelle(z, new(Reserve), "Ads.WERBUNG.example.", dns.TypeA, nie); len(l.antwort.Answer) != 1 || !l.antwort.Answer[0].(*dns.A).A.Equal(net.IPv4zero) {
		t.Errorf("A: %v", l.antwort)
	}
	if l, _ := stelle(z, new(Reserve), "werbung.example.", dns.TypeAAAA, nie); len(l.antwort.Answer) != 1 || !l.antwort.Answer[0].(*dns.AAAA).AAAA.Equal(net.IPv6zero) {
		t.Errorf("AAAA: %v", l.antwort)
	}
	if l, _ := stelle(z, new(Reserve), "werbung.example.", dns.TypeHTTPS, nie); len(l.antwort.Answer) != 0 || len(l.antwort.Ns) != 1 {
		t.Errorf("HTTPS: %v", l.antwort)
	}
	kette := antworte(dns.RcodeSuccess, rr(t, "m.seite.example. 60 IN CNAME x.werbung.example."), rr(t, "x.werbung.example. 60 IN A 203.0.113.9"))
	l, e := stelle(z, new(Reserve), "m.seite.example.", dns.TypeA, kette)
	if e.Weg != WegBlockiert || !strings.Contains(e.Grund, "x.werbung.example") || !l.antwort.Answer[0].(*dns.A).A.Equal(net.IPv4zero) {
		t.Errorf("versteckter Tracker kam durch: %+v", e)
	}
	if _, err := l.antwort.Pack(); err != nil {
		t.Error(err)
	}
}

func TestProtokoll(t *testing.T) {
	p := NeuesProtokoll(3)
	for _, d := range []string{"a", "b", "c", "d"} {
		p.Schreibe(Eintrag{Domain: d})
	}
	s := ""
	for _, e := range p.Letzte(9, 0, nil) {
		s += e.Domain
	}
	for _, e := range p.Letzte(9, 3, nil) {
		s += "+" + e.Domain
	}
	for _, e := range p.Letzte(9, 0, func(e *Eintrag) bool { return e.Domain != "c" }) {
		s += "-" + e.Domain
	}
	if s != "dcb+d-d-b" {
		t.Error(s)
	}
}

func TestNurAnbieter(t *testing.T) {
	adr, pool, fragen := anbieter(t, dns.RcodeSuccess)
	z := zustand(t, einstellungen.Anbieter{Name: "A", Adresse: adr, TLSName: "dns.test.example", An: true})
	e := z.Load().Einstellungen()
	e.Aufloesung.Modus = einstellungen.ModusAnbieter
	nie := func(context.Context, *middleware.Chain) { t.Error("trotz Anbieter-Betrieb selbst aufgelöst") }
	r := &Reserve{Wurzeln: pool}
	for range 3 { // ab dem zweiten Mal über dieselbe Verbindung
		if l, x := stelle(z, r, "x.example.", dns.TypeA, nie); l.zahl != 1 || l.antwort.Rcode != dns.RcodeSuccess || x.Weg != WegAnbieter {
			t.Fatalf("%v %+v", l.antwort, x)
		}
	}
	if fragen.Load() != 3 || len(r.leitung.frei) != 1 {
		t.Errorf("%d Fragen, %d Ziele", fragen.Load(), len(r.leitung.frei))
	}
	if l, _ := stelle(z, r, "werbung.example.", dns.TypeA, nie); !l.antwort.Answer[0].(*dns.A).A.Equal(net.IPv4zero) {
		t.Error("nicht blockiert")
	}
}
