package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/regeln"
)

func TestListenpflege(t *testing.T) {
	p := aufbau(t)
	gesendet, antwort := "", ""
	d := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gesendet = string(b)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": antwort}}}})
	}))
	t.Cleanup(d.Close)
	p.will("admin", "PUT", "pflege", map[string]any{"modus": "auto", "je_tag": 1}, 400, nil) // ohne KI
	p.will("admin", "PUT", "ki", map[string]any{"an": true, "art": "openai", "adresse": d.URL, "modell": "x", "anonym": true}, 200, nil)
	p.will("admin", "PUT", "pflege", map[string]any{"modus": "auto", "je_tag": 1}, 200, nil)

	frage := func(id, domain string) {
		p.s.Statistik.Nimm(dnsdienst.Eintrag{Zeit: time.Now(), IP: netip.MustParseAddr("192.168.1.21"), ID: id, Domain: domain, Typ: "A", Weg: dnsdienst.WegSelbst})
	}
	for _, x := range []string{"zaehler.beispielmessung.com", "zweiter.beispielmessung.com", "api.unbekannt-dienst.com", "mias-seite.com", "a1b2c3d4e5f6a7.kennung.com", "drucker.fritz.box", "login.microsoft.com", "tatsaechlich.org"} {
		frage("mia", x)
	}
	offen, _ := p.s.kandidaten(p.s.Kern.Jetzt(), time.Now())
	for _, x := range []string{"mias-seite.com", "a1b2c3d4e5f6a7.kennung.com", "drucker.fritz.box"} {
		if _, da := offen[x]; da {
			t.Errorf("%s dürfte nicht hinausgehen", x)
		}
	}
	if len(offen) != 5 {
		t.Errorf("%v", offen)
	}

	a := &pflegeAuftrag{offen: offen, gesperrt: map[string]uint32{"bilder.example": 50}, zweit: map[string][]string{"zaehler.beispielmessung.com": {"Streng"}, "zweiter.beispielmessung.com": {"Streng"}}}
	v, err := a.deuteUrteile(`Gern: {"urteile":[
		{"domain":"zaehler.beispielmessung.com","art":"tracking","sicher":95,"grund":"Zählt\nBesuche"},
		{"domain":"zweiter.beispielmessung.com","art":"tracking","sicher":95},
		{"domain":"api.unbekannt-dienst.com","art":"werbung","sicher":99},
		{"domain":"login.microsoft.com","art":"tracking","sicher":99},
		{"domain":"tatsaechlich.org","art":"werbung","sicher":40},
		{"domain":"erfunden.example","art":"werbung","sicher":99},
		{"domain":"bilder.example","art":"werbung","sicher":99},
		{"domain":"bilder.example","art":"stoert","sicher":90}]}`)
	if err != nil || len(v) != 4 || v[0].Grund != "Zählt Besuche" || !v[0].darfAllein() || v[2].darfAllein() || v[3].Art != "freigeben" || v[3].darfAllein() {
		t.Fatalf("%+v %v", v, err)
	}

	// Ohne zweite Meinung (keine Liste geladen) bleibt alles ein Vorschlag.
	antwort = `{"urteile":[{"domain":"zaehler.beispielmessung.com","art":"tracking","sicher":95,"grund":"Zählt"},{"domain":"api.unbekannt-dienst.com","art":"werbung","sicher":80,"grund":"Werbung"}]}`
	if err := p.s.pflegeDurchgang(t.Context()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(gesendet, "mia") || !strings.Contains(gesendet, "tatsaechlich.org") {
		t.Error(gesendet)
	}
	var x struct {
		Vorschlaege []PflegeVorschlag
		Eintraege   []einstellungen.KIEintrag
	}
	p.will("admin", "GET", "pflege", nil, 200, &x)
	if len(x.Vorschlaege) != 2 || len(x.Eintraege) != 0 {
		t.Fatalf("%+v", x)
	}
	gesperrt := func(domain string) bool {
		f := p.s.Kern.Jetzt().Entscheide(regeln.Wer{}, domain, time.Now())
		return f.Blockiert && f.Grund == "Liste: "+regeln.KIListe
	}
	p.will("admin", "POST", "pflege/vorschlaege", map[string]any{"ids": []string{x.Vorschlaege[0].ID}, "ja": true}, 200, nil)
	p.will("admin", "POST", "pflege/vorschlaege", map[string]any{"ids": []string{x.Vorschlaege[1].ID}, "ja": false}, 200, nil)
	if d := x.Vorschlaege[0].Domain; !gesperrt(d) || !gesperrt("unter."+d) || gesperrt("beispielmessung.com") {
		t.Error("Sperre greift nicht richtig")
	}
	if d := x.Vorschlaege[1].Domain; p.s.Pflegebuch.stand.Geprueft[d] != pflegeNie {
		t.Error("Abgelehntes käme wieder")
	}
	// Alles war schon an der Reihe, also geht nichts mehr hinaus.
	gesendet = ""
	if err := p.s.pflegeDurchgang(t.Context()); err != nil || gesendet != "" {
		t.Error(err, gesendet)
	}
	p.will("admin", "DELETE", "pflege/"+x.Vorschlaege[0].Domain, nil, 200, nil)
	if gesperrt(x.Vorschlaege[0].Domain) {
		t.Error("nicht entfernt")
	}
	antwort = "Das weiß ich nicht."
	frage("mia", "noch-eine.org")
	if err := p.s.pflegeDurchgang(t.Context()); err == nil {
		t.Error("unbrauchbare Antwort angenommen")
	}
}

