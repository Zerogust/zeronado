package dnsdienst

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/middleware"

	"dnsblocker/internal/einstellungen"
)

func TestSpeicher(t *testing.T) {
	e := einstellungen.Vorgabe()
	ordner := t.TempDir()
	cfg, err := sdnsEinstellungen(ordner, e)
	if err != nil {
		t.Fatal(err)
	}
	s := neuerSpeicher(cfg)
	t.Cleanup(func() { s.Stop() })
	verbunden := 0
	s.SetTrustAnchors(func() []dns.RR { verbunden++; return nil })

	frage := func(name string) *dns.Msg { return new(dns.Msg).SetQuestion(name, dns.TypeA) }
	lager := s.Store() // hält die Auflösung dauerhaft
	merke := func(name string) {
		m := new(dns.Msg).SetReply(frage(name))
		m.Answer = []dns.RR{rr(t, name+" 3600 IN A 192.0.2.1")}
		lager.SetFromResponse(m, false, time.Time{})
	}
	da := func(name string) bool { _, ok := lager.Get(frage(name)); return ok }
	merke("a.example.")
	merke("b.example.")
	if !da("a.example.") || s.Stand().Eintraege != 2 {
		t.Fatalf("nichts gemerkt: %+v", s.Stand())
	}

	// Unveränderte Einstellungen lassen alles, wie es ist.
	vorher := s.jetzt.Load()
	if err := s.Setze(&e.DNS); err != nil || s.jetzt.Load() != vorher {
		t.Fatalf("grundlos getauscht: %v", err)
	}
	e.DNS.Speicher = 5000
	if err := s.Setze(&e.DNS); err != nil {
		t.Fatal(err)
	}
	if x := s.Stand(); s.jetzt.Load() == vorher || x.Platz != 5000 || x.Eintraege != 2 || !da("b.example.") {
		t.Errorf("neue Größe verliert den Inhalt: %+v", x)
	}
	if verbunden == 0 {
		t.Error("der neue Speicher ist nicht verbunden")
	}

	s.Vergiss("a.example")
	if da("a.example.") || !da("b.example.") {
		t.Error("eine Domain vergessen klappt nicht")
	}
	datei := filepath.Join(ordner, "aufloesung", "cache.snapshot")
	if _, err := os.Stat(datei); err != nil {
		t.Fatal(err)
	}
	if err := s.Leere(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(datei); da("b.example.") || s.Stand().Eintraege != 0 || !os.IsNotExist(err) {
		t.Errorf("nicht leer: %+v, Datei %v", s.Stand(), err)
	}
	merke("c.example.")
	if !da("c.example.") {
		t.Error("nach dem Leeren wird nichts mehr gemerkt")
	}
}

func TestHaltbar(t *testing.T) {
	for _, f := range []struct {
		von, bis int
		kommt    string
		will     uint32
	}{{0, 0, "5", 5}, {60, 0, "5", 60}, {60, 0, "300", 300}, {0, 600, "86400", 600}, {60, 600, "300", 300}} {
		z := zustand(t)
		d := &z.Load().Einstellungen().DNS
		d.MerkenMin, d.MerkenMax = f.von, f.bis
		original := rr(t, "x.example. "+f.kommt+" IN A 192.0.2.1")
		ch := middleware.NewChain([]middleware.Handler{&haltbar{z}, middleware.HandlerFunc(antworte(dns.RcodeSuccess, original))})
		l := new(leitung)
		ch.Reset(l, new(dns.Msg).SetQuestion("x.example.", dns.TypeA))
		ch.Next(context.Background())
		if l.zahl != 1 || l.antwort.Answer[0].Header().Ttl != f.will {
			t.Errorf("%+v: %v", f, l.antwort)
		}
	}
}
