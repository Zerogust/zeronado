package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"dnsblocker/internal/router"
)

func TestInSprache(t *testing.T) {
	for kopf, soll := range map[string]string{"de": "auf Deutsch", "": "auf Deutsch", "en": "auf Englisch", "en-GB,de;q=0.5": "auf Englisch"} {
		r := &http.Request{Header: http.Header{"Accept-Language": {kopf}}}
		for _, a := range []string{kiErklaere, kiHelfe} {
			if x := inSprache(r, a); !strings.Contains(x, "Antworte "+soll) {
				t.Errorf("%q: %q fehlt", kopf, soll)
			}
		}
	}
}

// Ein Platzhalter, der nur auf einer Seite steht, ließe Zahlen oder Namen verschwinden.
func TestWoerterbuch(t *testing.T) {
	for _, p := range []string{"ui/en.json", "ui/sperre/en.json"} {
		roh, err := ui.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		if err := json.Unmarshal(roh, &m); err != nil {
			t.Fatal(p, err)
		}
		for de, en := range m {
			n := strings.Count(de, "{}")
			aus := strings.Count(en, "{}")
			for i := 1; i <= 9; i++ {
				if strings.Contains(en, "{"+string(rune('0'+i))+"}") {
					aus++
				}
			}
			if n != aus || en == "" {
				t.Errorf("%s: %q hat %d Platzhalter, %q hat %d", p, de, n, en, aus)
			}
		}
	}
}

// Die Router-Anleitungen kommen vom Server. Fehlte eine Übersetzung, stünde
// mitten in den Schritten deutscher Text.
func TestRouterUebersetzt(t *testing.T) {
	roh, err := ui.ReadFile("ui/en.json")
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	if err := json.Unmarshal(roh, &m); err != nil {
		t.Fatal(err)
	}
	for _, a := range router.Alle {
		for _, s := range append(append([]string{a.Vorab, a.Hinweis, a.AbfangenText}, a.Schritte...), a.Abfangen...) {
			if s != "" && m[s] == "" {
				t.Errorf("%s: ohne Übersetzung: %s", a.ID, s)
			}
		}
	}
}
