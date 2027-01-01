package regeln

import (
	"net/netip"
	"testing"
	"time"
	_ "time/tzdata" // Windows hat keine Zeitzonen dabei

	"dnsblocker/internal/einstellungen"
)

type festeZeit struct {
	genutzt, bonus int
	offen          time.Time
}

func (f festeZeit) Stand(string, string, time.Time) (int, int, time.Time) {
	return f.genutzt, f.bonus, f.offen
}

func (f festeZeit) Am(string, string, time.Time) (int, int) { return 0, 0 }

// proTag kennt die Zahlen einzelner Tage.
type proTag map[string][2]int

func (p proTag) Stand(_, _ string, t time.Time) (int, int, time.Time) {
	x := p[t.Format(time.DateOnly)]
	return x[0], x[1], time.Time{}
}
func (p proTag) Am(_, _ string, t time.Time) (int, int) {
	x := p[t.Format(time.DateOnly)]
	return x[0], x[1]
}

// uhr liegt auf Mittwoch, dem 30.12.2026.
func TestKontingent(t *testing.T) {
	t.Parallel()
	for _, f := range []struct {
		name                      string
		tag, mitnehmen, gesamt    int
		zeitraum, seit            string
		zahlen                    proTag
		erlaubt, rest, gesamtRest int
		code                      string
	}{
		{"nichts angespart", 60, 0, 0, "", "", proTag{"2026-12-29": {10, 0}}, 60, 60, -1, ""},
		{"zwei Tage gespart", 60, 90, 0, "", "", proTag{"2026-12-28": {40, 0}, "2026-12-29": {30, 0}, "2026-12-30": {100, 0}}, 110, 10, -1, ""},
		{"Deckel beim Sparen", 60, 30, 0, "", "", proTag{}, 90, 90, -1, ""},
		{"erst seit gestern", 60, 600, 0, "", "2026-12-29", proTag{}, 120, 120, -1, ""},
		{"Geschenktes bleibt außen vor", 60, 600, 0, "", "", proTag{"2026-12-28": {60, 30}, "2026-12-29": {60, 0}}, 90, 90, -1, ""},
		{"Woche begrenzt", 60, 0, 100, "woche", "", proTag{"2026-12-27": {60, 0}, "2026-12-28": {50, 0}, "2026-12-29": {30, 0}, "2026-12-30": {5, 0}}, 20, 15, 15, ""},
		{"Woche leer", 60, 0, 100, "woche", "", proTag{"2026-12-28": {60, 0}, "2026-12-29": {40, 0}}, 0, 0, 0, CodeKontingent},
		{"Bonus trotz leerer Woche", 60, 0, 100, "woche", "", proTag{"2026-12-28": {60, 0}, "2026-12-29": {40, 0}, "2026-12-30": {0, 15}}, 15, 15, 0, ""},
		{"Monat ohne Tagesgrenze", -1, 0, 300, "monat", "", proTag{"2026-11-30": {500, 0}, "2026-12-01": {100, 0}, "2026-12-30": {20, 0}}, 200, 180, 180, ""},
		{"Tag begrenzt vor dem Monat", 30, 0, 300, "monat", "", proTag{"2026-12-30": {30, 0}}, 30, 0, 270, CodeZeit},
		{"gesperrter Tag bleibt zu", 0, 600, 0, "", "", proTag{}, 0, 0, -1, CodeZeit},
	} {
		k := konto("k", f.tag, "", "", nil, "g:kinder")
		k.Mitnehmen, k.Gesamt, k.Zeitraum, k.Seit = f.mitnehmen, f.gesamt, f.zeitraum, f.seit
		z := bau(t, func(e *einstellungen.Einstellungen) { e.Kinder.Zeiten = []einstellungen.Zeitkonto{k} })
		z.Zeiten = f.zahlen
		s, _ := z.Kontostand("k", "mia", uhr("12:00"))
		if s.Erlaubt != f.erlaubt || s.Rest != f.rest || s.GesamtRest != f.gesamtRest || s.Code != f.code {
			t.Errorf("%s: %+v", f.name, s)
		}
	}
}

