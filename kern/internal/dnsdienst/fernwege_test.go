package dnsdienst

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"io"
	"math/big"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"

	"dnsblocker/internal/einstellungen"
)

// gegenstelle ist ein Anbieter auf 127.0.0.1, der alle Wege kennt. UDP und TCP
// teilen sich je einen Port, wie im echten Leben.
type gegenstelle struct {
	pool     *x509.CertPool
	web, dns string // Adressen für HTTPS und HTTP/3, für TLS und QUIC
	mu       sync.Mutex
	gefragt  map[string]int // je Weg
	seltsam  []string       // was in keiner Frage stehen darf
	zuUDP    []func()       // schließt die UDP-Seite
	leitQUIC atomic.Int32   // Zahl der QUIC-Verbindungen
	status   atomic.Int32   // HTTP-Status, 0 heißt 200
}

func (g *gegenstelle) antworte(weg string, roh []byte) []byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.gefragt[weg]++
	f := new(dns.Msg)
	if err := f.Unpack(roh); err != nil {
		g.seltsam = append(g.seltsam, weg+": "+err.Error())
		return nil
	}
	if weg != "tls" && f.Id != 0 {
		g.seltsam = append(g.seltsam, weg+": Nummer verschickt")
	}
	m := new(dns.Msg).SetReply(f)
	m.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: f.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60}, A: net.IPv4(203, 0, 113, 7)}}
	b, _ := m.Pack()
	return b
}

func (g *gegenstelle) zahl(weg string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.gefragt[weg]
}

// beide reserviert denselben Port für TCP und UDP.
func beide(t *testing.T) (net.Listener, net.PacketConn) {
	t.Helper()
	for range 20 {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		if pc, err := net.ListenPacket("udp", ln.Addr().String()); err == nil {
			return ln, pc
		}
		_ = ln.Close()
	}
	t.Fatal("kein gemeinsamer Port frei")
	return nil, nil
}

func neueGegenstelle(t *testing.T) *gegenstelle {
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
	g := &gegenstelle{pool: x509.NewCertPool(), gefragt: map[string]int{}}
	g.pool.AddCert(c)
	cfg := func(p ...string) *tls.Config {
		return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, NextProtos: p}
	}

	webTCP, webUDP := beide(t)
	dnsTCP, dnsUDP := beide(t)
	g.web, g.dns = webTCP.Addr().String(), dnsTCP.Addr().String()
	h := func(weg string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			g.mu.Lock()
			if r.Method != http.MethodPost || r.Header.Get("Content-Type") != dohTyp || r.UserAgent() != "" || r.Header.Get("Cookie") != "" || r.URL.Path != "/dns-query" && r.URL.Path != "/eigen/x" {
				g.seltsam = append(g.seltsam, weg+": "+r.Method+" "+r.URL.String()+" "+r.UserAgent())
			}
			if host, _, _ := net.SplitHostPort(r.Host); host != "dns.test.example" {
				g.seltsam = append(g.seltsam, weg+": Host "+r.Host)
			}
			g.mu.Unlock()
			if s := g.status.Load(); s != 0 {
				w.Header().Set("Location", "https://dns.test.example/anderswo")
				w.Header().Set("Set-Cookie", "wer=du")
				w.WriteHeader(int(s))
				return
			}
			w.Header().Set("Content-Type", dohTyp)
			w.Header().Set("Set-Cookie", "wer=du")
			_, _ = w.Write(g.antworte(weg, b))
		})
	}
	s := &http.Server{Handler: h("https"), TLSConfig: cfg("h2", "http/1.1")}
	go func() { _ = s.ServeTLS(webTCP, "", "") }()
	h3 := &http3.Server{Handler: h("h3"), TLSConfig: http3.ConfigureTLSConfig(cfg())}
	go func() { _ = h3.Serve(webUDP) }()

	d := &dns.Server{Listener: tls.NewListener(dnsTCP, cfg()), Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		b, _ := r.Pack()
		_, _ = w.Write(g.antworte("tls", b))
	})}
	go func() { _ = d.ActivateAndServe() }()
	tr := &quic.Transport{Conn: dnsUDP}
	ln, err := tr.Listen(cfg("doq"), nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept(context.Background())
			if err != nil {
				return
			}
			g.leitQUIC.Add(1)
			go func() {
				for {
					s, err := c.AcceptStream(context.Background())
					if err != nil {
						return
					}
					go func() {
						b, err := io.ReadAll(s) // bis zum Ende, das die Frage erst abschließt
						if err != nil || len(b) < 2 || int(binary.BigEndian.Uint16(b)) != len(b)-2 {
							return
						}
						a := g.antworte("quic", b[2:])
						_, _ = s.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(a))), a...))
						_ = s.Close()
					}()
				}
			}()
		}
	}()
	g.zuUDP = []func(){func() { _, _ = h3.Close(), webUDP.Close() }, func() { _, _ = tr.Close(), dnsUDP.Close() }}
	t.Cleanup(func() {
		_, _ = s.Close(), d.Shutdown()
		for _, f := range g.zuUDP {
			f()
		}
	})
	return g
}

