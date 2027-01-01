package web

import (
	"context"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/miekg/dns"

	"dnsblocker/internal/dnsdienst"
)

func TestGeraetBehaeltAdressen(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	macs := func() []string {
		for _, g := range p.s.Kern.Einstellungen().Geraete {
			if g.ID == "tab" {
				return g.AlleMACs()
			}
		}
		return nil
	}
	n := len(macs())
	for _, m := range []string{"02:00:00:00:00:01", "02-00-00-00-00-02", "02:00:00:00:00:01"} {
		p.will("admin", "POST", "geraete/tab/mac", map[string]any{"mac": m, "gehoert": true}, 200, nil)
	}
	if l := macs(); len(l) != n+2 || !slices.Contains(l, "02:00:00:00:00:02") {
		t.Fatalf("%v", l)
	}
	p.will("admin", "POST", "geraete/lap/mac", map[string]any{"mac": "02:00:00:00:00:01", "gehoert": true}, 400, nil)
	p.will("admin", "POST", "geraete/tab/mac", map[string]any{"mac": "quatsch", "gehoert": true}, 400, nil)
}

// Eine Kennung gilt nur, solange Zugang und Gerät da sind.
func TestZugangUnterwegs(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	var gefragt string
	frage := p.s.FrageUnterwegs(func(_ context.Context, _ netip.Addr, g string, _ *dns.Msg) (*dns.Msg, error) {
		gefragt = g
		return new(dns.Msg), nil
	})
	geht := func(k string) bool {
		_, err := frage(t.Context(), netip.MustParseAddr("203.0.113.5"), k, new(dns.Msg))
		return err == nil
	}
	p.will("admin", "PUT", "unterwegs", map[string]any{"name": "dns.beispiel.example"}, 200, nil)
	p.will("admin", "PUT", "unterwegs/zugaenge", map[string]any{"name": "Handy", "an": true}, 400, nil)
	var z struct{ ID string }
	p.will("admin", "PUT", "unterwegs/zugaenge", map[string]any{"name": "Handy", "geraet": "tab", "an": true}, 200, &z)
	kennung := func() string { return p.s.Kern.Einstellungen().Unterwegs.Zugaenge[0].Kennung }
	alt := kennung()
	if !geht(alt) || gefragt != "tab" || geht("falsch") {
		t.Fatalf("Gerät %q", gefragt)
	}
	p.will("admin", "PUT", "unterwegs", map[string]any{"zugaenge": []any{}}, 200, nil)
	p.will("admin", "PUT", "unterwegs/zugaenge", map[string]any{"id": z.ID, "name": "Handy", "geraet": "tab", "an": true, "neue_kennung": true}, 200, nil)
	if geht(alt) || !geht(kennung()) {
		t.Fatal("die alte Kennung gilt noch")
	}
	neu := kennung()
	p.will("admin", "DELETE", "geraete/tab", nil, 200, nil)
	if geht(neu) || len(p.s.Kern.Einstellungen().Unterwegs.Zugaenge) != 0 {
		t.Fatal("gelöschtes Gerät darf noch fragen")
	}
}

func TestStolperfallenNurEigene(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	var k struct{ Katalog []struct{ Domains []string } }
	p.will("eltern", "GET", "stolperfallen", nil, 200, &k)
	p.s.Protokoll.Schreibe(dnsdienst.Eintrag{Zeit: time.Now(), ID: "tab", Domain: "www." + k.Katalog[0].Domains[0], Weg: dnsdienst.WegBlockiert, Code: "L1"})
	var v struct{ Vorschlaege []struct{ Treffer []string } }
	p.will("eltern", "GET", "stolperfallen?geraet=tab", nil, 200, &v)
	if len(v.Vorschlaege) == 0 {
		t.Fatal("kein Vorschlag")
	}
	p.will("eltern", "GET", "stolperfallen?geraet=lap", nil, 403, nil)
}