func konto(id string, minuten int, von, bis string, kat []string, fuer ...string) einstellungen.Zeitkonto {
	k := einstellungen.Zeitkonto{ID: id, Name: id, Fuer: fuer, Kategorien: kat, Ausnahmen: []string{Lernen}, An: true}
	for i := range k.Tage {
		k.Tage[i] = einstellungen.Zeittag{Minuten: minuten, Von: von, Bis: bis}
	}
	return k
}

func TestZeitkonten(t *testing.T) {
	t.Parallel()
	const mia, laptop, gast = "192.168.10.21", "192.168.10.30", "192.168.20.5"
	video := []string{"Streaming"}
	for _, f := range []struct {
		name       string
		konten     []einstellungen.Zeitkonto
		regeln     []einstellungen.Regel
		zeit       festeZeit
		um         string
		ip, domain string
		code       string
	}{
		{"Zeit übrig", []einstellungen.Zeitkonto{konto("v", 60, "", "", video, "g:kinder")}, nil, festeZeit{genutzt: 59}, "12:00", mia, "video.example", ""},
		{"Zeit aufgebraucht", []einstellungen.Zeitkonto{konto("v", 60, "", "", video, "g:kinder")}, nil, festeZeit{genutzt: 60}, "12:00", mia, "video.example", CodeZeit},
		{"nur die Kategorie", []einstellungen.Zeitkonto{konto("v", 60, "", "", video, "g:kinder")}, nil, festeZeit{genutzt: 60}, "12:00", mia, "spiel.example", ""},
		{"nur die Gruppe", []einstellungen.Zeitkonto{konto("v", 60, "", "", video, "g:kinder")}, nil, festeZeit{genutzt: 60}, "12:00", laptop, "video.example", ""},
		{"Bonus", []einstellungen.Zeitkonto{konto("v", 60, "", "", video, "g:kinder")}, nil, festeZeit{genutzt: 60, bonus: 15}, "12:00", mia, "video.example", ""},
		{"Bonus hebt Grenze auf", []einstellungen.Zeitkonto{konto("v", 0, "", "", video, "g:kinder")}, nil, festeZeit{genutzt: 900, bonus: OhneGrenze}, "12:00", mia, "video.example", ""},
		{"heute gesperrt", []einstellungen.Zeitkonto{konto("v", 0, "", "", video, "g:kinder")}, nil, festeZeit{}, "12:00", mia, "video.example", CodeZeit},
		{"ohne Grenze", []einstellungen.Zeitkonto{konto("v", -1, "", "", video, "g:kinder")}, nil, festeZeit{genutzt: 900}, "12:00", mia, "video.example", ""},
		{"ganzes Internet", []einstellungen.Zeitkonto{konto("i", 60, "", "", nil, "g:kinder")}, nil, festeZeit{genutzt: 60}, "12:00", mia, "irgendwas.example", CodeZeit},
		{"Ausnahme Lernen", []einstellungen.Zeitkonto{konto("i", 60, "", "", nil, "g:kinder")}, nil, festeZeit{genutzt: 60}, "12:00", mia, "schule.example", ""},
		{"zu früh", []einstellungen.Zeitkonto{konto("i", -1, "14:00", "20:00", nil, "g:kinder")}, nil, festeZeit{}, "13:59", mia, "x.example", CodeUhrzeit},
		{"offen", []einstellungen.Zeitkonto{konto("i", -1, "14:00", "20:00", nil, "g:kinder")}, nil, festeZeit{}, "14:00", mia, "x.example", ""},
		{"zu spät", []einstellungen.Zeitkonto{konto("i", -1, "14:00", "20:00", nil, "g:kinder")}, nil, festeZeit{}, "20:00", mia, "x.example", CodeUhrzeit},
		{"Bonus nach Schluss", []einstellungen.Zeitkonto{konto("i", -1, "14:00", "20:00", nil, "g:kinder")}, nil, festeZeit{bonus: 30, offen: uhr("20:30")}, "20:10", mia, "x.example", ""},
		{"Gerät vor Gruppe", []einstellungen.Zeitkonto{konto("a", 0, "", "", nil, "g:kinder"), konto("b", -1, "", "", nil, "d:mia")}, nil, festeZeit{}, "12:00", mia, "x.example", ""},
		{"Internet und Kategorie zugleich", []einstellungen.Zeitkonto{konto("a", -1, "", "", nil, "d:mia"), konto("b", 0, "", "", video, "g:kinder")}, nil, festeZeit{}, "12:00", mia, "video.example", CodeZeit},
		{"erlaubte Domain geht vor", []einstellungen.Zeitkonto{konto("i", 0, "", "", nil, "g:kinder")}, []einstellungen.Regel{neueRegel("1", true, "", "x.example", "g:kinder")}, festeZeit{}, "12:00", mia, "x.example", ""},
		{"erlaubte Kategorie nicht", []einstellungen.Zeitkonto{konto("v", 0, "", "", video, "g:kinder")}, []einstellungen.Regel{neueRegel("1", true, "Streaming", "", "g:kinder")}, festeZeit{}, "12:00", mia, "video.example", CodeZeit},
		{"unbekanntes Gerät im Netz", []einstellungen.Zeitkonto{konto("i", 0, "", "", nil, "n:gaeste")}, nil, festeZeit{}, "12:00", gast, "x.example", CodeZeit},
	} {
		z := bau(t, func(e *einstellungen.Einstellungen) { e.Kinder.Zeiten, e.Regeln = f.konten, f.regeln })
		z.Zeiten = f.zeit
		d := z.Entscheide(z.Wer(netip.MustParseAddr(f.ip)), f.domain, uhr(f.um))
		if d.Code != f.code || d.Blockiert != (f.code != "") || d.Blockiert && d.Grund == "" {
			t.Errorf("%s: %+v statt %q", f.name, d, f.code)
		}
	}
}

