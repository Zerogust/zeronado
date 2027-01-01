package web

import (
	"slices"
	"testing"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
)

func TestApps(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	n := time.Now()
	mittag := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.Local)
	schreibe := func(id string, minute int, domain, kat, dienst, weg string) {
		p.s.Protokoll.Schreibe(dnsdienst.Eintrag{Zeit: mittag.Add(time.Duration(minute) * time.Minute), ID: id, Domain: domain, Typ: "A", Weg: weg, Kategorie: kat, Dienst: dienst})
	}
	for i := range 5 {
		schreibe("mia", i, "rr1.googlevideo.com", "Streaming", "YouTube", dnsdienst.WegSelbst)
		schreibe("lap", i, "www.youtube.com", "Streaming", "YouTube", dnsdienst.WegSelbst)
	}
	schreibe("mia", 0, "netflix.com", "Streaming", "Netflix", dnsdienst.WegSelbst)
	schreibe("mia", 0, "www.film.example.de", "Streaming", "", dnsdienst.WegBlockiert)
	schreibe("mia", 1, "img.film.example.de", "Streaming", "", dnsdienst.WegSelbst)
	schreibe("tab", 0, "d1.cloudfront.net", "", "", dnsdienst.WegSelbst)
	schreibe("tab", 0, "www.xn--mller-kva.de", "", "", dnsdienst.WegSelbst)
	schreibe("tab", 0, "drucker.fritz.box", "", "", dnsdienst.WegSelbst)

	type antwort struct {
		Apps      []appAus
		Seit      time.Time
		Zeit      bool
		MitGeraet bool `json:"mit_geraet"`
	}
	hole := func(wer, weg string) (a antwort) {
		t.Helper()
		p.will(wer, "GET", "apps?"+weg, nil, 200, &a)
		return a
	}
	namen := func(a antwort) (l []string) {
		for _, x := range a.Apps {
			l = append(l, x.Name)
		}
		return l
	}

	a := hole("admin", "kategorie=Streaming")
	if !slices.Equal(namen(a), []string{"YouTube", "example.de", "Netflix"}) || !a.Zeit || a.Seit.IsZero() {
		t.Fatalf("%+v", a)
	}
	if y := a.Apps[0]; y.Minuten != 10 || y.Anfragen != 10 || len(y.Geraete) != 2 || y.Zahl != 2 || y.Art != "app" {
		t.Errorf("YouTube: %+v", y)
	}
	if y := a.Apps[1]; y.Art != "website" || y.Domain != "example.de" || y.Anfragen != 2 || y.Blockiert != 1 || y.Minuten != 0 {
		t.Errorf("Website: %+v", y)
	}
	if l := namen(hole("admin", "kategorie=")); !slices.Equal(l, []string{"Verteilnetze und Technik", "müller.de"}) {
		t.Errorf("ohne Kategorie: %v", l)
	}
	// Jede Rolle sieht nur ihre Geräte.
	for wer, soll := range map[string]string{"eltern": "mia", "mitglied": "mia"} {
		y := hole(wer, "kategorie=Streaming").Apps[0]
		if len(y.Geraete) != 1 || y.Geraete[0].ID != soll || y.Minuten != 5 || y.Anfragen != 5 {
			t.Errorf("%s: %+v", wer, y)
		}
	}
	if l := hole("admin", "kategorie=Streaming&gruppe=arbeit").Apps; len(l) != 1 || l[0].Geraete[0].ID != "lap" {
		t.Errorf("Gruppe: %+v", l)
	}

	setze := func(f func(*einstellungen.Log)) {
		t.Helper()
		if err := p.s.Kern.Aendere(func(e *einstellungen.Einstellungen) error { f(&e.Log); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	setze(func(l *einstellungen.Log) { l.Ohne = []string{"mia"} })
	if y := hole("admin", "kategorie=Streaming").Apps; len(y) != 1 || len(y[0].Geraete) != 1 || y[0].Geraete[0].ID != "lap" {
		t.Errorf("ausgenommenes Gerät sichtbar: %+v", y)
	}
	for _, u := range []string{einstellungen.LogOhneGeraet, einstellungen.LogAus} {
		setze(func(l *einstellungen.Log) { l.Ohne, l.Umfang = nil, u })
		a := hole("admin", "kategorie=Streaming")
		if y := a.Apps[0]; a.MitGeraet || a.Zeit || len(y.Geraete) != 0 || y.Minuten != 0 || y.Anfragen != 10 {
			t.Errorf("%s: %+v", u, a)
		}
	}

	setze(func(l *einstellungen.Log) { l.Umfang = einstellungen.LogVoll })
	p.will("admin", "DELETE", "protokoll", nil, 200, nil)
	if a := hole("admin", "kategorie=Streaming"); a.Apps[0].Minuten != 0 {
		t.Error("die Nutzung übersteht das Löschen des Protokolls")
	}
}
