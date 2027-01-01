package regeln

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/listen"
)

func uhr(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", "2026-12-30 "+s, time.Local)
	if err != nil {
		panic(err)
	}
	return t
}

func bau(t *testing.T, aendern func(*einstellungen.Einstellungen)) *Zustand {
	t.Helper()
	e := einstellungen.Vorgabe()
	e.Netze = []einstellungen.Netz{{ID: "gross", Name: "Alles", Bereich: "192.168.0.0/16"}, {ID: "heim", Name: "Heimnetz", Bereich: "192.168.10.0/24"}, {ID: "gaeste", Name: "Gäste", Bereich: "192.168.20.0/24"}}
	e.Geraete = []einstellungen.Geraet{{ID: "mia", Name: "Handy Mia", Gruppe: "kinder", IPs: []string{"192.168.10.21", "fd00::21"}}, {ID: "laptop", Name: "Laptop", Gruppe: "arbeit", IPs: []string{"192.168.10.30"}}}
	e.Listen[2].An = true // Strenge Liste, nur Gruppe Arbeit
	if aendern != nil {
		aendern(e)
	}
	if err := e.Pruefe(); err != nil {
		t.Fatal(err)
	}
	x := listen.NeuerIndex(len(e.Listen))
	x.Lies(0, strings.NewReader("||werbung.example^\n||ads.video.example^\n"))
	x.Lies(2, strings.NewReader("||bilder.example^\n"))
	return Neu(e, x, listen.NeueKategorien(map[string]string{"video.example": "Streaming", "spiel.example": "Spiele", "schule.example": Lernen}))
}

func neueRegel(id string, erlauben bool, kat, domain string, fuer ...string) einstellungen.Regel {
	r := einstellungen.Regel{ID: id, Erlauben: erlauben, Domain: domain, Fuer: fuer, An: true}
	if kat != "" {
		r.Kategorien = []string{kat}
	}
	return r
}

func TestVorrang(t *testing.T) {
	const mia, laptop, gast = "192.168.10.21", "192.168.10.30", "192.168.20.5"
	b, e := false, true
	for _, f := range []struct {
		name   string
		regeln []einstellungen.Regel
		ip     string
		domain string
		block  bool
	}{
		{"Liste für alle", nil, gast, "x.werbung.example", true},
		{"Liste nur für Gruppe trifft", nil, laptop, "bilder.example", true},
		{"Liste nur für Gruppe trifft nicht", nil, mia, "bilder.example", false},
		{"Gerät vor Gruppe", []einstellungen.Regel{neueRegel("1", b, "Streaming", "", "g:kinder"), neueRegel("2", e, "Streaming", "", "d:mia")}, mia, "video.example", false},
		{"Gerät blockiert, Gruppe erlaubt", []einstellungen.Regel{neueRegel("1", e, "Streaming", "", "g:kinder"), neueRegel("2", b, "Streaming", "", "d:mia")}, mia, "video.example", true},
		{"Gruppe vor Netz", []einstellungen.Regel{neueRegel("1", b, "Streaming", "", "n:heim"), neueRegel("2", e, "Streaming", "", "g:kinder")}, mia, "video.example", false},
		{"Netz vor alle", []einstellungen.Regel{neueRegel("1", e, "Streaming", "", "alle"), neueRegel("2", b, "Streaming", "", "n:gaeste")}, gast, "video.example", true},
		{"kleinstes Netz zählt", []einstellungen.Regel{neueRegel("1", b, "Streaming", "", "n:gross")}, gast, "video.example", false},
		{"Gerät/Kategorie vor alle/Domain", []einstellungen.Regel{neueRegel("1", e, "", "video.example", "alle"), neueRegel("2", b, "Streaming", "", "d:mia")}, mia, "video.example", true},
		{"Domain vor Kategorie", []einstellungen.Regel{neueRegel("1", b, "Streaming", "", "alle"), neueRegel("2", e, "", "video.example", "alle")}, mia, "m.video.example", false},
		{"Erlauben bei Gleichstand", []einstellungen.Regel{neueRegel("1", b, "", "video.example", "alle"), neueRegel("2", e, "", "video.example", "alle")}, mia, "video.example", false},
		{"Domain erlaubt trotz Liste", []einstellungen.Regel{neueRegel("1", e, "", "werbung.example", "d:mia")}, mia, "werbung.example", false},
		{"nur für dieses Gerät", []einstellungen.Regel{neueRegel("1", e, "", "werbung.example", "d:mia")}, laptop, "werbung.example", true},
		{"Kategorie erlaubt hebt Liste nicht auf", []einstellungen.Regel{neueRegel("1", e, "Streaming", "", "alle")}, mia, "ads.video.example", true},
		{"kein halber Name", []einstellungen.Regel{neueRegel("1", b, "", "video.example", "alle")}, mia, "notvideo.example", false},
		{"IPv6 desselben Geräts", []einstellungen.Regel{neueRegel("1", b, "Spiele", "", "d:mia")}, "fd00::21", "spiel.example", true},
		{"IPv4 in IPv6 verpackt", []einstellungen.Regel{neueRegel("1", b, "Spiele", "", "d:mia")}, "::ffff:192.168.10.21", "spiel.example", true},
	} {
		t.Run(f.name, func(t *testing.T) {
			z := bau(t, func(e *einstellungen.Einstellungen) { e.Regeln = append(e.Regeln, f.regeln...) })
			d := z.Entscheide(z.Wer(netip.MustParseAddr(f.ip)), f.domain, uhr("12:00"))
			if d.Blockiert != f.block {
				t.Errorf("blockiert=%v, Grund %q", d.Blockiert, d.Grund)
			}
		})
	}
}

