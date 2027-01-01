package web

import (
	"testing"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/kern"
	"dnsblocker/internal/probelauf"
	"dnsblocker/internal/regeln"
)

func TestVerlauf(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	p.will("admin", "DELETE", "geraete/lap", nil, 200, nil)
	p.will("eltern", "DELETE", "regeln/kinder", nil, 200, nil)
	p.will("admin", "POST", "pause", map[string]any{"minuten": 5}, 200, nil)
	var l []kern.Aenderung
	p.will("admin", "GET", "verlauf", nil, 200, &l)
	if len(l) != 2 || l[0].Wer != "eltern" || l[1].Wer != "Robin" || l[1].Was != "Geräte: entfernt" {
		t.Fatalf("%+v", l)
	}
	p.will("admin", "POST", "verlauf/"+l[1].ID, nil, 200, nil)
	if e := p.s.Kern.Einstellungen(); len(e.Geraete) != 3 || len(e.Regeln) != 4 {
		t.Errorf("nicht zurückgeholt: %+v %+v", e.Geraete, e.Regeln)
	}
	// Auch das Zurückholen lässt sich zurücknehmen.
	p.will("admin", "GET", "verlauf", nil, 200, &l)
	p.will("admin", "POST", "verlauf/"+l[0].ID, nil, 200, nil)
	if e := p.s.Kern.Einstellungen(); len(e.Geraete) != 2 || len(e.Regeln) != 3 {
		t.Errorf("%+v %+v", e.Geraete, e.Regeln)
	}
	for _, id := range []string{"0", "..%2F..%2Feinstellungen", "0000000000000000001"} {
		p.will("admin", "POST", "verlauf/"+id, nil, 404, nil)
	}
	for range 55 {
		p.will("admin", "PUT", "listen", map[string]any{"adresse": "https://a.example/x"}, 200, nil)
		p.will("admin", "DELETE", "listen/"+p.s.Kern.Einstellungen().Listen[0].ID, nil, 200, nil)
	}
	if n := len(p.s.Kern.Verlauf()); n != 50 {
		t.Errorf("%d Stände aufgehoben", n)
	}
}

func TestProbelauf(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	eintrag := func(id, domain string) dnsdienst.Eintrag {
		return dnsdienst.Eintrag{Zeit: time.Now(), ID: id, Domain: domain, Weg: dnsdienst.WegSelbst, Grund: regeln.Probelauf + "Liste: Werbung"}
	}
	p.will("eltern", "POST", "probe/lap", map[string]any{"minuten": 5}, 403, nil)
	p.will("eltern", "POST", "probe/mia", map[string]any{"minuten": 31}, 400, nil)
	p.will("eltern", "POST", "probe/mia", map[string]any{"minuten": 5}, 200, nil)
	if !p.s.Probe.Laeuft("mia", time.Now()) || p.s.Probe.Laeuft("tab", time.Now()) {
		t.Fatal("falsches Gerät")
	}
	p.s.Probe.Nimm(eintrag("mia", "noetig.example"))
	p.s.Probe.Nimm(eintrag("mia", "noetig.example"))
	p.s.Probe.Nimm(eintrag("tab", "fremd.example"))
	var e probelauf.Ergebnis
	p.will("eltern", "GET", "probe/mia", nil, 200, &e)
	if !e.Laeuft || len(e.Funde) != 1 || e.Funde[0].Zahl != 2 || e.Funde[0].Grund != "Liste: Werbung" {
		t.Errorf("%+v", e)
	}

	// Ein zweiter Server übernimmt Lauf, Funde und Ende.
	b := probelauf.Neu()
	gleiche := func() {
		roh, _ := p.s.Probe.Teile()
		if err := b.Mische(roh, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	gleiche()
	if x, _ := b.Stand("mia", time.Now()); !x.Laeuft || len(x.Funde) != 1 {
		t.Errorf("%+v", x)
	}
	p.will("eltern", "POST", "probe/mia/frei", map[string]any{"domains": []string{"noetig.example"}, "alle": true}, 403, nil)
	p.will("eltern", "POST", "probe/mia/frei", map[string]any{"domains": []string{"noetig.example"}}, 200, nil)
	gleiche()
	if p.s.Probe.Laeuft("mia", time.Now()) || b.Laeuft("mia", time.Now()) {
		t.Error("läuft nach der Freigabe weiter")
	}
	r := p.s.Kern.Einstellungen().Regeln
	if x := r[len(r)-1]; !x.Erlauben || x.Domain != "noetig.example" || x.Fuer[0] != "d:mia" {
		t.Errorf("%+v", x)
	}
}