// TestKIAuswahl prüft, dass Abgewähltes wirklich nicht hinausgeht.
func TestKIAuswahl(t *testing.T) {
	p := aufbau(t)
	p.s.Statistik.Nimm(dnsdienst.Eintrag{Zeit: time.Now(), ID: "mia", Domain: "video.beispiel.com", Typ: "A", Weg: dnsdienst.WegSelbst})
	lies := func(ki map[string]any) map[string]any {
		t.Helper()
		k := map[string]any{"art": "openai", "adresse": "http://127.0.0.1:1/v1", "modell": "x", "anonym": true, "fragen": true}
		for a, b := range ki {
			k[a] = b
		}
		p.will("admin", "PUT", "ki", k, 200, nil)
		var v struct{ Text string }
		p.will("admin", "POST", "ki/vorschau", map[string]string{"frage": "Was ist los?"}, 200, &v)
		_, roh, _ := strings.Cut(v.Text, "Einstellungen:\n")
		roh, _, _ = strings.Cut(roh, "\n\nFrage:")
		aus := map[string]any{}
		if err := json.Unmarshal([]byte(roh), &aus); err != nil {
			t.Fatal(err, roh)
		}
		return aus
	}
	hat := func(m map[string]any, namen ...string) {
		t.Helper()
		for _, n := range []string{"geraete", "gruppen", "netze", "regeln", "uhrzeit", "heute", "meistgefragte_domains_heute"} {
			if _, da := m[n]; da != slices.Contains(namen, n) {
				t.Errorf("%s: %v", n, da)
			}
		}
	}
	hat(lies(nil), "geraete", "gruppen", "netze", "regeln", "uhrzeit")
	hat(lies(map[string]any{"ohne": []string{"geraete", "gruppen", "netze", "regeln", "uhrzeit"}}))
	m := lies(map[string]any{"ohne": []string{"geraete"}, "zahlen": true, "domains": true})
	hat(m, "gruppen", "netze", "regeln", "uhrzeit", "heute", "meistgefragte_domains_heute")
	if d, _ := m["meistgefragte_domains_heute"].(map[string]any)["alle Geräte"].(map[string]any); d["video.beispiel.com"] != 1.0 {
		t.Errorf("%v", m["meistgefragte_domains_heute"])
	}
	p.will("admin", "PUT", "ki", map[string]any{"art": "openai", "adresse": "http://127.0.0.1:1/v1", "modell": "x", "ohne": []string{"quatsch"}}, 400, nil)
}

// TestPflegeNebenserver prüft, dass auch zählt, was nur der zweite Server sieht.
func TestPflegeNebenserver(t *testing.T) {
	t.Parallel()
	h, n := aufbau(t), aufbau(t)
	n.s.Verbund.Melde = n.s.Meldung
	if err := h.s.Kern.AendereAls("Test", "Test", func(e *einst) error { e.Pflege.Modus = einstellungen.PflegeVorschlag; return nil }); err != nil {
		t.Fatal(err)
	}
	var x struct{ Code string }
	h.will("admin", "POST", "verbund/code", map[string]any{"adresse": strings.TrimPrefix(h.url, "http://")}, 200, &x)
	n.will("admin", "POST", "verbund/beitreten", map[string]any{"code": x.Code}, 200, nil)
	n.s.Statistik.Nimm(dnsdienst.Eintrag{Zeit: time.Now(), ID: "mia", Domain: "nur-nebenan.com", Typ: "A", Weg: dnsdienst.WegSelbst})
	n.s.mu.Lock()
	n.s.kandidatenZeit = time.Time{}
	n.s.mu.Unlock()
	n.s.Verbund.Gleiche(t.Context())
	if offen, _ := h.s.kandidaten(h.s.Kern.Jetzt(), time.Now()); offen["nur-nebenan.com"] == 0 {
		t.Errorf("kommt nicht an: %v %+v", offen, h.s.Verbund.Nebenserver())
	}
	if _, b := h.ruf("admin", "GET", "stand", nil, nil); strings.Contains(string(b), "nur-nebenan.com") {
		t.Error("Kandidaten stehen im Stand")
	}
	n.will("admin", "POST", "pflege/jetzt", nil, 400, nil)
	n.will("admin", "PUT", "pflege", map[string]any{"modus": "aus", "je_tag": 10}, 400, nil)
}
