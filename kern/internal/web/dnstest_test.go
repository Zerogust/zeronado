package web

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/miekg/dns"

	"dnsblocker/internal/einstellungen"
)

// horche startet einen DNS-Server, der jede Frage mit rcode beantwortet.
func horche(t *testing.T, rcode int) string {
	t.Helper()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &dns.Server{PacketConn: c, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, q *dns.Msg) {
		_ = w.WriteMsg(new(dns.Msg).SetRcode(q, rcode))
	})}
	go func() { _ = s.ActivateAndServe() }()
	t.Cleanup(func() { _ = s.Shutdown() })
	return c.LocalAddr().String()
}

func TestDNSTest(t *testing.T) {
	p := aufbau(t)
	gut, abweisend := horche(t, dns.RcodeSuccess), horche(t, dns.RcodeRefused)
	stumm, err := net.ListenPacket("udp", "127.0.0.1:0") // nimmt an, antwortet nie
	if err != nil {
		t.Fatal(err)
	}
	defer stumm.Close()
	p.s.Beginn.Adressen = []string{gut}
	if err := p.s.Kern.Aendere(func(e *einstellungen.Einstellungen) error {
		e.Aufloesung.Modus = einstellungen.ModusReserve
		e.Aufloesung.Anbieter = []einstellungen.Anbieter{
			{Name: "Gut", Adresse: gut, An: true, Klartext: true},
			{Name: "Weist ab", Adresse: abweisend, An: true, Klartext: true},
			{Name: "Stumm", Adresse: stumm.LocalAddr().String(), An: true, Klartext: true},
			{Name: "Aus", Adresse: gut, Klartext: true},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	pruefe := func(nurAn bool) map[string]dnsZeile {
		ctx, stopp := context.WithTimeout(t.Context(), 10*time.Second)
		defer stopp()
		m := map[string]dnsZeile{}
		for _, z := range p.s.dnsZeilen(ctx, []haServer{{Hier: true, Name: "ich", Adresse: "192.0.2.1"}}, nurAn) {
			m[z.Name] = z
		}
		return m
	}
	m := pruefe(true)
	if z := m["Gut"]; !z.Ok || !z.Geprueft || !z.An {
		t.Errorf("Gut: %+v", z)
	}
	if z := m["Weist ab"]; z.Ok || !z.Geprueft || z.Text == "" {
		t.Errorf("Weist ab: %+v", z)
	}
	if z := m["Stumm"]; z.Ok || z.Text != "Keine Antwort" {
		t.Errorf("Stumm: %+v", z)
	}
	if z := m["Aus"]; z.Geprueft || z.An {
		t.Errorf("Aus wurde ungefragt geprüft: %+v", z)
	}
	if z := m["ich"]; !z.Ok || z.Adresse != "192.0.2.1" {
		t.Errorf("dieser Server: %+v", z)
	}
	if z := m["Eigenes Auflösen"]; z.Ok || z.Text == "" {
		t.Errorf("ohne laufenden Dienst: %+v", z)
	}
	if z := pruefe(false)["Aus"]; !z.Ok || !z.Geprueft || z.An {
		t.Errorf("Aus auf Wunsch: %+v", z)
	}
}

func TestDNSTestGemeinsameAdresse(t *testing.T) {
	p := aufbau(t)
	_, port, _ := net.SplitHostPort(horche(t, dns.RcodeServerFailure))
	p.s.Beginn.Adressen = []string{"0.0.0.0:" + port}
	if err := p.s.Kern.Aendere(func(e *einstellungen.Einstellungen) error {
		e.Ausfall.An, e.Ausfall.Partner, e.Ausfall.Adresse = true, "x", netip.MustParseAddr("127.0.0.1")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, z := range p.s.dnsZeilen(t.Context(), []haServer{{Name: "zweiter", Adresse: "127.0.0.1", Haelt: true}}, true) {
		if z.Art == testGemeinsam && (z.Name != "zweiter" || z.Ok || z.Text != warumNicht(errGestoert)) {
			t.Errorf("gemeinsame Adresse: %+v", z)
		}
	}
}
