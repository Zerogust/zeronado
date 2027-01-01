package meldungen

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/listen"
	"dnsblocker/internal/meldungen/vorgaben"
	"dnsblocker/internal/regeln"
	"dnsblocker/internal/zeiten"
)

// konto gilt für die Gruppe Kinder an allen Tagen gleich.
func konto(id string, min int, von, bis, kat string) einstellungen.Zeitkonto {
	k := einstellungen.Zeitkonto{ID: id, Name: "Konto " + id, Fuer: []string{"g:kinder"}, An: true}
	if kat != "" {
		k.Kategorien = []string{kat}
	}
	for i := range k.Tage {
		k.Tage[i] = einstellungen.Zeittag{Minuten: min, Von: von, Bis: bis}
	}
	return k
}

var ips = map[string]string{"mia": "192.168.1.21", "tab": "192.168.1.22"}

func (p *pruefling) konten(l ...einstellungen.Zeitkonto) *einstellungen.Einstellungen {
	p.t.Helper()
	e := einstellungen.Vorgabe()
	e.Geraete = []einstellungen.Geraet{{ID: "mia", Name: "Mias Handy", Gruppe: "kinder", IPs: []string{ips["mia"]}}, {ID: "tab", Name: "Tablet", Gruppe: "kinder", IPs: []string{ips["tab"]}}}
	e.Kinder.Zeiten = l
	if err := e.Pruefe(); err != nil {
		p.t.Fatal(err)
	}
	p.regeln = regeln.Neu(e, listen.NeuerIndex(len(e.Listen)), nil)
	b, err := zeiten.Oeffne(p.t.TempDir(), func() *regeln.Zustand { return p.regeln })
	if err != nil {
		p.t.Fatal(err)
	}
	p.regeln.Zeiten, p.buch = b, b
	p.Regeln = func() *regeln.Zustand { return p.regeln }
	return e
}

// nutze lässt Geräte so viele Minuten lang fragen, ohne auf Sperren zu achten.
func (p *pruefling) nutze(minuten int, kat string, geraete ...string) {
	for range minuten {
		p.uhr = p.uhr.Add(time.Minute)
		for _, g := range geraete {
			for range 12 {
				e := dnsdienst.Eintrag{Zeit: p.uhr, IP: netip.MustParseAddr(ips[g]), ID: g, Wer: g, Domain: "video.example", Kategorie: kat, Weg: dnsdienst.WegSelbst}
				p.buch.Nimm(e)
				p.Nimm(e)
			}
		}
		p.schritt(0)
	}
}

func (p *pruefling) kind(s *post, id string, fuer ...string) {
	p.e.Vorwarnung.An = true
	p.e.Vorwarnung.Empfaenger = append(p.e.Vorwarnung.Empfaenger, vorgaben.Empfaenger{ID: id, An: true, Fuer: fuer, Weg: vorgaben.Webhook, Adresse: s.URL})
}

func (s *post) titel() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := []string{}
	for _, x := range s.inhalt {
		l = append(l, x["titel"].(string))
	}
	return strings.Join(l, ", ")
}