func (g *gegenstelle) anbieter(protokoll string) einstellungen.Anbieter {
	x := einstellungen.Anbieter{Name: "A", Adresse: g.dns, TLSName: "dns.test.example", An: true, Protokoll: protokoll}
	if protokoll == einstellungen.ProtHTTPS || protokoll == einstellungen.ProtHTTP3 {
		x.Adresse = g.web
	}
	return x
}

func frageX(t *testing.T, r *Reserve, x einstellungen.Anbieter) (*dns.Msg, error) {
	t.Helper()
	q := new(dns.Msg).SetQuestion("seite.example.", dns.TypeA)
	m, err := r.frage(t.Context(), x, q)
	if err == nil && (m.Id != q.Id || len(m.Answer) != 1) {
		t.Errorf("falsche Antwort: %v", m)
	}
	return m, err
}

func TestWege(t *testing.T) {
	t.Parallel()
	for _, p := range []string{einstellungen.ProtTLS, einstellungen.ProtHTTPS, einstellungen.ProtHTTP3, einstellungen.ProtQUIC} {
		t.Run("Weg "+p, func(t *testing.T) {
			t.Parallel()
			g, weg := neueGegenstelle(t), p
			if p == "" {
				weg = "tls"
			}
			r := &Reserve{Wurzeln: g.pool}
			x := g.anbieter(p)
			for range 3 {
				if _, err := frageX(t, r, x); err != nil {
					t.Fatal(err)
				}
			}
			var offen sync.WaitGroup
			for range 20 { // gleichzeitig über dieselbe Verbindung
				offen.Go(func() {
					if _, err := frageX(t, r, x); err != nil {
						t.Error(err)
					}
				})
			}
			offen.Wait()
			if p == einstellungen.ProtHTTPS || p == einstellungen.ProtHTTP3 {
				x.Pfad = "/eigen/x"
				if _, err := frageX(t, r, x); err != nil {
					t.Error(err)
				}
			}
			falsch := x
			falsch.TLSName = "falsch.example"
			if _, err := frageX(t, r, falsch); err == nil {
				t.Error("Falsches Zertifikat angenommen")
			}
			g.mu.Lock()
			defer g.mu.Unlock()
			if len(g.gefragt) != 1 || g.gefragt[weg] < 23 || len(g.seltsam) > 0 {
				t.Errorf("Gefragt %v, seltsam %v", g.gefragt, g.seltsam)
			}
			if p == einstellungen.ProtQUIC && g.leitQUIC.Load() != 1 {
				t.Errorf("%d Verbindungen statt einer", g.leitQUIC.Load())
			}
		})
	}
}

// Ohne UDP geht es beim selben Anbieter verschlüsselt über TCP weiter, und das
// nicht erst jedes Mal nach langem Warten.
func TestOhneUDP(t *testing.T) {
	t.Parallel()
	for p, ersatz := range map[string]string{einstellungen.ProtHTTP3: "https", einstellungen.ProtQUIC: "tls"} {
		t.Run(p, func(t *testing.T) {
			t.Parallel()
			g := neueGegenstelle(t)
			r := &Reserve{Wurzeln: g.pool}
			x := g.anbieter(p)
			if _, err := frageX(t, r, x); err != nil || g.zahl(p) != 1 || r.OhneUDP(x) {
				t.Fatalf("%v, %d Fragen über %s", err, g.zahl(p), p)
			}
			// Die UDP-Seite verschwindet, während die Verbindung noch steht.
			for _, f := range g.zuUDP {
				f()
			}
			if _, err := frageX(t, r, x); err != nil || g.zahl(ersatz) != 1 || !r.OhneUDP(x) {
				t.Fatalf("%v, %d Fragen über %s", err, g.zahl(ersatz), ersatz)
			}
			start := time.Now()
			if _, err := frageX(t, r, x); err != nil || g.zahl(ersatz) != 2 {
				t.Fatal(err)
			}
			if d := time.Since(start); d > 500*time.Millisecond {
				t.Errorf("Die zweite Frage wartete %v", d)
			}
			// Der Test in der Oberfläche probiert den eingestellten Weg neu.
			if _, err := r.Teste(t.Context(), x); err != nil || !r.OhneUDP(x) {
				t.Errorf("Test: %v, ohne UDP %v", err, r.OhneUDP(x))
			}
		})
	}
}

// Umleitungen und Fehler sind keine Antworten. Sie heißen auch nicht, dass UDP
// fehlt.
func TestHTTPFehler(t *testing.T) {
	t.Parallel()
	g := neueGegenstelle(t)
	r := &Reserve{Wurzeln: g.pool}
	for _, s := range []int32{301, 404, 500} {
		g.status.Store(s)
		for _, p := range []string{einstellungen.ProtHTTPS, einstellungen.ProtHTTP3} {
			if _, err := frageX(t, r, g.anbieter(p)); err == nil {
				t.Errorf("%s mit Status %d gilt als Antwort", p, s)
			}
			if r.OhneUDP(g.anbieter(p)) {
				t.Errorf("%s mit Status %d gilt als fehlendes UDP", p, s)
			}
		}
	}
	g.status.Store(0)
	if _, err := frageX(t, r, g.anbieter(einstellungen.ProtHTTP3)); err != nil {
		t.Error(err)
	}
}
