package einstellungen

import (
	"slices"
	"testing"
)

func TestBenenneKategorienUm(t *testing.T) {
	t.Parallel()
	const alt = "Nicht jugendfrei"
	e := &Einstellungen{Regeln: []Regel{{Kategorien: []string{"Dating", alt, Pornografie}}, {Domain: "a.example"}}}
	e.Kinder.Zeiten = []Zeitkonto{{Kategorien: []string{alt}, Ausnahmen: []string{alt, "Lernen"}}}
	if !e.BenenneKategorienUm() || e.BenenneKategorienUm() {
		t.Error("meldet die Änderung falsch")
	}
	z := e.Kinder.Zeiten[0]
	if !slices.Equal(e.Regeln[0].Kategorien, []string{"Dating", Pornografie}) || !slices.Equal(z.Kategorien, []string{Pornografie}) || !slices.Equal(z.Ausnahmen, []string{Pornografie, "Lernen"}) {
		t.Errorf("%v %v", e.Regeln, z)
	}
	if e.Regeln[1].Kategorien != nil {
		t.Error("leere Aufzählung verändert")
	}
	m := map[string]uint32{alt: 2, Pornografie: 3, "KI": 1}
	HeutigeZahlen(m)
	HeutigeZahlen(nil)
	if len(m) != 2 || m[Pornografie] != 5 {
		t.Error(m)
	}
}