func TestVorwarnung(t *testing.T) {
	t.Parallel()
	eltern, kind, p := neuePost(t), neuePost(t), neu(t)
	p.hook(eltern)
	p.kind(kind, "k1", "d:mia")
	p.e.Vorwarnung.Schwellen = []int{5, 10}
	p.e.Ruhe = vorgaben.Ruhe{An: true, Von: "00:00", Bis: "23:59"} // gilt nur für die Eltern
	p.konten(konto("v", 30, "", "", "Streaming"))
	will := func(soll string) {
		t.Helper()
		if kind.titel() != soll {
			t.Fatalf("%q statt %q", kind.titel(), soll)
		}
	}
	p.nutze(19, "Streaming", "mia")
	will("")
	p.nutze(1, "Streaming", "mia")
	will("Noch 10 Minuten")
	if x := kind.inhalt[0]; x["art"] != "vorwarnung" || x["geraet"] != "mia" || x["name"] != "Mias Handy" || x["konto"] != "Konto v" || x["minuten"] != 10.0 || x["grund"] != "zeit" {
		t.Errorf("%v", x)
	}
	p.starte() // ein Neustart wiederholt nichts
	p.nutze(4, "Streaming", "mia")
	will("Noch 10 Minuten")
	p.nutze(6, "Streaming", "mia")
	will("Noch 10 Minuten, Noch 5 Minuten")

	// Mehr Zeit setzt die Schwellen zurück.
	if err := p.buch.Gib("v", "mia", 15, time.Time{}, p.uhr); err != nil {
		t.Fatal(err)
	}
	p.nutze(15, "Streaming", "mia")
	will("Noch 10 Minuten, Noch 5 Minuten, Noch 10 Minuten, Noch 5 Minuten")
	// Wenig Bonus: gleich noch einmal Bescheid sagen, mit der echten Zahl.
	if err := p.buch.Gib("v", "mia", 4, time.Time{}, p.uhr); err != nil {
		t.Fatal(err)
	}
	p.nutze(4, "Streaming", "mia")
	if !strings.HasSuffix(kind.titel(), "Noch 3 Minuten") || kind.zahl() != 5 {
		t.Error(kind.titel())
	}

	// Am nächsten Tag geht es von vorn los.
	p.uhr = p.uhr.Add(24 * time.Hour)
	p.nutze(20, "Streaming", "mia")
	if !strings.HasSuffix(kind.titel(), "Noch 10 Minuten") || kind.zahl() != 6 {
		t.Error(kind.titel())
	}
	p.will(eltern, 0)
}

func TestVorwarnungZeitfenster(t *testing.T) {
	t.Parallel()
	kind, p := neuePost(t), neu(t) // 12:00
	p.kind(kind, "k1", "g:kinder")
	p.konten(konto("i", -1, "", "13:00", ""), konto("v", -1, "", "13:30", "Streaming"))
	p.nutze(20, "Software", "mia")
	for range 35 {
		p.schritt(time.Minute) // liegt nur herum
	}
	p.will(kind, 0)
	p.nutze(2, "Software", "mia") // 12:57
	p.will(kind, 1)
	if x := kind.inhalt[0]; x["titel"] != "Noch 4 Minuten" || x["grund"] != "uhrzeit" || x["text"] != "„Konto i“ geht nur bis 13:00 Uhr." {
		t.Errorf("%v", x)
	}
	// Eine Pause des Schutzes hebt auch die Zeitkonten auf.
	e := p.konten(konto("v", -1, "", "13:30", "Streaming"))
	e.PauseBis = p.uhr.Add(time.Hour)
	p.nutze(30, "Streaming", "mia")
	p.will(kind, 1)
	e.PauseBis = time.Time{}
	p.nutze(1, "Streaming", "mia")
	p.will(kind, 2)
}

func TestVorwarnungMehrereFenster(t *testing.T) {
	t.Parallel()
	kind, p := neuePost(t), neu(t) // 12:00
	p.kind(kind, "k1", "d:mia")
	k := konto("v", -1, "", "12:15", "Streaming")
	for i := range k.Tage {
		// Das zweite Fenster ist kürzer als die Schwelle.
		k.Tage[i].Weitere = []einstellungen.Fenster{{Von: "12:20", Bis: "12:26"}, {Von: "13:00", Bis: "13:20"}}
	}
	p.konten(k)
	p.nutze(14, "Streaming", "mia")
	p.will(kind, 1)
	p.nutze(5, "Streaming", "mia") // zu
	p.will(kind, 1)
	p.nutze(6, "Streaming", "mia")
	p.will(kind, 2)
	p.nutze(44, "Streaming", "mia") // 13:09
	p.will(kind, 2)
	p.nutze(10, "Streaming", "mia")
	p.will(kind, 3)
	for i, soll := range []string{"12:15", "12:26", "13:20"} {
		if x := kind.inhalt[i]; !strings.Contains(x["text"].(string), soll) || x["grund"] != "uhrzeit" {
			t.Errorf("%v", x)
		}
	}
}
func TestVorwarnungGemeinsam(t *testing.T) {
	t.Parallel()
	mia, tab, gruppe, p := neuePost(t), neuePost(t), neuePost(t), neu(t)
	p.kind(mia, "k1", "d:mia")
	p.kind(tab, "k2", "d:tab")
	p.kind(gruppe, "k3", "g:kinder")
	k := konto("i", 30, "", "", "")
	k.Gemeinsam = true
	p.konten(k)
	p.nutze(25, "Software", "mia")
	p.will(mia, 1)
	p.will(tab, 0) // liegt nur herum
	p.will(gruppe, 0)
	p.nutze(1, "Software", "mia", "tab")
	p.will(mia, 1)
	p.will(tab, 1)

	// Ein Empfänger für mehrere Geräte bekommt es nur einmal.
	p.e.Vorwarnung.Empfaenger = p.e.Vorwarnung.Empfaenger[2:]
	p.nutze(1, "Software", "mia", "tab")
	p.will(gruppe, 1)
	p.nutze(2, "Software", "mia", "tab")
	p.will(gruppe, 1)
}

