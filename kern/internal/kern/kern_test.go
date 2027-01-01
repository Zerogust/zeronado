package kern

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"dnsblocker/internal/einstellungen"
)

func warte(t *testing.T, was string, f func() bool) {
	t.Helper()
	for ende := time.Now().Add(8 * time.Second); time.Now().Before(ende); time.Sleep(20 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatalf("%s: nicht eingetreten", was)
}

func TestListenLadenAendernUndVonHand(t *testing.T) {
	var kaputt atomic.Bool
	h := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if kaputt.Load() || r.URL.Path == "/fehlt" {
			http.Error(w, "weg", 500)
			return
		}
		w.Write([]byte("ads.example\ntracker.example\n"))
	}))
	defer h.Close()

	o := t.TempDir()
	datei := filepath.Join(o, "einstellungen.json")
	e := einstellungen.Vorgabe()
	e.Kategorien = ""
	e.Listen = []einstellungen.Liste{
		{ID: "gut", Name: "Gut", Adressen: []string{h.URL + "/gut"}, Fuer: []string{"alle"}, An: true},
		{ID: "fehlt", Name: "Fehlt", Adressen: []string{h.URL + "/fehlt"}, Fuer: []string{"alle"}, An: true},
	}
	if err := einstellungen.Sichere(datei, e); err != nil {
		t.Fatal(err)
	}
	k, err := Oeffne(o)
	if err != nil {
		t.Fatal(err)
	}
	ctx, ende := context.WithCancel(context.Background())
	fertig := make(chan struct{})
	go func() { k.Pflege(ctx, h.Client()); close(fertig) }()
	defer func() { ende(); <-fertig }()

	warte(t, "Liste geladen", func() bool { return k.Listen()[0].Domains == 2 })
	warte(t, "Fehler gemeldet", func() bool { return k.Listen()[1].Fehler != "" })
	if s := k.Listen(); s[0].Fehler != "" || s[0].Geladen.IsZero() || !s[1].Geladen.IsZero() {
		t.Errorf("%+v", s)
	}

	// Eine ungültige Änderung hinterlässt weder im Speicher noch in der Datei Spuren.
	vorher, _ := os.ReadFile(datei)
	err = k.Aendere(func(e *einstellungen.Einstellungen) error {
		e.Aufloesung.Modus = "quatsch"
		e.Listen[0].An = false
		return nil
	})
	var falsch Eingabefehler
	nachher, _ := os.ReadFile(datei)
	if !errors.As(err, &falsch) || string(vorher) != string(nachher) || !k.Einstellungen().Listen[0].An {
		t.Errorf("%v", err)
	}

	// Ausschalten wirkt sofort, Einschalten nutzt die gespeicherte Fassung.
	kaputt.Store(true)
	for _, an := range []bool{false, true} {
		if err := k.Aendere(func(e *einstellungen.Einstellungen) error { e.Listen[0].An = an; return nil }); err != nil {
			t.Fatal(err)
		}
		if n := k.Listen()[0].Domains; (n == 2) != an {
			t.Errorf("an=%v: %d Domains", an, n)
		}
	}

	// Änderungen von Hand gelten ohne Neustart, kaputte Dateien werden übergangen.
	hand := k.Einstellungen().Kopie()
	hand.Listen[0].Name = "Von Hand"
	if err := einstellungen.Sichere(datei, hand); err != nil {
		t.Fatal(err)
	}
	warte(t, "Datei übernommen", func() bool { return k.Einstellungen().Listen[0].Name == "Von Hand" })
	if err := os.WriteFile(datei, []byte("{kaputt"), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2500 * time.Millisecond)
	if k.Einstellungen().Listen[0].Name != "Von Hand" || k.Listen()[0].Domains != 2 {
		t.Error("kaputte Datei hat die Einstellungen verändert")
	}
}

// Zwei Änderungen mit derselben Uhrzeit: Die zweite darf nicht untergehen.
func TestGleicheUhrzeit(t *testing.T) {
	t.Parallel()
	o := t.TempDir()
	k, err := Oeffne(o)
	if err != nil {
		t.Fatal(err)
	}
	hand := k.Einstellungen().Kopie()
	hand.Listen[0].Name = "Von Hand geändert"
	if err := einstellungen.Sichere(k.datei, hand); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(k.datei, k.stempel.ModTime(), k.stempel.ModTime()); err != nil {
		t.Fatal(err)
	}
	k.pruefeDatei()
	if n := k.Einstellungen().Listen[0].Name; n != "Von Hand geändert" {
		t.Errorf("Änderung übersehen: %q", n)
	}
}
