package zeiten

import (
	"net/netip"
	"testing"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/listen"
	"dnsblocker/internal/regeln"
)

// Ein Gerät ohne feste Adresse darf sein Limit von unterwegs nicht umgehen.
func TestUnterwegsZaehlt(t *testing.T) {
	t.Parallel()
	e := einstellungen.Vorgabe()
	e.Geraete = []einstellungen.Geraet{{ID: "mia", Name: "Mia", Gruppe: "kinder", MAC: "02:00:00:00:00:07"}}
	e.Kinder.Zeiten = []einstellungen.Zeitkonto{{ID: "v", Name: "Video", Fuer: []string{"g:kinder"}, Kategorien: []string{"Streaming"}, An: true}}
	if err := e.Pruefe(); err != nil {
		t.Fatal(err)
	}
	z := regeln.Neu(e, listen.NeuerIndex(len(e.Listen)), nil)
	b, err := Oeffne(t.TempDir(), func() *regeln.Zustand { return z })
	if err != nil {
		t.Fatal(err)
	}
	j := time.Now()
	mittag := time.Date(j.Year(), j.Month(), j.Day(), 12, 0, 0, 0, time.Local)
	b.Nimm(dnsdienst.Eintrag{Zeit: mittag, ID: "mia", IP: netip.Addr{}, Domain: "x.example", Kategorie: "Streaming", Weg: dnsdienst.WegSelbst})
	if n, _, _ := b.Stand("v", "mia", mittag); n != 1 {
		t.Errorf("%d statt 1 Minute", n)
	}
}
