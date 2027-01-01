package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dnsblocker/internal/einstellungen"
)

// TestKIAnonym prüft, was wirklich beim KI-Dienst ankommt.
func TestKIAnonym(t *testing.T) {
	p := aufbau(t)
	gesendet, antwort := "", ""
	d := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gesendet = string(b)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": antwort}}}})
	}))
	t.Cleanup(d.Close)
	setze := func(x map[string]any) {
		t.Helper()
		k := map[string]any{"an": true, "art": "openai", "adresse": d.URL, "modell": "x", "zahlen": true, "anonym": true, "erklaeren": true, "fragen": true}
		for a, b := range x {
			k[a] = b
		}
		p.will("admin", "PUT", "ki", k, 200, nil)
	}
	geheim := func(was string) {
		t.Helper()
		for _, x := range []string{"Mia", "mia", "Laptop", "Robin", "192.168.", "kinder.example", "arbeit.example", "g:kinder", "g:arbeit"} {
			if strings.Contains(gesendet, x) {
				t.Errorf("%s verrät %q: %s", was, x, gesendet)
			}
		}
	}
	setze(nil)
	antwort = `{"antwort":"Gerät 1 bekommt ab 20 Uhr eine Sperre.","regeln":[{"domain":"video.example","fuer":["d:d1"],"von":"20:00","bis":"07:00","tage":[0,4]},{"domain":"b.example","fuer":["d:d99"]}]}`
	var a struct {
		Antwort string
		Regeln  []einstellungen.Regel
	}
	frage := map[string]any{"frage": "Sperre video.example auf dem Handy Mia (192.168.1.21), Mia soll schlafen"}
	p.will("admin", "POST", "ki/fragen", frage, 200, &a)
	geheim("Frage")
	if !strings.Contains(gesendet, "video.example auf dem Gerät 1") {
		t.Errorf("gesendet: %s", gesendet)
	}
	if !strings.HasPrefix(a.Antwort, "Handy Mia bekommt") || len(a.Regeln) != 1 || a.Regeln[0].Fuer[0] != "d:mia" || len(a.Regeln[0].Tage) != 2 {
		t.Errorf("%+v", a)
	}

	// Die Vorschau schickt nichts und zeigt genau das, was gesendet würde.
	vorher := gesendet
	gesendet = ""
	var v struct{ Text string }
	p.will("admin", "POST", "ki/vorschau", frage, 200, &v)
	var m struct{ Messages []struct{ Content string } }
	if json.Unmarshal([]byte(vorher), &m) != nil || len(m.Messages) != 2 || v.Text != m.Messages[0].Content+"\n\n"+m.Messages[1].Content || gesendet != "" {
		t.Errorf("Vorschau weicht ab:\n%s\n%s", v.Text, vorher)
	}

	// Auch das bisherige Gespräch geht nur maskiert und gekürzt mit.
	lang := []map[string]string{{"frage": "uralt", "antwort": "weg"}}
	for range kiMaxWechsel {
		lang = append(lang, map[string]string{"frage": "Was macht Handy Mia?", "antwort": "Handy Mia schaut Videos." + strings.Repeat("ä", 3000)})
	}
	antwort = `{"antwort":"ok","regeln":[]}`
	p.will("admin", "POST", "ki/fragen", map[string]any{"frage": "Und ab 21 Uhr?", "verlauf": lang}, 200, &a)
	geheim("Verlauf")
	if strings.Contains(gesendet, "uralt") || strings.Count(gesendet, "Du: Gerät 1 schaut Videos.") != kiMaxWechsel || strings.Contains(gesendet, strings.Repeat("ä", kiMaxZeichen)) {
		t.Errorf("Verlauf: %.3000s", gesendet)
	}

	antwort = "Gehört einem Werbenetz."
	p.will("admin", "POST", "ki/erklaeren", map[string]any{"domain": "a1b2c3d4e5f6.werbung.example", "geraet": "mia"}, 200, nil)
	geheim("Erklärung")
	if !strings.Contains(gesendet, "x.werbung.example") {
		t.Error(gesendet)
	}
	gesendet = ""
	p.will("admin", "POST", "ki/erklaeren", map[string]any{"domain": "mias-seite.example", "geraet": "mia"}, 400, nil)

	// Abgeschaltete Funktionen fragen nie.
	setze(map[string]any{"erklaeren": false, "fragen": false})
	p.will("admin", "POST", "ki/erklaeren", map[string]any{"domain": "werbung.example"}, 400, nil)
	p.will("admin", "POST", "ki/fragen", frage, 400, nil)
	if gesendet != "" {
		t.Errorf("trotzdem gesendet: %s", gesendet)
	}
	setze(map[string]any{"anonym": false})
	antwort = `{"antwort":"ok","regeln":[{"domain":"video.example","fuer":["d:mia"]}]}`
	p.will("admin", "POST", "ki/fragen", frage, 200, &a)
	if !strings.Contains(gesendet, "Handy Mia") || len(a.Regeln) != 1 || a.Regeln[0].Fuer[0] != "d:mia" {
		t.Errorf("%+v %s", a, gesendet)
	}
}