func TestKindBekommtNieElternmeldungen(t *testing.T) {
	t.Parallel()
	eltern, kind, p := neuePost(t), neuePost(t), neu(t)
	p.hook(eltern)
	p.kind(kind, "k1", "d:mia")
	p.konten()
	p.Bericht = func(time.Time) (Nachricht, bool) { return Nachricht{Titel: "Woche"}, true }
	p.e.Bericht = vorgaben.Plan{An: true, Tag: 2, Uhrzeit: "13:00"}
	p.schritt(0)
	for _, a := range vorgaben.Arten {
		p.Melde(Ereignis{Art: a.ID, Geraet: "mia"})
	}
	p.schritt(time.Hour)
	p.will(eltern, len(vorgaben.Arten)+1)
	p.will(kind, 0)
	if err := p.Teste(context.Background(), vorgaben.Kind+"k1"); err != nil || kind.inhalt[0]["art"] != "test" {
		t.Errorf("%v %v", err, kind.inhalt)
	}
	if p.Teste(context.Background(), vorgaben.Kind+"fremd") == nil {
		t.Error("unbekannter Empfänger angenommen")
	}
}

func TestVorwarnungStoerung(t *testing.T) {
	t.Parallel()
	kind, p := neuePost(t), neu(t)
	p.kind(kind, "k1", "d:mia")
	p.konten(konto("v", 30, "", "", "Streaming"))
	kind.antworte(503)
	p.nutze(20, "Streaming", "mia")
	p.will(kind, 1)
	kind.antworte(200)
	p.schritt(75 * time.Second)
	p.will(kind, 2)
	if kind.inhalt[1]["titel"] != "Noch 9 Minuten" {
		t.Errorf("%v", kind.inhalt[1])
	}
	// Nach der Sperre nützt die Warnung nichts mehr.
	kind.antworte(503)
	p.uhr = p.uhr.Add(24 * time.Hour)
	p.nutze(20, "Streaming", "mia")
	kind.antworte(200)
	p.schritt(11 * time.Minute)
	p.will(kind, 3)
	if w := p.Wege()[vorgaben.Kind+"k1"]; w.Wartend != 0 || !w.An {
		t.Errorf("%+v", w)
	}
}

func TestVorwarnungGeheimnis(t *testing.T) {
	t.Parallel()
	kind, fremd, p := neuePost(t), neuePost(t), neu(t)
	ctx, weg := context.Background(), vorgaben.Kind+"k1"
	if p.SetzeGeheimnis(weg, "tk_1") == nil {
		t.Error("Geheimnis ohne Empfänger angenommen")
	}
	p.kind(kind, "k1", "d:mia")
	r := &p.e.Vorwarnung.Empfaenger[0]
	r.Weg, r.Thema = vorgaben.Ntfy, "mia"
	if err := p.SetzeGeheimnis(weg, "tk_1"); err != nil {
		t.Fatal(err)
	}
	p.starte()
	if err := p.Teste(ctx, weg); err != nil || kind.kopf[0] != "Bearer tk_1" || kind.inhalt[0]["topic"] != "mia" || !p.Wege()[weg].Hinterlegt {
		t.Errorf("%v %v %v", err, kind.kopf, kind.inhalt)
	}
	r.Adresse = fremd.URL
	if p.Teste(ctx, weg) == nil {
		t.Error("Geheimnis für anderen Host benutzt")
	}
	p.will(fremd, 0)
	p.e.Vorwarnung.Empfaenger = nil
	p.schritt(0)
	if roh, err := os.ReadFile(filepath.Join(p.ordner, "meldungen-geheim.json")); err != nil || strings.Contains(string(roh), "tk_1") {
		t.Errorf("Geheimnis des entfernten Empfängers liegt noch da: %s %v", roh, err)
	}
}

