package kern

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"dnsblocker/internal/einstellungen"
)

// Sperren mit dem früheren Namen einer Kategorie müssen weiter greifen, egal ob
// sie aus der Datei, vom Hauptserver oder aus einem Skript kommen.
func TestFruehererKategoriename(t *testing.T) {
	t.Parallel()
	o := t.TempDir()
	e := einstellungen.Vorgabe()
	e.Regeln = append(e.Regeln, einstellungen.Regel{ID: "p", Kategorien: []string{einstellungen.Pornografie}, Fuer: []string{"alle"}, An: true})
	datei := filepath.Join(o, "einstellungen.json")
	if err := einstellungen.Sichere(datei, e); err != nil {
		t.Fatal(err)
	}
	roh, _ := os.ReadFile(datei)
	alt := strings.ReplaceAll(string(roh), `"`+einstellungen.Pornografie+`"`, `"Nicht jugendfrei"`)
	if alt == string(roh) {
		t.Fatal("Testdatei ohne alten Namen")
	}
	if err := os.WriteFile(datei, []byte(alt), 0o600); err != nil {
		t.Fatal(err)
	}
	k, err := Oeffne(o)
	if err != nil {
		t.Fatal(err)
	}
	sperrt := func(wo string) {
		t.Helper()
		for _, r := range k.Einstellungen().Regeln {
			if r.ID == "p" && slices.Equal(r.Kategorien, []string{einstellungen.Pornografie}) {
				return
			}
		}
		t.Errorf("%s: alter Name gilt noch", wo)
	}
	sperrt("aus der Datei")
	err = k.Uebernimm(func(e *einstellungen.Einstellungen) error {
		for i := range e.Regeln {
			if e.Regeln[i].ID == "p" {
				e.Regeln[i].Kategorien = []string{"Nicht jugendfrei"}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sperrt("vom Hauptserver")
}
