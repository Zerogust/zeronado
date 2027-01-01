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

func buch(t *testing.T, ordner string) *Buch {
	t.Helper()
	e := einstellungen.Vorgabe()
	e.Geraete = []einstellungen.Geraet{{ID: "mia", Name: "Mia", Gruppe: "kinder", IPs: []string{"192.168.1.21"}}, {ID: "tab", Name: "Tablet", Gruppe: "kinder", IPs: []string{"192.168.1.22"}}}
	e.Kinder.Zeiten = []einstellungen.Zeitkonto{
		{ID: "v", Name: "Video", Fuer: []string{"g:kinder"}, Kategorien: []string{"Streaming"}, An: true},
		{ID: "i", Name: "Internet", Fuer: []string{"g:kinder"}, Gemeinsam: true, An: true},
	}
	if err := e.Pruefe(); err != nil {
		t.Fatal(err)
	}
	z := regeln.Neu(e, listen.NeuerIndex(len(e.Listen)), nil)
	b, err := Oeffne(ordner, func() *regeln.Zustand { return z })
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func frage(ip, id, kat string, zeit time.Time) dnsdienst.Eintrag {
	return dnsdienst.Eintrag{Zeit: zeit, ID: id, IP: netip.MustParseAddr(ip), Domain: "x.example", Kategorie: kat, Weg: dnsdienst.WegSelbst}
}

func TestZaehlen(t *testing.T) {
	t.Parallel()
	o := t.TempDir()
	b := buch(t, o)
	j := time.Now()
	mittag := time.Date(j.Year(), j.Month(), j.Day(), 12, 0, 0, 0, time.Local)
	mia := func(kat string, min int) {
		b.Nimm(frage("192.168.1.21", "mia", kat, mittag.Add(time.Duration(min)*time.Minute)))
	}
	will := func(konto, schl string, soll int) {
		t.Helper()
		if n, _, _ := b.Stand(konto, schl, mittag); n != soll {
			t.Errorf("%s %s: %d statt %d", konto, schl, n, soll)
		}
	}
	mia("Streaming", 0)
	mia("Streaming", 0)
	will("v", "mia", 1)
	mia("Streaming", 10) // Lücke zählt mit
	will("v", "mia", 11)
	mia("Streaming", 21) // zu lange her
	will("v", "mia", 12)
	will("v", "tab", 0)

	// Hintergrundverkehr zählt beim ganzen Internet nicht.
	will("i", regeln.Alle, 0)
	for range abAnfragen - 1 {
		mia("", 60)
	}
	will("i", regeln.Alle, 0)
	mia("", 60)
	will("i", regeln.Alle, 1)
	for range abNutzung {
		b.Nimm(frage("192.168.1.22", "tab", "Spiele", mittag.Add(61*time.Minute)))
	}
	will("i", regeln.Alle, 2)

	x := frage("192.168.1.22", "tab", "Streaming", mittag)
	x.Weg = dnsdienst.WegBlockiert
	b.Nimm(x)
	will("v", "tab", 0)

	if err := b.Gib("v", "mia", 15, time.Time{}, mittag); err != nil {
		t.Fatal(err)
	}
	b = buch(t, o)
	if n, bon, _ := b.Stand("v", "mia", mittag); n != 12 || bon != 15 {
		t.Errorf("nach dem Neustart: %d %d", n, bon)
	}

	// Am nächsten Tag beginnt alles bei null, der Verlauf bleibt.
	morgen := mittag.AddDate(0, 0, 1)
	b.Nimm(frage("192.168.1.21", "mia", "Streaming", morgen))
	if n, bon, _ := b.Stand("v", "mia", morgen); n != 1 || bon != 0 {
		t.Errorf("am nächsten Tag: %d %d", n, bon)
	}
	if n, bon := b.Am("v", "mia", mittag); n != 12 || bon != 15 {
		t.Errorf("gestern: %d %d", n, bon)
	}
	if v := b.Verlauf("v", "mia", morgen); v[5] != 12 || v[6] != 1 {
		t.Errorf("%v", v)
	}
}

func TestMischen(t *testing.T) {
	t.Parallel()
	a, b := buch(t, t.TempDir()), buch(t, t.TempDir())
	j := time.Now()
	z := time.Date(j.Year(), j.Month(), j.Day(), 12, 0, 0, 0, time.Local)
	a.Nimm(frage("192.168.1.21", "mia", "Streaming", z))
	b.Nimm(frage("192.168.1.21", "mia", "Streaming", z))
	b.Nimm(frage("192.168.1.21", "mia", "Streaming", z.Add(30*time.Minute)))
	if err := b.Gib("v", "mia", 15, time.Time{}, z); err != nil {
		t.Fatal(err)
	}
	for range 2 { // Wiederholen ändert nichts
		roh, err := b.Teile()
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Mische(roh); err != nil {
			t.Fatal(err)
		}
	}
	if n, bon, _ := a.Stand("v", "mia", z); n != 2 || bon != 15 {
		t.Errorf("%d %d", n, bon)
	}
	if a.Mische([]byte(`{"tag":"x","konten":{"v|mia":{"minuten":"AA=="}}}`)) == nil {
		t.Error("falsche Länge angenommen")
	}
}
