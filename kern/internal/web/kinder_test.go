package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"dnsblocker/internal/regeln"
)

func zeitkonto(id, name string, minuten int, fuer ...string) map[string]any {
	tage := make([]map[string]any, 7)
	for i := range tage {
		tage[i] = map[string]any{"minuten": minuten, "von": "", "bis": ""}
	}
	return map[string]any{"id": id, "name": name, "fuer": fuer, "kategorien": []string{}, "dienste": []string{}, "ausnahmen": []string{"Lernen"}, "gemeinsam": false, "tage": tage, "an": true}
}

func (p *probe) gesperrt(geraet, domain string) string {
	p.t.Helper()
	var e struct{ Code string }
	p.will("admin", "GET", "pruefen?geraet="+geraet+"&domain="+domain, nil, 200, &e)
	return e.Code
}

func TestZeitkontenVerwalten(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	p.will("eltern", "PUT", "zeiten", zeitkonto("", "Alle", 0, "alle"), 403, nil)
	p.will("eltern", "PUT", "zeiten", zeitkonto("", "Zu lang", 1441, "g:kinder"), 400, nil)
	var k struct{ ID string }
	p.will("eltern", "PUT", "zeiten", zeitkonto("", "Internet", 0, "g:kinder"), 200, &k)
	if c := p.gesperrt("mia", "x.example"); c != regeln.CodeZeit {
		t.Errorf("Code %q", c)
	}

	// Kind bittet um Zeit, Eltern geben eine andere Dauer.
	p.will("mitglied", "POST", "anfragen", map[string]any{"geraet": "tab", "konto": k.ID, "minuten": 30}, 403, nil)
	p.will("mitglied", "POST", "anfragen", map[string]any{"geraet": "mia", "konto": k.ID, "minuten": 500}, 400, nil)
	p.will("mitglied", "POST", "anfragen", map[string]any{"geraet": "mia", "konto": "gibtsnicht", "minuten": 30}, 404, nil)
	p.will("mitglied", "POST", "anfragen", map[string]any{"geraet": "mia", "konto": k.ID, "minuten": 30, "text": "Bitte"}, 200, nil)
	l := p.s.Anfragen.Alle()
	if len(l) != 1 || l[0].Art != "zeit" || l[0].Text != "Bitte" {
		t.Fatalf("%+v", l)
	}
	p.will("eltern", "POST", "anfragen/"+l[0].ID, map[string]any{"erlauben": true, "minuten": 45}, 200, nil)
	if c := p.gesperrt("mia", "x.example"); c != "" {
		t.Errorf("trotz Bonus gesperrt: %q", c)
	}
	if c := p.gesperrt("tab", "x.example"); c != regeln.CodeZeit {
		t.Errorf("Bonus gilt auch für das Tablet: %q", c)
	}
	var s struct {
		Kinder struct {
			Zeiten []struct {
				Aenderbar bool
				Stand     []struct {
					Geraet               string
					Erlaubt, Rest, Bonus int
				}
			}
		}
	}
	p.will("mitglied", "GET", "stand", nil, 200, &s)
	if z := s.Kinder.Zeiten; len(z) != 1 || z[0].Aenderbar || len(z[0].Stand) != 1 || z[0].Stand[0].Geraet != "mia" || z[0].Stand[0].Rest != 45 {
		t.Errorf("%+v", z)
	}
	p.will("eltern", "POST", "zeiten/"+k.ID+"/bonus", map[string]any{"geraet": "lap", "minuten": 15}, 403, nil)
	p.will("eltern", "POST", "zeiten/"+k.ID+"/bonus", map[string]any{"geraet": "mia", "minuten": -45}, 200, nil)
	if c := p.gesperrt("mia", "x.example"); c != regeln.CodeZeit {
		t.Errorf("Bonus nicht zurückgenommen: %q", c)
	}

	// Ein fremdes Konto lässt sich nicht durch Umschreiben kapern.
	var f struct{ ID string }
	p.will("admin", "PUT", "zeiten", zeitkonto("", "Arbeit", -1, "g:arbeit"), 200, &f)
	p.will("eltern", "PUT", "zeiten", zeitkonto(f.ID, "Arbeit", 0, "g:kinder"), 403, nil)
	p.will("eltern", "DELETE", "zeiten/"+f.ID, nil, 403, nil)
	p.will("eltern", "DELETE", "zeiten/"+k.ID, nil, 200, nil)
	if c := p.gesperrt("mia", "x.example"); c != "" {
		t.Errorf("gelöscht, aber %q", c)
	}
	p.will("admin", "DELETE", "gruppen/arbeit", nil, 200, nil)
	if n := len(p.s.Kern.Einstellungen().Kinder.Zeiten); n != 0 {
		t.Errorf("%d Konten ohne Ziel übrig", n)
	}
}

