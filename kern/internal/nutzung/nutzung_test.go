package nutzung

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
)

func buch(t testing.TB) (*Buch, *einstellungen.Einstellungen) {
	t.Helper()
	e := einstellungen.Vorgabe()
	b, err := Oeffne(t.TempDir(), func() *einstellungen.Einstellungen { return e })
	if err != nil {
		t.Fatal(err)
	}
	return b, e
}

func heute(stunde, minute int) time.Time {
	n := time.Now()
	return time.Date(n.Year(), n.Month(), n.Day(), stunde, minute, 0, 0, time.Local)
}

func frage(z time.Time, id, domain, kat, dienst string) dnsdienst.Eintrag {
	return dnsdienst.Eintrag{Zeit: z, ID: id, Domain: domain, Kategorie: kat, Dienst: dienst, Weg: dnsdienst.WegSelbst}
}

func TestSchaetzung(t *testing.T) {
	for _, f := range []struct {
		name  string
		m     []int
		dicht []int
		soll  int
	}{
		{"nichts", nil, nil, 0},
		{"zwei Kontakte", []int{10, 12}, nil, 0},
		{"alle fünf Minuten", []int{0, 5, 10, 15, 20}, nil, 0},
		{"drei in zehn Minuten", []int{0, 4, 9}, nil, 10},
		{"drei in elf Minuten", []int{0, 4, 10}, nil, 0},
		{"zwei Blöcke", []int{0, 1, 2, 100, 104, 108}, nil, 12},
		{"viele Namen auf einmal", []int{700}, []int{700}, 1},
		{"Ende des Tages", []int{1437, 1438, 1439}, nil, 3},
	} {
		var p posten
		for _, i := range f.m {
			p.Kontakt.setze(i)
		}
		for _, i := range f.dicht {
			p.Dicht.setze(i)
		}
		if n := p.benutzt(); n != f.soll {
			t.Errorf("%s: %d statt %d", f.name, n, f.soll)
		}
	}
}

func TestDreiHostnamen(t *testing.T) {
	var p posten
	for _, d := range []string{"a", "b", "a", "b"} {
		p.nimm(0, d)
	}
	if p.benutzt() != 0 {
		t.Error("zwei Namen genügen schon")
	}
	p.nimm(1, "c") // andere Minute
	if p.benutzt() != 0 {
		t.Error("Namen aus zwei Minuten zusammengezählt")
	}
	p.nimm(1, "d")
	p.nimm(1, "e")
	if n := p.benutzt(); n != 1 {
		t.Errorf("%d Minuten", n)
	}
}

func TestZuordnung(t *testing.T) {
	for _, f := range [][4]string{
		{"rr1.googlevideo.com", "Streaming", "YouTube", "a:YouTube"},
		{"www.beispiel.co.uk", "Nachrichten", "", "w:Nachrichten:beispiel.co.uk"},
		{"img.beispiel.de", "", "", "w::beispiel.de"},
		{"d1.cloudfront.net", "", "", Technik},
		{"x.s3.amazonaws.com", "", "", Technik},
		{"de.pool.ntp.org", "", "", Technik},
		{"drucker.fritz.box", "", "", ""},
		{"nas.lan", "", "", ""},
	} {
		if s := Schluessel(f[0], f[1], f[2]); s != f[3] {
			t.Errorf("%s: %q statt %q", f[0], s, f[3])
		}
	}
}

func TestWasNichtZaehlt(t *testing.T) {
	b, e := buch(t)
	e.Log.Ohne = []string{"privat"}
	for i := range 5 {
		z := heute(0, i)
		b.Nimm(frage(z, "privat", "youtube.com", "Streaming", "YouTube"))
		b.Nimm(frage(z, "mia", "tado.com", "Smart Home", "tado"))
		b.Nimm(frage(z, "mia", "x.cloudfront.net", "", ""))
		x := frage(z, "mia", "tiktok.com", "Social Media", "TikTok")
		x.Weg = dnsdienst.WegBlockiert
		b.Nimm(x)
		b.Nimm(frage(z, "mia", "youtube.com", "Streaming", "YouTube"))
	}
	m, seit := b.Minuten(1, time.Now())
	if len(m) != 1 || len(m["mia"]) != 1 || m["mia"]["a:YouTube"] != 5 || !seit.Equal(heute(0, 0)) {
		t.Errorf("%v seit %v", m, seit)
	}
	for _, u := range []string{einstellungen.LogAus, einstellungen.LogOhneGeraet} {
		b, e := buch(t)
		e.Log.Umfang = u
		for i := range 5 {
			b.Nimm(frage(heute(0, i), "mia", "youtube.com", "Streaming", "YouTube"))
		}
		if m, _ := b.Minuten(1, time.Now()); len(m) != 0 || b.zahl != 0 {
			t.Errorf("Umfang %s: %v", u, m)
		}
	}
}

