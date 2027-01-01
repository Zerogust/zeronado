package verbund

import (
	"context"
	"errors"
	"testing"
)

// TestErneut prüft die Rückmeldung an den Hauptserver und das erneute Übertragen.
func TestErneut(t *testing.T) {
	h, n := paar(t)
	koppel(t, h, n)
	ctx := context.Background()
	gleich := func() Neben { t.Helper(); return h.Nebenserver()[0] }
	n.Gleiche(ctx)
	n.Gleiche(ctx)
	if x := gleich(); !x.Gleich || x.GleichSeit.IsZero() || !n.Folgt().Gleich {
		t.Fatalf("nach dem Koppeln: %+v", x)
	}
	h.daten = "\"anders\""
	n.Gleiche(ctx)
	if gleich().Gleich {
		t.Error("gilt als gleich, bevor der Nebenserver es bestätigt")
	}
	n.Gleiche(ctx)
	if !gleich().Gleich || n.daten != h.daten {
		t.Error("Änderung nicht bestätigt")
	}
	// Der Nebenserver hat etwas verloren, die Prüfsumme merkt es nicht.
	n.daten = "verloren"
	n.Gleiche(ctx)
	if n.daten != "verloren" {
		t.Fatal("überträgt ohne Anlass")
	}
	if err := h.Erneut(ctx); err != nil || gleich().Gleich {
		t.Fatalf("Erneut am Hauptserver: %v", err)
	}
	n.Gleiche(ctx)
	n.Gleiche(ctx)
	if !gleich().Gleich || n.daten != h.daten {
		t.Error("Erneut am Hauptserver überträgt nicht")
	}
	n.daten = "verloren"
	if err := n.Erneut(ctx); err != nil || n.daten != h.daten {
		t.Errorf("Erneut am Nebenserver: %v", err)
	}
	// Eine Ablehnung sieht der Hauptserver, und sie heilt von selbst.
	ueber := n.Uebernimm
	n.Uebernimm = func([]byte) error { return errors.New("Platte voll") }
	if n.Erneut(ctx) == nil {
		t.Error("Ablehnung nicht gemeldet")
	}
	n.Gleiche(ctx)
	if x := gleich(); x.Gleich || x.Meldung.Abgelehnt != "Platte voll" || n.Folgt().Gleich {
		t.Errorf("Ablehnung: %+v", x)
	}
	n.Uebernimm = ueber
	n.Gleiche(ctx)
	n.Gleiche(ctx)
	if x := gleich(); !x.Gleich || x.Meldung.Abgelehnt != "" || n.Folgt().Fehler != "" {
		t.Errorf("nicht geheilt: %+v", x)
	}
}
