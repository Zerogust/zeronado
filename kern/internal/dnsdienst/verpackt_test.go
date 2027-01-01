package dnsdienst

import (
	"bytes"
	"testing"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/middleware"
)

type stummerSchreiber struct {
	middleware.ResponseWriter
	b []byte
	m *dns.Msg
}

func (s *stummerSchreiber) WriteMsg(m *dns.Msg) error   { s.m = m; return nil }
func (s *stummerSchreiber) Write(b []byte) (int, error) { s.b = b; return len(b), nil }

// TestVerpackt: Verpackte Antworten bekommen dasselbe Urteil wie entpackte und
// gehen sonst unverändert durch.
func TestVerpackt(t *testing.T) {
	d := &zustand(t).Load().Einstellungen().DNS
	cname := func(von, zu string) dns.RR { return rr(t, von+" 300 IN CNAME "+zu) }
	for name, f := range map[string]struct {
		rrs     []dns.RR
		harmlos bool
	}{
		"nichts":          {nil, true},
		"Adresse":         {[]dns.RR{a("x.example.", "93.184.216.34"), a("x.example.", "2001:db8::1")}, true},
		"Weiterleitung":   {[]dns.RR{cname("x.example.", "y.example."), a("y.example.", "93.184.216.34")}, true},
		"Heimnetz":        {[]dns.RR{a("x.example.", "93.184.216.34"), a("x.example.", "192.168.1.1")}, false},
		"Heimnetz IPv6":   {[]dns.RR{a("x.example.", "fd00::1")}, false},
		"Tracker":         {[]dns.RR{cname("x.example.", "y.example."), cname("y.example.", "z.WERBUNG.example."), a("z.werbung.example.", "93.184.216.34")}, false},
		"anderer Eintrag": {[]dns.RR{rr(t, "x.example. 300 IN TXT \"192.168.1.1 werbung.example\""), rr(t, "x.example. 300 IN MX 10 mail.werbung.example.")}, true},
	} {
		req := new(dns.Msg).SetQuestion("x.example.", dns.TypeA)
		m := new(dns.Msg).SetReply(req)
		m.Answer = f.rrs
		for _, m.Compress = range []bool{false, true} {
			roh, err := m.Pack()
			if err != nil {
				t.Fatal(err)
			}
			neu := func(schutz bool) (*pruefer, *stummerSchreiber) {
				s := new(stummerSchreiber)
				p := &pruefer{ResponseWriter: s, req: req, d: d}
				if schutz {
					p.heim = true
					p.liste = func(n string) string {
						if n == "z.werbung.example" {
							return "Werbung"
						}
						return ""
					}
				}
				return p, s
			}
			p, s := neu(true)
			if _, err := p.Write(roh); err != nil {
				t.Fatal(err)
			}
			if gleich := bytes.Equal(s.b, roh); gleich != f.harmlos || (p.grund == "") != f.harmlos || (s.m == nil) != f.harmlos {
				t.Errorf("%s (gepackt %v): unverändert %v, Grund %q", name, m.Compress, gleich, p.grund)
			}
			p, _ = neu(true)
			if _ = p.WriteMsg(m); (p.grund == "") != f.harmlos {
				t.Errorf("%s entpackt: %q", name, p.grund)
			}
			if p, _ = neu(false); !p.harmlos(roh) {
				t.Errorf("%s ohne Schutz", name)
			}
			p, s = neu(false)
			if p.kurz = true; p.harmlos(roh) {
				t.Errorf("%s: die Gültigkeit wird nicht gekürzt", name)
			}
			// Abgeschnittenes darf weder abstürzen noch als geprüft gelten.
			p, _ = neu(true)
			for n := range len(roh) {
				if p.harmlos(roh[:n]) {
					t.Errorf("%s: %d von %d Bytes gelten als geprüft", name, n, len(roh))
				}
			}
		}
	}
}

func FuzzHarmlos(f *testing.F) {
	m := new(dns.Msg).SetQuestion("x.example.", dns.TypeA)
	m.Answer = []dns.RR{a("x.example.", "192.168.1.1")}
	roh, _ := m.Pack()
	f.Add(roh)
	f.Fuzz(func(t *testing.T, b []byte) {
		liste := func(string) string { return "" }
		p := &pruefer{heim: true, liste: liste}
		// Was als harmlos gilt, darf nach dem Entpacken nichts aus dem Heimnetz enthalten.
		m := new(dns.Msg)
		if p.harmlos(b) && m.Unpack(b) == nil && heimadresse(m) != "" {
			t.Errorf("übersehen: %v", m)
		}
	})
}