func TestLernenUndSchalter(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	p.will("eltern", "POST", "lernen", map[string]any{"ziel": "g:arbeit", "minuten": 30}, 403, nil)
	p.will("eltern", "POST", "lernen", map[string]any{"ziel": "g:kinder", "minuten": 30}, 200, nil)
	if c := p.gesperrt("mia", "x.example"); c != regeln.CodeLernen {
		t.Errorf("Code %q", c)
	}
	// Nur Gewähltes sperren, wieder zurücknehmen, fremde Gruppen bleiben tabu.
	wahl := map[string]any{"sperren": true, "zu": map[string]any{"kategorien": []string{"Spiele"}, "dienste": []string{}}, "offen": map[string]any{"kategorien": []string{}, "dienste": []string{}}}
	p.will("eltern", "PUT", "kinder", map[string]any{"ziel": "g:arbeit", "lern_wahl": wahl}, 403, nil)
	p.will("eltern", "PUT", "kinder", map[string]any{"ziel": "g:kinder", "lern_wahl": wahl}, 200, nil)
	p.will("eltern", "PUT", "kinder", map[string]any{"ziel": "g:kinder", "lern_wahl": wahl}, 200, nil)
	if c := p.gesperrt("mia", "x.example"); c != "" {
		t.Errorf("nicht gewählt, aber %q", c)
	}
	var st struct {
		Kinder struct {
			LernWahl []struct {
				Ziel    string
				Sperren bool
			} `json:"lern_wahl"`
		}
	}
	if p.will("mitglied", "GET", "stand", nil, 200, &st); len(st.Kinder.LernWahl) != 1 || !st.Kinder.LernWahl[0].Sperren || st.Kinder.LernWahl[0].Ziel != "g:kinder" {
		t.Errorf("%+v", st)
	}
	p.will("eltern", "PUT", "kinder", map[string]any{"ziel": "g:kinder", "lern_wahl": map[string]any{"weg": true}}, 200, nil)
	if c := p.gesperrt("mia", "x.example"); c != regeln.CodeLernen {
		t.Errorf("Code %q", c)
	}
	p.will("eltern", "POST", "lernen", map[string]any{"ziel": "g:kinder", "minuten": 0}, 200, nil)
	p.will("eltern", "POST", "ruhe", map[string]any{"ziel": "alle", "minuten": 30}, 403, nil)
	p.will("admin", "POST", "ruhe", map[string]any{"ziel": "alle", "minuten": 30}, 200, nil)
	if c := p.gesperrt("lap", "x.example"); c != regeln.CodeRuhe {
		t.Errorf("Internet-Pause: %q", c)
	}
	p.will("admin", "POST", "ruhe", map[string]any{"ziel": "alle", "minuten": 0}, 200, nil)
	if c := p.gesperrt("mia", "x.example"); c != "" {
		t.Errorf("Internet-Pause bleibt: %q", c)
	}
	p.will("eltern", "PUT", "kinder", map[string]any{"ziel": "g:arbeit", "nur_erlaubt": true}, 403, nil)
	p.will("eltern", "PUT", "kinder", map[string]any{"ziel": "g:kinder", "nur_erlaubt": true}, 200, nil)
	p.will("eltern", "PUT", "kinder", map[string]any{"ziel": "g:kinder", "safesearch": true}, 200, nil)
	if c := p.gesperrt("mia", "x.example"); c != regeln.CodeNurErlaubt {
		t.Errorf("Code %q", c)
	}
	if e := p.s.Kern.Einstellungen(); len(e.DNS.SafeSearch) != 1 || len(e.Kinder.NurErlaubt) != 1 {
		t.Errorf("%v %v", e.DNS.SafeSearch, e.Kinder.NurErlaubt)
	}
}

