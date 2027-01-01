package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Der Nebenserver bekommt die KI samt Schlüssel, ohne dass der Schlüssel
// irgendwo zu lesen ist.
func TestKIVerbund(t *testing.T) {
	t.Parallel()
	h, n := aufbau(t), aufbau(t)
	const eins, zwei, eigen = "probe-eins-123", "probe-zwei-456", "probe-eigen-789"
	setze := func(p *probe, soll int, adresse string, schluessel any) {
		t.Helper()
		k := map[string]any{"an": true, "art": "openai", "adresse": adresse, "modell": "a/b", "erklaeren": true, "ohne": []string{"regeln"}}
		if schluessel != nil {
			k["schluessel"] = schluessel
		}
		p.will("admin", "PUT", "ki", k, soll, nil)
	}
	gleiche := func() {
		t.Helper()
		n.s.Verbund.Gleiche(context.Background())
		if f := n.s.Verbund.Folgt(); f == nil || f.Fehler != "" {
			t.Fatalf("Abgleich: %+v", f)
		}
	}
	ist := func(adresse, schluessel string) {
		t.Helper()
		if k := n.s.Kern.Einstellungen().KI; k.Adresse != adresse || n.s.KI.FuerVerbund() != schluessel {
			t.Errorf("Adresse %q, Schlüssel stimmt: %v", k.Adresse, n.s.KI.FuerVerbund() == schluessel)
		}
	}
	// Hat der Hauptserver nie eine KI bekommen, bleibt die des Nebenservers.
	setze(n, 200, "https://eigen.example/v1", eigen)
	var c struct{ Code string }
	h.will("admin", "POST", "verbund/code", map[string]any{"adresse": strings.TrimPrefix(h.url, "http://")}, 200, &c)
	n.will("admin", "POST", "verbund/beitreten", map[string]any{"code": c.Code}, 200, nil)
	gleiche()
	ist("https://eigen.example/v1", eigen)

	setze(h, 200, "https://eins.example/v1", eins)
	gleiche()
	ist("https://eins.example/v1", eins)
	if o := n.s.Kern.Einstellungen().KI.Ohne; len(o) != 1 || o[0] != "regeln" {
		t.Errorf("Auswahl: %v", o)
	}
	// Nur der Schlüssel wechselt.
	setze(h, 200, "https://eins.example/v1", zwei)
	gleiche()
	ist("https://eins.example/v1", zwei)

	// Am Nebenserver lässt sich nichts ändern, auch nicht nur der Schlüssel.
	setze(n, 400, "https://fremd.example/v1", "x")
	setze(n, 400, "https://eins.example/v1", "x")
	ist("https://eins.example/v1", zwei)

	// Nirgends zu lesen, außer in der eigenen Datei.
	for _, p := range []*probe{h, n} {
		for _, weg := range []string{"stand", "verbund", "ha", "sicherung"} {
			if _, b := p.ruf("admin", "GET", weg, nil, nil); strings.Contains(string(b), zwei) {
				t.Errorf("Schlüssel in %s", weg)
			}
		}
		err := filepath.Walk(p.ordner, func(f string, i os.FileInfo, err error) error {
			if err != nil || i.IsDir() || i.Name() == "ki-schluessel" {
				return nil
			}
			if b, _ := os.ReadFile(f); strings.Contains(string(b), zwei) {
				t.Errorf("Schlüssel in %s", i.Name())
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	}

	// Ein anderer Dienst ohne Schlüssel: Der alte darf nicht mitgehen.
	setze(h, 200, "https://drei.example/v1", nil)
	gleiche()
	ist("https://drei.example/v1", "")
}

// Die Auswahl eines Dienstes lässt sich ansehen, ohne etwas zu speichern, und
// der gespeicherte Schlüssel geht nur an seinen Dienst.
func TestKIModelle(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	dienst := func(kopf *string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			*kopf = r.Header.Get("Authorization")
			_, _ = w.Write([]byte(`{"data":[{"id":"alt","created":1},{"id":"neu","created":2},{"id":"text-embedding"}]}`))
		}))
		t.Cleanup(s.Close)
		return s.URL + "/v1"
	}
	var ka, kb string
	a, b := dienst(&ka), dienst(&kb)
	p.will("admin", "PUT", "ki", map[string]any{"an": true, "art": "openai", "adresse": a, "modell": "neu", "schluessel": "geheim-a"}, 200, nil)
	var l []struct{ ID string }
	hole := func(x map[string]any) {
		t.Helper()
		l = nil
		x["art"] = "openai"
		p.will("admin", "POST", "ki/modelle", x, 200, &l)
		if len(l) != 2 || l[0].ID != "neu" {
			t.Errorf("%+v", l)
		}
	}
	hole(map[string]any{"adresse": a})
	hole(map[string]any{"adresse": b})
	if ka != "Bearer geheim-a" || kb != "" {
		t.Errorf("Schlüssel ging an den falschen Dienst: %q %q", ka, kb)
	}
	hole(map[string]any{"adresse": b, "schluessel": "geheim-b"})
	if kb != "Bearer geheim-b" || p.s.KI.FuerVerbund() != "geheim-a" || p.s.Kern.Einstellungen().KI.Adresse != a {
		t.Error("beim Ansehen gespeichert")
	}
	p.will("admin", "POST", "ki/modelle", map[string]any{"art": "openai", "adresse": "file:///etc"}, 400, nil)
}
