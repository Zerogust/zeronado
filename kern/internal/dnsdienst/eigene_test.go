package dnsdienst

import (
	"net"
	"strings"
	"testing"

	"github.com/miekg/dns"

	"dnsblocker/internal/einstellungen"
)

// TestAnfrageseite prüft den festen Namen, die Umleitung und den Grund in der Antwort.
func TestAnfrageseite(t *testing.T) {
	z := zustand(t)
	e := z.Load().Einstellungen()
	e.Kinder.Seite.Adresse, e.Kinder.Seite.Umleiten = "192.168.1.2", true
	e.Kinder.NurErlaubt = []string{"alle"}
	for name, soll := range map[string]string{"internet.home.": WegEigen, "gesperrt.example.": WegBlockiert} {
		l, x := stelle(z, new(Reserve), name, dns.TypeA, antworte(dns.RcodeSuccess))
		if x.Weg != soll || len(l.antwort.Answer) != 1 || l.antwort.Answer[0].(*dns.A).A.String() != "192.168.1.2" {
			t.Errorf("%s: %+v %v", name, x, l.antwort)
		}
	}
	e.Kinder.NurErlaubt = nil
	l, x := stelle(z, new(Reserve), "werbung.example.", dns.TypeA, antworte(dns.RcodeSuccess))
	if x.Code != "L1" || l.antwort.Answer[0].(*dns.A).A.String() == "192.168.1.2" {
		t.Errorf("Werbung umgeleitet: %+v %v", x, l.antwort)
	}
	q := new(dns.Msg)
	q.SetQuestion("x.example.", dns.TypeA)
	q.SetEdns0(1232, false)
	m := blockAntwort(q, &e.DNS, "R1", "Regel")
	if o := m.IsEdns0(); o == nil || len(o.Option) != 1 || o.Option[0].(*dns.EDNS0_EDE).ExtraText != "R1 Regel" {
		t.Errorf("%v", m)
	}
}

// TestEigene prüft Antworten, die nicht aus dem Internet kommen.
func TestEigene(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		if r.Question[0].Qtype == dns.TypeA {
			m.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: r.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60}, A: net.IPv4(203, 0, 113, 9)}}
		}
		_ = w.WriteMsg(m)
	})}
	go func() { _ = s.ActivateAndServe() }()
	t.Cleanup(func() { _ = s.Shutdown() })

	z := zustand(t)
	d := &z.Load().Einstellungen().DNS
	d.Namen = []einstellungen.Name{{Name: "nas", Ziel: "192.168.1.5"}, {Name: "*.heim.example", Ziel: "192.168.1.6"}, {Name: "werbung.example", Ziel: "192.168.1.7"}}
	d.Weiter = []einstellungen.Weiter{{Domain: "fritz.box", Adresse: pc.LocalAddr().String()}}
	d.SafeSearch, d.YouTube, d.OhneIPv6 = []string{"alle"}, "streng", true
	erneuere(t, z)
	selbstTest = pc.LocalAddr().String()
	t.Cleanup(func() { selbstTest = "" })
	for _, f := range []struct {
		name, soll string
		typ        uint16
		weg        string
	}{
		{"nas.", "192.168.1.5", dns.TypeA, WegEigen},
		{"nas.", "", dns.TypeAAAA, WegEigen},
		{"5.1.168.192.in-addr.arpa.", "nas.", dns.TypePTR, WegEigen},
		{"a.b.heim.example.", "192.168.1.6", dns.TypeA, WegEigen},
		{"heim.example.", "", dns.TypeA, WegSelbst},
		{"werbung.example.", "192.168.1.7", dns.TypeA, WegEigen},
		{"drucker.fritz.box.", "203.0.113.9", dns.TypeA, WegEigen},
		{"nichtfritz.box.", "", dns.TypeA, WegSelbst},
		{"www.google.de.", "forcesafesearch.google.com.", dns.TypeA, WegEigen},
		{"www.google.co.uk.", "forcesafesearch.google.com.", dns.TypeA, WegEigen},
		{"www.google.de.", "", dns.TypeHTTPS, WegEigen},
		{"mail.google.com.", "", dns.TypeA, WegSelbst},
		{"www.youtube.com.", "restrict.youtube.com.", dns.TypeA, WegEigen},
		{"irgendwo.example.", "", dns.TypeAAAA, WegEigen},
	} {
		l, e := stelle(z, new(Reserve), f.name, f.typ, antworte(dns.RcodeSuccess))
		if e.Weg != f.weg || l.antwort == nil {
			t.Errorf("%s: %+v", f.name, e)
			continue
		}
		a := ""
		for _, x := range l.antwort.Answer {
			a += x.String() + "\n"
		}
		if f.soll == "" && a != "" || !strings.Contains(a, f.soll) {
			t.Errorf("%s %s: %q statt %q", f.name, dns.TypeToString[f.typ], a, f.soll)
		}
	}
	// Eine Sperre geht vor SafeSearch und ausgeschaltetem IPv6.
	d.Namen = nil
	erneuere(t, z)
	if _, e := stelle(z, new(Reserve), "werbung.example.", dns.TypeAAAA, antworte(dns.RcodeSuccess)); e.Weg != WegBlockiert {
		t.Errorf("Sperre umgangen: %+v", e)
	}
	for art, rcode := range map[string]int{einstellungen.AntwortNull: dns.RcodeSuccess, einstellungen.AntwortNXDomain: dns.RcodeNameError, einstellungen.AntwortRefused: dns.RcodeRefused} {
		d.Blockantwort, d.SperrTTL = art, 7
		l, _ := stelle(z, new(Reserve), "werbung.example.", dns.TypeA, antworte(dns.RcodeSuccess))
		if l.antwort.Rcode != rcode || (len(l.antwort.Answer) == 1) != (art == einstellungen.AntwortNull) {
			t.Errorf("%s: %v", art, l.antwort)
		}
	}
}