func TestSpaeterAusgenommen(t *testing.T) {
	b, e := buch(t)
	gestern := time.Now().AddDate(0, 0, -1)
	b.d.Tag = gestern.Format(tagForm)
	for i := range 3 {
		z := time.Date(gestern.Year(), gestern.Month(), gestern.Day(), 8, i, 0, 0, time.Local)
		for _, g := range []string{"mia", "tab"} {
			b.verbuche(kontakt{z, g, "youtube.com", "Streaming", "YouTube"})
		}
	}
	if m, _ := b.Minuten(7, time.Now()); m["mia"]["a:YouTube"] != 3 || m["tab"]["a:YouTube"] != 3 {
		t.Fatalf("gestern fehlt: %v", m)
	}
	e.Log.Ohne = []string{"mia"}
	b.pflege()
	if m, _ := b.Minuten(7, time.Now()); m["mia"] != nil || m["tab"] == nil {
		t.Errorf("%v", m)
	}
}

func TestTageUndNeustart(t *testing.T) {
	b, _ := buch(t)
	jetzt := heute(12, 0)
	b.d.Tag = jetzt.AddDate(0, 0, -40).Format(tagForm)
	for _, vor := range []int{40, 29, 6, 1, 0} {
		for i := range 4 {
			b.verbuche(kontakt{jetzt.AddDate(0, 0, -vor).Add(time.Duration(i) * time.Minute), "mia", "youtube.com", "Streaming", "YouTube"})
		}
	}
	pruefe := func(b *Buch) {
		t.Helper()
		for tage, soll := range map[int]int{1: 4, 7: 12, 30: 16} {
			if m, _ := b.Minuten(tage, jetzt); m["mia"]["a:YouTube"] != soll {
				t.Errorf("%d Tage: %d statt %d", tage, m["mia"]["a:YouTube"], soll)
			}
		}
	}
	pruefe(b)
	b.verbuche(kontakt{jetzt.AddDate(0, 0, -1), "mia", "x.de", "", ""}) // Nachzügler
	b.pflege()
	neu, err := Oeffne(filepath.Dir(b.pfad), b.Einstellungen)
	if err != nil {
		t.Fatal(err)
	}
	pruefe(neu)
	if neu.zahl != 1 || len(neu.d.Verlauf) != 3 {
		t.Errorf("%d Posten, %d Tage", neu.zahl, len(neu.d.Verlauf))
	}
	if err := neu.Leere(); err != nil {
		t.Fatal(err)
	}
	if m, seit := neu.Minuten(30, jetzt); len(m) != 0 || !seit.IsZero() {
		t.Errorf("nach dem Leeren: %v", m)
	}
	if err := os.WriteFile(b.pfad, []byte("{kaputt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Oeffne(filepath.Dir(b.pfad), b.Einstellungen); err != nil {
		t.Errorf("beschädigte Datei hält den Start auf: %v", err)
	}
}

func TestObergrenzen(t *testing.T) {
	b, _ := buch(t)
	name := func(i int) string { return string([]byte{'a' + byte(i/26%26), 'a' + byte(i%26), 'q'}) + ".de" }
	for i := range 3 {
		b.verbuche(kontakt{heute(1, i), "mia", "bleibt.de", "", ""})
	}
	for i := range 300 {
		b.verbuche(kontakt{heute(2+i/60, i%60), "mia", name(i), "", ""})
	}
	if n := len(b.d.Heute["mia"]); n != maxSeiten || b.zahl != n {
		t.Errorf("%d Websites, gezählt %d", n, b.zahl)
	}
	if l := b.d.Heute["mia"]; l["w::bleibt.de"] == nil || l["w::"+name(299)] == nil {
		t.Error("die falschen Websites sind gewichen")
	}
}

// Was der DNS-Weg je Anfrage zahlt.
func BenchmarkNimm(b *testing.B) {
	x, _ := buch(b)
	e := frage(time.Now(), "mia", "rr1.googlevideo.com", "Streaming", "YouTube")
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		x.Nimm(e)
		if i%4096 == 4095 {
			b.StopTimer()
			x.arbeite()
			b.StartTimer()
		}
	}
}

func BenchmarkVerbuche(b *testing.B) {
	x, _ := buch(b)
	k := kontakt{time.Now(), "mia", "www.beispiel.co.uk", "", ""}
	b.ReportAllocs()
	for b.Loop() {
		x.verbuche(k)
	}
}
