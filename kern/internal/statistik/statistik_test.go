package statistik

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"dnsblocker/internal/dnsdienst"
)

func TestTageUndNeustart(t *testing.T) {
	o := t.TempDir()
	jetzt := time.Date(2026, 12, 29, 23, 30, 0, 0, time.Local)
	uhr := func() time.Time { return jetzt }
	s, err := Oeffne(o, uhr)
	if err != nil {
		t.Fatal(err)
	}
	nimm := func(domain, weg, grund, kat string) {
		s.Nimm(dnsdienst.Eintrag{Zeit: jetzt, ID: "mia", Domain: domain, Typ: "A", Weg: weg, Grund: grund, Kategorie: kat, Dienst: "D", Dauer: 2 * time.Millisecond})
	}
	nimm("video.example", dnsdienst.WegSelbst, "", "Streaming")
	nimm("ads.example", dnsdienst.WegBlockiert, "Liste: Werbung, über die Weiterleitung zu x.example", "")
	jetzt = jetzt.Add(time.Hour) // nach Mitternacht
	nimm("video.example", dnsdienst.WegSpeicher, "", "Streaming")

	pruefe := func(s *Statistik) {
		t.Helper()
		h := s.Werte(1).Geraete["mia"]
		if h == nil || len(h.Abschnitte) != 24 || h.Abschnitte[0].W != [5]uint32{0, 1} || h.Domains["video.example"] != [2]uint32{1, 0} {
			t.Fatalf("heute: %+v", h)
		}
		for range 2 { // das zweite Mal aus dem Zwischenspeicher
			a := s.Werte(7)
			w := a.Geraete["mia"]
			if len(w.Abschnitte) != 7 || w.Abschnitte[5].W != [5]uint32{1, 0, 1} || w.Abschnitte[6].W != [5]uint32{0, 1} || w.Domains["video.example"] != [2]uint32{2, 0} || w.Domains["ads.example"] != [2]uint32{1, 1} {
				t.Fatalf("7 Tage: %+v", w)
			}
			if w.Gruende["Werbung"] != 1 || w.Typen["A"] != 3 || w.Abschnitte[5].Kat["Streaming"] != 1 || a.Domains["video.example"] != [2]string{"Streaming", "D"} {
				t.Fatalf("7 Tage: %+v", w)
			}
		}
	}
	pruefe(s)
	s.Sichere()
	if s, err = Oeffne(o, uhr); err != nil {
		t.Fatal(err)
	}
	pruefe(s)

	alt := filepath.Join(o, "2026-11-01.json")
	fremd := filepath.Join(o, "notiz.json")
	os.WriteFile(alt, []byte("{}"), 0o600)
	os.WriteFile(fremd, []byte("{}"), 0o600)
	jetzt = jetzt.AddDate(0, 0, 1)
	s.Werte(1)
	if _, err := os.Stat(alt); err == nil {
		t.Error("alter Tag wurde nicht gelöscht")
	}
	if _, err := os.Stat(fremd); err != nil {
		t.Error("fremde Datei gelöscht")
	}
}