// Zwei Fenster an einem Tag. Von und Bis nennen das laufende oder nächste.
func TestZeitfenster(t *testing.T) {
	t.Parallel()
	k := konto("i", -1, "15:00", "19:00", nil, "g:kinder")
	for i := range k.Tage {
		k.Tage[i].Weitere = []einstellungen.Fenster{{Von: "21:00"}, {Von: "07:00", Bis: "08:00"}}
	}
	z := bau(t, func(e *einstellungen.Einstellungen) { e.Kinder.Zeiten = []einstellungen.Zeitkonto{k} })
	for _, f := range []struct{ um, code, grund, von, bis string }{
		{"00:00", CodeUhrzeit, "Zeit: i, erst ab 07:00 Uhr", "07:00", "08:00"},
		{"06:59", CodeUhrzeit, "Zeit: i, erst ab 07:00 Uhr", "07:00", "08:00"},
		{"07:00", "", "", "07:00", "08:00"},
		{"07:59", "", "", "07:00", "08:00"},
		{"08:00", CodeUhrzeit, "Zeit: i, erst wieder ab 15:00 Uhr", "15:00", "19:00"},
		{"15:00", "", "", "15:00", "19:00"},
		{"19:00", CodeUhrzeit, "Zeit: i, erst wieder ab 21:00 Uhr", "21:00", ""},
		{"23:59", "", "", "21:00", ""},
	} {
		s, _ := z.Kontostand("i", "mia", uhr(f.um))
		if s.Code != f.code || s.Grund != f.grund || s.Von != f.von || s.Bis != f.bis || len(s.Fenster) != 3 || s.Fenster[0].Von != "07:00" {
			t.Errorf("%s: %+v", f.um, s)
		}
	}
	// Geschenkte Zeit öffnet auch zwischen zwei Fenstern.
	z.Zeiten = festeZeit{bonus: 30, offen: uhr("10:30")}
	for um, code := range map[string]string{"10:29": "", "10:30": CodeUhrzeit} {
		if s, _ := z.Kontostand("i", "mia", uhr(um)); s.Code != code {
			t.Errorf("Bonus um %s: %+v", um, s)
		}
	}
}