func TestZeiten(t *testing.T) {
	r := neueRegel("1", false, "Streaming", "", "g:kinder")
	for _, f := range []struct {
		von, bis, uhr string
		block         bool
	}{
		{"21:00", "06:00", "20:59", false}, {"21:00", "06:00", "21:00", true}, {"21:00", "06:00", "00:00", true}, {"21:00", "06:00", "05:59", true}, {"21:00", "06:00", "06:00", false},
		{"08:00", "13:00", "07:59", false}, {"08:00", "13:00", "08:00", true}, {"08:00", "13:00", "13:00", false},
	} {
		r.Von, r.Bis = f.von, f.bis
		z := bau(t, func(e *einstellungen.Einstellungen) { e.Regeln = []einstellungen.Regel{r} })
		if d := z.Entscheide(z.Wer(netip.MustParseAddr("192.168.10.21")), "video.example", uhr(f.uhr)); d.Blockiert != f.block {
			t.Errorf("%s bis %s um %s: %v", f.von, f.bis, f.uhr, d.Blockiert)
		}
	}
}

// Der 30.12.2026 ist ein Mittwoch.
func TestWochentage(t *testing.T) {
	r := neueRegel("1", false, "Streaming", "", "g:kinder")
	for _, f := range []struct {
		von, bis string
		tage     []int
		tag, uhr string
		gilt     bool
	}{
		{"", "", nil, "2026-12-30", "12:00", true},
		{"", "", []int{2}, "2026-12-30", "00:00", true},
		{"", "", []int{2}, "2026-12-30", "23:59", true},
		{"", "", []int{0, 1, 3, 4, 5, 6}, "2026-12-30", "12:00", false},
		{"", "", []int{0}, "2026-12-28", "12:00", true}, // Montag
		{"", "", []int{6}, "2027-01-03", "12:00", true}, // Sonntag
		{"07:00", "08:00", []int{2}, "2026-12-30", "07:00", true},
		{"07:00", "08:00", []int{2}, "2026-12-30", "08:00", false},
		{"07:00", "08:00", []int{2}, "2026-12-31", "07:30", false},
		{"21:00", "06:00", []int{2}, "2026-12-30", "05:59", false}, // gehört zum Dienstag
		{"21:00", "06:00", []int{2}, "2026-12-30", "12:00", false},
		{"21:00", "06:00", []int{2}, "2026-12-30", "21:00", true},
		{"21:00", "06:00", []int{2}, "2026-12-31", "00:00", true},
		{"21:00", "06:00", []int{2}, "2026-12-31", "05:59", true},
		{"21:00", "06:00", []int{2}, "2026-12-31", "06:00", false},
		{"21:00", "06:00", []int{2}, "2026-12-31", "21:00", false},
		{"21:00", "06:00", []int{6}, "2026-12-28", "01:00", true}, // Sonntag in den Montag
		{"21:00", "06:00", []int{0}, "2026-12-28", "01:00", false},
	} {
		r.Von, r.Bis, r.Tage = f.von, f.bis, f.tage
		z := bau(t, func(e *einstellungen.Einstellungen) { e.Regeln = []einstellungen.Regel{r} })
		um, err := time.ParseInLocation("2006-01-02 15:04", f.tag+" "+f.uhr, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		if d := z.Entscheide(z.Wer(netip.MustParseAddr("192.168.10.21")), "video.example", um); d.Blockiert != f.gilt {
			t.Errorf("%s bis %s an %v, %s: %v", f.von, f.bis, f.tage, um.Format("Mon 15:04"), d.Blockiert)
		}
	}
}

func TestPauseSperreFrei(t *testing.T) {
	z := bau(t, func(e *einstellungen.Einstellungen) {
		e.Geraete[0].PauseBis = uhr("12:00")
		e.Geraete[1].Gesperrt = true
		e.PauseBis = uhr("09:00")
		e.Frei = []einstellungen.Frei{{Domain: "bilder.example"}, {Domain: "werbung.example", Bis: uhr("10:00")}}
	})
	ist := func(ip, name, um string) bool {
		return z.Entscheide(z.Wer(netip.MustParseAddr(ip)), name, uhr(um)).Blockiert
	}
	for i, f := range []struct{ ist, soll bool }{
		{ist("192.168.10.21", "werbung.example", "11:59"), false}, {ist("192.168.10.21", "werbung.example", "12:00"), true},
		{ist("192.168.10.30", "harmlos.example", "11:00"), true}, {ist("192.168.10.30", "harmlos.example", "08:00"), true}, // Sperre schlägt Pause
		{ist("192.168.20.5", "werbung.example", "08:00"), false}, {ist("192.168.20.5", "werbung.example", "09:59"), false}, {ist("192.168.20.5", "werbung.example", "10:00"), true},
		{ist("192.168.10.21", "x.bilder.example", "13:00"), false},
	} {
		if f.ist != f.soll {
			t.Errorf("Fall %d: %v", i, f.ist)
		}
	}
}