func TestVorwarnungPruefen(t *testing.T) {
	t.Parallel()
	bau := func() vorgaben.Einstellungen {
		e := vorgaben.Vorgabe()
		e.Ntfy.Thema = "eltern"
		e.Webhook.Adresse = "https://ha.example/eltern"
		e.Bericht.Ziele = []string{"d:mia", "g:kinder"}
		e.Vorwarnung = vorgaben.Vorwarnung{An: true, Schwellen: []int{30, 10}, Empfaenger: []vorgaben.Empfaenger{
			{ID: "a", An: true, Fuer: []string{"d:mia"}, Weg: vorgaben.Ntfy, Adresse: "https://ntfy.sh", Thema: "mia"},
			{ID: "b", An: true, Fuer: []string{"d:mia", "g:kinder"}, Weg: vorgaben.Webhook, Adresse: "http://192.168.1.9:8123/api/webhook/{geheim}"},
		}}
		return e
	}
	e := bau()
	if err := e.Pruefe(); err != nil {
		t.Fatal(err)
	}
	for i, aendere := range []func(v *vorgaben.Vorwarnung, a, b *vorgaben.Empfaenger){
		func(v *vorgaben.Vorwarnung, _, _ *vorgaben.Empfaenger) { v.Schwellen = nil },
		func(v *vorgaben.Vorwarnung, _, _ *vorgaben.Empfaenger) { v.Schwellen = []int{10, 10} },
		func(v *vorgaben.Vorwarnung, _, _ *vorgaben.Empfaenger) { v.Schwellen = []int{0} },
		func(v *vorgaben.Vorwarnung, _, _ *vorgaben.Empfaenger) { v.Schwellen = []int{121} },
		func(_ *vorgaben.Vorwarnung, a, _ *vorgaben.Empfaenger) { a.ID = "b" },
		func(_ *vorgaben.Vorwarnung, a, _ *vorgaben.Empfaenger) { a.ID = "a|b" },
		func(_ *vorgaben.Vorwarnung, a, _ *vorgaben.Empfaenger) { a.Fuer = nil },
		func(_ *vorgaben.Vorwarnung, a, _ *vorgaben.Empfaenger) { a.Fuer = []string{"alle"} },
		func(_ *vorgaben.Vorwarnung, a, _ *vorgaben.Empfaenger) { a.Weg = vorgaben.Mail },
		func(_ *vorgaben.Vorwarnung, a, _ *vorgaben.Empfaenger) { a.Thema = "" },
		func(_ *vorgaben.Vorwarnung, a, _ *vorgaben.Empfaenger) { a.Thema = "a/b" },
		func(_ *vorgaben.Vorwarnung, a, _ *vorgaben.Empfaenger) {
			a.Adresse, a.Thema = "https://NTFY.sh:443/", "eltern"
		},
		func(_ *vorgaben.Vorwarnung, _, b *vorgaben.Empfaenger) { b.Adresse = "https://ha.example/eltern" },
		func(_ *vorgaben.Vorwarnung, _, b *vorgaben.Empfaenger) { b.Adresse = "" },
		func(_ *vorgaben.Vorwarnung, _, b *vorgaben.Empfaenger) { b.Thema = "x" },
	} {
		e := bau()
		aendere(&e.Vorwarnung, &e.Vorwarnung.Empfaenger[0], &e.Vorwarnung.Empfaenger[1])
		if e.Pruefe() == nil {
			t.Errorf("Fall %d angenommen", i)
		}
	}
	e.EntferneZiel("d:mia")
	if l := e.Ziele(); !slices.Equal(l, []string{"g:kinder", "g:kinder"}) || len(e.Vorwarnung.Empfaenger) != 1 {
		t.Errorf("%v %+v", l, e.Vorwarnung.Empfaenger)
	}
}