// Am 28.3.2027 fehlt die Stunde ab 2 Uhr, am 31.10.2027 gibt es sie zweimal.
// Es zählt immer, was auf der Uhr steht.
func TestZeitumstellung(t *testing.T) {
	t.Parallel()
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	k := konto("i", 60, "01:30", "02:30", nil, "g:kinder")
	k.Mitnehmen = 600
	for i := range k.Tage {
		k.Tage[i].Weitere = []einstellungen.Fenster{{Von: "03:15", Bis: "04:00"}}
	}
	r := neueRegel("1", false, "Spiele", "", "g:kinder")
	r.Von, r.Bis, r.Tage = "23:00", "03:30", []int{5} // Samstagnacht
	z := bau(t, func(e *einstellungen.Einstellungen) {
		e.Kinder.Zeiten, e.Regeln = []einstellungen.Zeitkonto{k}, []einstellungen.Regel{r}
	})
	for _, f := range []struct {
		utc         string
		offen, gilt bool
	}{
		{"2027-03-27 21:59", false, false}, // 22:59
		{"2027-03-27 22:00", false, true},  // 23:00
		{"2027-03-28 00:30", true, true},   // 1:30
		{"2027-03-28 00:59", true, true},   // 1:59, danach ist es 3 Uhr
		{"2027-03-28 01:00", false, true},  // 3:00
		{"2027-03-28 01:15", true, true},   // 3:15
		{"2027-03-28 01:30", true, false},  // 3:30
		{"2027-10-31 00:29", true, true},   // 2:29 Sommerzeit
		{"2027-10-31 00:30", false, true},  // 2:30 Sommerzeit
		{"2027-10-31 01:00", true, true},   // 2:00 Winterzeit
		{"2027-10-31 01:30", false, true},  // 2:30 Winterzeit
		{"2027-10-31 02:30", true, false},  // 3:30
	} {
		x, err := time.Parse("2006-01-02 15:04", f.utc)
		if err != nil {
			t.Fatal(err)
		}
		x = x.In(berlin)
		if s, _ := z.Kontostand("i", "mia", x); (s.Code == "") != f.offen {
			t.Errorf("Konto um %s: %+v", x, s)
		}
		if z.regeln[0].gilt(x) != f.gilt {
			t.Errorf("Regel um %s: %v", x, !f.gilt)
		}
	}
	// Vom 31. aus zurückgezählt trifft 2:30 Uhr am 28. die fehlende Stunde.
	// Trotzdem zählt jeder Tag genau einmal.
	tage := proTag{}
	for i := 1; i <= 30; i++ {
		tage[time.Date(2027, 3, i, 12, 0, 0, 0, berlin).Format(time.DateOnly)] = [2]int{i, 0}
	}
	z.Zeiten = tage
	m := &z.e.Kinder.Zeiten[0]
	m.Zeitraum, m.Gesamt, m.Mitnehmen = einstellungen.Monat, 1000, 0
	if s, _ := z.Kontostand("i", "mia", time.Date(2027, 3, 31, 2, 30, 0, 0, berlin)); s.GesamtRest != 1000-30*31/2 {
		t.Errorf("Monat: %+v", s)
	}
}

func TestLernenUndNurErlaubt(t *testing.T) {
	t.Parallel()
	mia := netip.MustParseAddr("192.168.10.21")
	z := bau(t, func(e *einstellungen.Einstellungen) {
		e.Kinder.Lernen = []einstellungen.Lernzeit{{Ziel: "g:kinder", Bis: uhr("15:00")}}
	})
	for _, f := range []struct{ um, domain, code string }{{"14:59", "video.example", CodeLernen}, {"14:59", "schule.example", ""}, {"15:00", "video.example", ""}} {
		if d := z.Entscheide(z.Wer(mia), f.domain, uhr(f.um)); d.Code != f.code {
			t.Errorf("%s %s: %+v", f.um, f.domain, d)
		}
	}
	z = bau(t, func(e *einstellungen.Einstellungen) {
		e.Kinder.NurErlaubt = []string{"d:mia"}
		e.Regeln = []einstellungen.Regel{neueRegel("1", true, "Spiele", "", "d:mia"), neueRegel("2", true, "", "gut.example", "d:mia")}
	})
	for domain, code := range map[string]string{"x.example": CodeNurErlaubt, "spiel.example": "", "a.gut.example": ""} {
		if d := z.Entscheide(z.Wer(mia), domain, uhr("12:00")); d.Code != code {
			t.Errorf("%s: %+v", domain, d)
		}
	}
	if d := z.Entscheide(z.Wer(netip.MustParseAddr("192.168.10.30")), "x.example", uhr("12:00")); d.Blockiert {
		t.Errorf("anderes Gerät: %+v", d)
	}
}

