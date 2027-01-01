package web

import (
	"context"
	"strings"
	"testing"
	"time"
)

type haAntwort struct {
	Gekoppelt bool
	Hier      string
	Ueber     struct {
		Adresse   string
		Gemeinsam bool
	}
	Server []struct {
		Hier, Erreichbar, Haelt bool
		ID, Rolle, DNS, Name    string
		Zuletzt                 time.Time
	}
	Gemeinsam struct {
		Stufe         string
		Einstellungen map[string]any
	}
	Pruefungen []struct {
		ID, Fingerabdruck      string
		Haupt                  bool
		Bestaetigt, Gegenseite bool
	}
	Abgleich struct{ Fehler string }
}

// TestHA koppelt zwei Server mit Fingerabdruck und sieht auf beiden nach.
func TestHA(t *testing.T) {
	h, n := aufbau(t), aufbau(t)
	h.s.Verbund.MitPruefung, n.s.Verbund.MitPruefung = true, true
	stand := func(p *probe) (x haAntwort) {
		t.Helper()
		p.will("admin", "GET", "ha", nil, 200, &x)
		return x
	}
	if x := stand(h); x.Gekoppelt || len(x.Server) != 1 || !x.Server[0].Hier || x.Server[0].DNS != "gesund" || x.Ueber.Adresse != "127.0.0.1" || x.Ueber.Gemeinsam || x.Gemeinsam.Stufe != "aus" {
		t.Errorf("allein: %+v", x)
	}
	h.will("admin", "PUT", "ha", map[string]any{"einstellungen": map[string]any{"an": true, "partner": "x", "adresse": "192.168.1.9"}}, 400, nil)

	var c struct{ Code string }
	h.will("admin", "POST", "verbund/code", map[string]any{"adresse": strings.TrimPrefix(h.url, "http://")}, 200, &c)
	n.will("admin", "POST", "verbund/beitreten", map[string]any{"code": c.Code}, 200, nil)
	gleiche := func() { n.s.Verbund.Gleiche(context.Background()) }
	gleiche()
	if stand(n).Gekoppelt {
		t.Fatal("gekoppelt ohne Fingerabdruck")
	}
	finger := map[*probe]string{}
	for _, p := range []*probe{h, n} {
		x := stand(p).Pruefungen
		if len(x) != 1 || x[0].Fingerabdruck == "" || x[0].Haupt != (p == h) {
			t.Fatalf("Prüfungen: %+v", x)
		}
		finger[p] = x[0].Fingerabdruck
	}
	id := stand(h).Pruefungen[0].ID
	h.will("admin", "POST", "verbund/pruefung/"+id, map[string]any{"fingerabdruck": "0000"}, 400, nil)
	h.will("admin", "POST", "verbund/pruefung/"+id, map[string]any{"fingerabdruck": finger[n]}, 200, nil)
	n.will("admin", "POST", "verbund/pruefung/"+stand(n).Pruefungen[0].ID, map[string]any{"fingerabdruck": finger[h]}, 200, nil)
	for range 3 {
		gleiche()
	}
	hx, nx := stand(h), stand(n)
	for _, x := range []haAntwort{hx, nx} {
		if !x.Gekoppelt || len(x.Server) != 2 || !x.Server[1].Erreichbar || x.Server[1].DNS != "gesund" || x.Server[1].Zuletzt.IsZero() || x.Abgleich.Fehler != "" {
			t.Fatalf("gekoppelt: %+v", x)
		}
	}
	if hx.Server[0].Rolle != "haupt" || hx.Server[1].Rolle != "neben" || nx.Server[0].Rolle != "neben" || nx.Server[1].Rolle != "haupt" {
		t.Errorf("Rollen: %+v %+v", hx.Server, nx.Server)
	}
	n.will("admin", "PUT", "ha", map[string]any{"einstellungen": map[string]any{"adresse": "192.168.1.9"}}, 400, nil)
	n.will("admin", "PUT", "ha", map[string]any{"einstellungen": map[string]any{"schnittstelle": "eth0"}}, 200, nil)
	if n.s.Kern.Einstellungen().Ausfall.Schnittstelle != "eth0" {
		t.Error("Netzwerkanschluss nicht übernommen")
	}
	h.will("admin", "PUT", "ha", map[string]any{"einstellungen": map[string]any{"adresse": "192.168.1.9", "partner": hx.Server[1].ID}}, 200, nil)
	gleiche()
	if e := n.s.Kern.Einstellungen().Ausfall; e.Adresse.String() != "192.168.1.9" || e.Schnittstelle != "eth0" {
		t.Errorf("Abgleich der gemeinsamen Adresse: %+v", e)
	}
	h.will("eltern", "GET", "ha", nil, 403, nil)
	h.will("admin", "POST", "ha/uebergeben", nil, 400, nil)
}
