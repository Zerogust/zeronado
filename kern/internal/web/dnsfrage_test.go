package web

import (
	"net"
	"strings"
	"testing"

	"github.com/miekg/dns"

	"dnsblocker/internal/einstellungen"
)

func TestDNSFrage(t *testing.T) {
	p := aufbau(t)
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &dns.Server{PacketConn: c, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, q *dns.Msg) {
		m := new(dns.Msg).SetReply(q)
		rr, _ := dns.NewRR(q.Question[0].Name + " 60 IN A 192.0.2.7")
		m.Answer = []dns.RR{rr}
		_ = w.WriteMsg(m)
	})}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	gut, gestoert := c.LocalAddr().String(), horche(t, dns.RcodeServerFailure)
	if err := p.s.Kern.Aendere(func(e *einstellungen.Einstellungen) error {
		e.Aufloesung.Anbieter = []einstellungen.Anbieter{{Name: "Gut", Adresse: gut, Klartext: true}, {Name: "Gestört", Adresse: gestoert, An: true, Klartext: true}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	type antwort struct {
		Ok            bool
		Ergebnis, Roh string
		Text          string
		Antworten     []dnsEintrag
	}
	frage := func(wer, domain, typ, adresse string, will int) (x antwort) {
		t.Helper()
		var ziel any
		if will == 200 {
			ziel = &x
		}
		p.will(wer, "POST", "dns-frage", map[string]any{"domain": domain, "typ": typ, "adresse": adresse}, will, ziel)
		return x
	}
	if x := frage("admin", "beispiel.de", "A", gut, 200); !x.Ok || x.Ergebnis != "NOERROR" || len(x.Antworten) != 1 || x.Antworten[0] != (dnsEintrag{"beispiel.de", "A", 60, "192.0.2.7"}) || !strings.Contains(x.Roh, "192.0.2.7") {
		t.Errorf("Gut: %+v", x)
	}
	if x := frage("admin", "beispiel.de", "A", gestoert, 200); !x.Ok || x.Ergebnis != "SERVFAIL" || x.Roh == "" {
		t.Errorf("Absage geht verloren: %+v", x)
	}
	if x := frage("admin", "beispiel.de", "A", "", 200); x.Ok || x.Text == "" {
		t.Errorf("ohne laufenden Dienst: %+v", x)
	}
	frage("admin", "beispiel.de", "A", "192.0.2.1:53", 400) // nicht eingerichtet
	frage("admin", "beispiel.de", "ANY", gut, 400)
	frage("admin", "kein name", "A", gut, 400)
	frage("eltern", "beispiel.de", "A", gut, 403)
}