// In der Hausaufgabenzeit lässt sich wählen: nur Gewähltes sperren oder nur
// Gewähltes erlauben.
func TestLernWahl(t *testing.T) {
	t.Parallel()
	const mia, laptop = "192.168.10.21", "192.168.10.30"
	nur := func(kat ...string) einstellungen.Gewaehlt { return einstellungen.Gewaehlt{Kategorien: kat} }
	sperrt := einstellungen.Lernwahl{Ziel: "g:kinder", Sperren: true, Zu: nur("Streaming"), Offen: nur("Spiele")}
	for _, f := range []struct {
		name   string
		wahl   []einstellungen.Lernwahl
		regeln []einstellungen.Regel
		ip     string
		zu     []string
		offen  []string
	}{
		{"ohne Festlegung", nil, nil, mia, []string{"video.example", "spiel.example", "x.example"}, []string{"schule.example"}},
		{"Gewähltes sperren", []einstellungen.Lernwahl{sperrt}, nil, mia, []string{"video.example"}, []string{"spiel.example", "x.example", "schule.example"}},
		{"Gewähltes erlauben", []einstellungen.Lernwahl{{Ziel: "g:kinder", Zu: nur("Streaming"), Offen: nur("Spiele")}}, nil, mia, []string{"video.example", "x.example"}, []string{"spiel.example", "schule.example"}},
		{"Gerät vor Gruppe", []einstellungen.Lernwahl{sperrt, {Ziel: "d:mia", Sperren: true, Zu: nur("Spiele")}}, nil, mia, []string{"spiel.example"}, []string{"video.example"}},
		{"erlaubte Kategorie bleibt in der Zeit zu", []einstellungen.Lernwahl{sperrt}, []einstellungen.Regel{neueRegel("1", true, "Streaming", "", "g:kinder")}, mia, []string{"video.example"}, nil},
		{"erlaubte Domain bleibt offen", []einstellungen.Lernwahl{sperrt}, []einstellungen.Regel{neueRegel("1", true, "", "video.example", "g:kinder")}, mia, nil, []string{"video.example"}},
		{"nichts gewählt", []einstellungen.Lernwahl{{Ziel: "g:kinder", Sperren: true}}, nil, mia, nil, []string{"video.example", "x.example"}},
		{"andere Gruppe", []einstellungen.Lernwahl{sperrt}, nil, laptop, nil, []string{"video.example"}},
	} {
		z := bau(t, func(e *einstellungen.Einstellungen) {
			e.Kinder.Lernen = []einstellungen.Lernzeit{{Ziel: "g:kinder", Bis: uhr("15:00")}}
			e.Kinder.LernWahl, e.Regeln = f.wahl, f.regeln
		})
		w := z.Wer(netip.MustParseAddr(f.ip))
		for _, d := range f.zu {
			if x := z.Entscheide(w, d, uhr("14:00")); x.Code != CodeLernen || x.Grund == "" {
				t.Errorf("%s: %s ist offen: %+v", f.name, d, x)
			}
			if x := z.Entscheide(w, d, uhr("15:00")); x.Blockiert {
				t.Errorf("%s: %s bleibt danach zu: %+v", f.name, d, x)
			}
		}
		for _, d := range f.offen {
			if x := z.Entscheide(w, d, uhr("14:00")); x.Blockiert {
				t.Errorf("%s: %s ist zu: %+v", f.name, d, x)
			}
		}
	}
}

// Auch einzelne Dienste können beim ganzen Internet offen bleiben.
func TestAusnahmeDienst(t *testing.T) {
	t.Parallel()
	k := konto("i", 0, "", "", nil, "g:kinder")
	k.AusnahmeDienste = []string{"Chat"}
	z := bau(t, func(e *einstellungen.Einstellungen) { e.Kinder.Zeiten = []einstellungen.Zeitkonto{k} })
	w := z.Wer(netip.MustParseAddr("192.168.10.21"))
	if l := z.treffend(w, "Messenger", "Chat"); len(l) != 0 {
		t.Errorf("Ausnahme zählt mit: %v", l)
	}
	if l := z.treffend(w, "Messenger", "Anderer"); len(l) != 1 {
		t.Errorf("anderer Dienst zählt nicht: %v", l)
	}
}
