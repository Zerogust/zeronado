package verbund

import (
	"encoding/json"
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"dnsblocker/internal/ausfall"
	"dnsblocker/internal/einstellungen"
	meldungen "dnsblocker/internal/meldungen/vorgaben"
	"dnsblocker/internal/verschluesselt"
)

func TestStand(t *testing.T) {
	t.Parallel()
	haupt, neben := einstellungen.Vorgabe(), einstellungen.Vorgabe()
	haupt.Ausfall = ausfall.Einstellungen{An: true, Partner: "p", Adresse: netip.MustParseAddr("192.168.1.9"), Schnittstelle: "eth0"}
	haupt.Betrug.Ausnahmen = []string{"haupt.example"}
	haupt.Waechter.Lerntage = 30
	neben.Ausfall = ausfall.Einstellungen{An: true, Partner: "n", Schnittstelle: "eth1", Port: 7}
	neben.Betrug.Ausnahmen = []string{"neben.example", "zwei.example"}
	neben.Waechter.Lerntage = 7

	roh, err := json.Marshal(teile(haupt))
	if err != nil {
		t.Fatal(err)
	}
	if haupt.Ausfall.Schnittstelle != "eth0" {
		t.Error("teile verändert die Einstellungen")
	}

	e := neben.Kopie()
	if err := uebernimm(e, roh); err != nil {
		t.Fatal(err)
	}
	soll := haupt.Ausfall
	soll.Schnittstelle = "eth1"
	if e.Ausfall != soll {
		t.Errorf("Ausfall: %+v", e.Ausfall)
	}
	if !reflect.DeepEqual(e.Betrug, haupt.Betrug) || !reflect.DeepEqual(e.Waechter, haupt.Waechter) {
		t.Errorf("nicht übernommen: %+v %+v", e.Betrug, e.Waechter)
	}
	if neben.Betrug.Ausnahmen[0] != "neben.example" {
		t.Error("uebernimm schreibt in den laufenden Stand")
	}

	// Ein älterer Hauptserver kennt die Felder nicht.
	var m map[string]json.RawMessage
	if err := json.Unmarshal(roh, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"ausfall", "betrug", "waechter"} {
		if m[k] == nil {
			t.Errorf("%s fehlt im Stand", k)
		}
		delete(m, k)
	}
	if roh, err = json.Marshal(m); err != nil {
		t.Fatal(err)
	}
	e = neben.Kopie()
	if err := uebernimm(e, roh); err != nil {
		t.Fatal(err)
	}
	if e.Ausfall != neben.Ausfall || !reflect.DeepEqual(e.Betrug, neben.Betrug) || !reflect.DeepEqual(e.Waechter, neben.Waechter) {
		t.Errorf("gelöscht: %+v %+v %+v", e.Ausfall, e.Betrug, e.Waechter)
	}
}

// Löscht der Hauptserver ein Ziel, darf das am Nebenserver nichts mehr nennen,
// auch nicht in dem, was nur dieser kennt.
func TestStandOhneGeloeschte(t *testing.T) {
	t.Parallel()
	haupt := einstellungen.Vorgabe()
	haupt.Gruppen = append(haupt.Gruppen, einstellungen.Gruppe{ID: "gx", Name: "Gx"}, einstellungen.Gruppe{ID: "gy", Name: "Gy"})
	haupt.Netze = append(haupt.Netze, einstellungen.Netz{ID: "nx", Name: "Nx", Bereich: "10.77.0.0/24"}, einstellungen.Netz{ID: "ny", Name: "Ny", Bereich: "10.78.0.0/24"})
	haupt.Geraete = append(haupt.Geraete, einstellungen.Geraet{ID: "dx", Name: "Dx", Gruppe: "gy", IPs: []string{"10.77.0.2"}}, einstellungen.Geraet{ID: "dy", Name: "Dy", Gruppe: "gy", IPs: []string{"10.77.0.3"}})

	neben := haupt.Kopie()
	neben.Webfilter.Geraete = []string{"dx", "dy"}
	neben.Unterwegs.Zugaenge = []verschluesselt.Zugang{
		{ID: "a", Name: "Dx", Geraet: "dx", Kennung: verschluesselt.NeueKennung()},
		{ID: "b", Name: "Dy", Geraet: "dy", Kennung: verschluesselt.NeueKennung()},
	}
	neben.Meldungen.Bericht.Ziele = []string{"d:dx", "d:dy", "g:gx", "g:gy"}
	neben.Meldungen.Vorwarnung.Empfaenger = []meldungen.Empfaenger{{ID: "k", Fuer: []string{"d:dx", "g:gy"}, Weg: meldungen.Ntfy, Adresse: "https://ntfy.example", Thema: "kind"}}
	neben.Waechter.Mit = []string{"dx", "dy"}
	if err := neben.Pruefe(); err != nil {
		t.Fatal("Ausgangslage: ", err)
	}

	haupt.EntferneZiel("d:dx")
	haupt.EntferneZiel("g:gx")
	haupt.EntferneZiel("n:nx")
	haupt.Geraete = slices.DeleteFunc(haupt.Geraete, func(d einstellungen.Geraet) bool { return d.ID == "dx" })
	haupt.Gruppen = slices.DeleteFunc(haupt.Gruppen, func(g einstellungen.Gruppe) bool { return g.ID == "gx" })
	haupt.Netze = slices.DeleteFunc(haupt.Netze, func(n einstellungen.Netz) bool { return n.ID == "nx" })
	if err := haupt.Pruefe(); err != nil {
		t.Fatal("Hauptserver: ", err)
	}
	roh, err := json.Marshal(teile(haupt))
	if err != nil {
		t.Fatal(err)
	}
	// Ohne waechter bleibt der eigene, auch der darf dx nicht mehr nennen.
	var m map[string]json.RawMessage
	if err := json.Unmarshal(roh, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"meldungen", "sicherung", "ipv6", "unterwegs", "webfilter"} {
		if m[k] != nil {
			t.Errorf("%s gehört dem einzelnen Server", k)
		}
	}
	delete(m, "waechter")
	alt, _ := json.Marshal(m)

	for i, roh := range [][]byte{roh, alt} {
		e := neben.Kopie()
		if err := uebernimm(e, roh); err != nil {
			t.Fatal(err)
		}
		if err := e.Pruefe(); err != nil {
			t.Errorf("%d: %v", i, err)
		}
		if g := e.Webfilter.Geraete; !slices.Equal(g, []string{"dy"}) {
			t.Errorf("Webfilter: %v", g)
		}
		if z := e.Unterwegs.Zugaenge; len(z) != 1 || z[0].Geraet != "dy" {
			t.Errorf("Unterwegs: %+v", z)
		}
		if z := e.Meldungen.Ziele(); !slices.Equal(z, []string{"d:dy", "g:gy", "g:gy"}) {
			t.Errorf("Meldungen: %v", z)
		}
		if soll := [][]string{{}, {"dy"}}[i]; !slices.Equal(e.Waechter.Mit, soll) {
			t.Errorf("Wächter: %v statt %v", e.Waechter.Mit, soll)
		}
	}
}
