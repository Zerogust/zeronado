package dnsdienst

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/middleware"
	"github.com/semihalev/sdns/middleware/edns"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/listen"
	"dnsblocker/internal/regeln"
)

// senke steht für die Leitung zum Gerät und verpackt wie sie.
type senke struct{ leitung }

func (s *senke) WriteMsg(m *dns.Msg) error {
	_, err := m.Pack()
	s.zahl++
	return err
}
func (s *senke) Write(b []byte) (int, error) { s.zahl++; return len(b), nil }

func haushalt(tb testing.TB, namen int) *atomic.Pointer[regeln.Zustand] {
	tb.Helper()
	e := einstellungen.Vorgabe()
	e.DNS.Heimschutz = true
	var s strings.Builder
	for i := range 100_000 {
		fmt.Fprintf(&s, "||werbung%d.beispiel%d.example^\n", i, i%7919)
	}
	x := listen.NeuerIndex(len(e.Listen))
	if err := x.Lies(0, strings.NewReader(s.String())); err != nil {
		tb.Fatal(err)
	}
	for i := range 20 {
		e.Geraete = append(e.Geraete, einstellungen.Geraet{ID: fmt.Sprint("g", i), Name: fmt.Sprint("Gerät ", i), IPs: []string{fmt.Sprintf("192.168.1.%d", i+1)}})
		e.Regeln = append(e.Regeln, einstellungen.Regel{ID: fmt.Sprint(i), Domain: fmt.Sprintf("r%d.example", i), Fuer: []string{"alle"}, An: true})
	}
	for i := range namen {
		e.DNS.Namen = append(e.DNS.Namen, einstellungen.Name{Name: fmt.Sprintf("n%d.home", i), Ziel: "192.168.1.5"})
	}
	z := new(atomic.Pointer[regeln.Zustand])
	z.Store(regeln.Neu(e, x, nil))
	return z
}

// BenchmarkSpeicherantwort misst eine Antwort aus dem echten Zwischenspeicher.
func BenchmarkSpeicherantwort(b *testing.B) {
	for _, f := range []struct {
		name  string
		wache bool
		namen int
	}{{"ohne Wache", false, 0}, {"mit Wache", true, 0}, {"mit 20 eigenen Namen", true, 20}} {
		b.Run(f.name, func(b *testing.B) {
			z := haushalt(b, f.namen)
			cfg, err := sdnsEinstellungen(b.TempDir(), z.Load().Einstellungen())
			if err != nil {
				b.Fatal(err)
			}
			s := neuerSpeicher(cfg)
			defer s.Stop()
			q := new(dns.Msg).SetQuestion("www.irgendwas.example.org.", dns.TypeA)
			m := new(dns.Msg).SetReply(q)
			m.RecursionAvailable = true
			m.Answer = append(m.Answer, &dns.CNAME{Hdr: dns.RR_Header{Name: q.Question[0].Name, Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: 3600}, Target: "irgendwas.cdn.example.net."})
			for i := range 4 {
				m.Answer = append(m.Answer, &dns.A{Hdr: dns.RR_Header{Name: "irgendwas.cdn.example.net.", Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 3600}, A: net.IPv4(203, 0, 113, byte(i))})
			}
			s.Store().SetFromResponse(m, false, time.Time{})
			hs := []middleware.Handler{edns.New(cfg)}
			if f.wache {
				hs = append(hs, &Wache{Zustand: z, Protokoll: NeuesProtokoll(10000), Jetzt: time.Now})
			}
			hs = append(hs, s, middleware.HandlerFunc(func(context.Context, *middleware.Chain) { b.Error("nicht aus dem Speicher") }))
			ch := middleware.NewChain(hs)
			l := new(senke)
			b.ReportAllocs()
			for b.Loop() {
				ch.Reset(l, q.Copy())
				ch.AllowDirectPack()
				ch.Next(context.Background())
			}
			if l.zahl != b.N {
				b.Errorf("%d Antworten auf %d Fragen", l.zahl, b.N)
			}
		})
	}
}

// BenchmarkLetzteMitFilter misst, wie lange das Lesen das Schreiben aufhält.
func BenchmarkLetzteMitFilter(b *testing.B) {
	z := haushalt(b, 0).Load()
	p := NeuesProtokoll(10000)
	ip := netip.MustParseAddr("192.168.1.99")
	e := Eintrag{IP: ip, ID: ip.String(), Domain: "www.irgendwas.example.org", Weg: WegSelbst}
	for range 10000 {
		p.Schreibe(e)
	}
	ende := make(chan struct{})
	defer close(ende)
	go func() {
		for {
			select {
			case <-ende:
				return
			default:
				p.Letzte(200, 0, func(e *Eintrag) bool {
					ip, _ := netip.ParseAddr(e.ID)
					return z.GeraetZu(ip) == "x" || strings.Contains(strings.ToLower(e.Domain), "gibtsnicht")
				})
			}
		}
	}()
	laengste := time.Duration(0)
	for b.Loop() {
		t := time.Now()
		p.Schreibe(e)
		laengste = max(laengste, time.Since(t))
		time.Sleep(50 * time.Microsecond)
	}
	b.ReportMetric(float64(laengste.Microseconds()), "µs-längste-Wartezeit")
}