// Die Anfrageseite geht ohne Anmeldung, gibt aber nur Auskunft über das eigene Gerät.
func TestAnfrageseite(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	ruf := func(methode, host, weg string, body any) (int, string) {
		t.Helper()
		b, _ := json.Marshal(body)
		r, _ := http.NewRequest(methode, p.url+weg, bytes.NewReader(b))
		if host != "" {
			r.Host = host
		}
		a, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer a.Body.Close()
		roh, _ := io.ReadAll(a.Body)
		return a.StatusCode, string(roh)
	}
	if st, b := ruf("GET", "internet.home", "/api/hier", nil); st != 200 || !strings.Contains(b, `"bekannt":false`) || strings.Contains(b, "Handy Mia") {
		t.Errorf("%d %s", st, b)
	}
	if st, _ := ruf("POST", "internet.home", "/api/hier/anfrage", map[string]any{"domain": "x.example"}); st != 400 {
		t.Errorf("unbekanntes Gerät durfte fragen: %d", st)
	}
	p.will("admin", "PUT", "geraete/neu", map[string]any{"name": "Dieses", "symbol": "tv", "gruppe": "kinder", "ips": []string{"127.0.0.1"}}, 200, nil)
	if st, b := ruf("GET", "", "/api/hier?domain=kinder.example", nil); st != 200 || !strings.Contains(b, `"code":"R1"`) || !strings.Contains(b, "Dieses") {
		t.Errorf("%d %s", st, b)
	}
	// Eine fremde Webseite, die ihren Namen auf uns zeigen lässt, erfährt nichts.
	if st, _ := ruf("GET", "fremd.example", "/api/hier", nil); st != 403 {
		t.Errorf("fremder Name: %d", st)
	}
	if st, b := ruf("POST", "internet.home", "/api/hier/anfrage", map[string]any{"domain": "kinder.example"}); st != 200 || len(p.s.Anfragen.Alle()) != 1 {
		t.Errorf("%d %s", st, b)
	}
	// Unter dem Namen der Seite gibt es keine Verwaltung.
	if st, _ := ruf("POST", "internet.home", "/api/anmelden", map[string]any{"name": "Robin", "passwort": pw}); st != 403 {
		t.Errorf("Anmelden über die Anfrageseite: %d", st)
	}

	// Umgeleitete Domains zeigen die Seite nur, wenn das eingeschaltet ist.
	seite := func(host string) bool { return p.s.fuerSeite(&http.Request{Host: host, RemoteAddr: "127.0.0.1:5"}) }
	if seite("kinder.example") {
		t.Error("Umleitung ist noch aus")
	}
	p.will("admin", "PUT", "einstellungen", map[string]any{"seite": map[string]any{"umleiten": true}}, 200, nil)
	if !seite("kinder.example") || seite("offen.example") || !seite("internet.home:8080") {
		t.Error("Umleitung falsch zugeordnet")
	}
	p.will("admin", "PUT", "einstellungen", map[string]any{"seite": map[string]any{"name": "ohnepunkt"}}, 400, nil)
}

func TestVerbundZeiten(t *testing.T) {
	t.Parallel()
	h, n := aufbau(t), aufbau(t)
	var c struct{ Code string }
	h.will("admin", "POST", "verbund/code", map[string]any{"adresse": strings.TrimPrefix(h.url, "http://")}, 200, &c)
	var k struct{ ID string }
	h.will("admin", "PUT", "zeiten", zeitkonto("", "Internet", 0, "g:kinder"), 200, &k)
	n.will("admin", "POST", "verbund/beitreten", map[string]any{"code": c.Code}, 200, nil)
	gleiche := func() { n.s.Verbund.Gleiche(context.Background()) }

	n.will("mitglied", "POST", "anfragen", map[string]any{"geraet": "mia", "konto": k.ID, "minuten": 30}, 200, nil)
	gleiche()
	l := h.s.Anfragen.Alle()
	if len(l) != 1 {
		t.Fatalf("Bitte kommt nicht an: %+v", l)
	}
	n.will("admin", "POST", "anfragen/"+l[0].ID, map[string]any{"erlauben": true}, 400, nil)
	h.will("admin", "POST", "anfragen/"+l[0].ID, map[string]any{"erlauben": true}, 200, nil)
	gleiche()
	if len(n.s.Anfragen.Alle()) != 0 {
		t.Error("beantwortete Bitte bleibt stehen")
	}
	if c := n.gesperrt("mia", "x.example"); c != "" {
		t.Errorf("Bonus kommt nicht an: %q", c)
	}
}
