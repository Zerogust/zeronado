package ki

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"dnsblocker/internal/einstellungen"
)

func TestOffeneSchnittstelle(t *testing.T) {
	t.Parallel()
	var kopf string
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kopf = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/models"):
			_, _ = w.Write([]byte(`{"data":[{"id":"klein"},{"id":"gross"}]}`))
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			var x struct{ Model string }
			_ = json.NewDecoder(r.Body).Decode(&x)
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"Hallo von ` + x.Model + `"}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer h.Close()
	d, err := Oeffne(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SetzeSchluessel("test-wert"); err != nil || !d.HatSchluessel() {
		t.Fatal(err)
	}
	k := einstellungen.KI{An: true, Art: einstellungen.KIOpenAI, Adresse: h.URL + "/v1", Modell: "klein"}
	if s, err := d.Frage(context.Background(), k, "System", "Frage"); err != nil || s != "Hallo von klein" || kopf != "Bearer test-wert" {
		t.Errorf("%q %v %q", s, err, kopf)
	}
	if m, err := d.Modelle(context.Background(), k); err != nil || !strings.Contains(strings.Join(namen(m), " "), "gross") {
		t.Errorf("%v %v", m, err)
	}
	k.Adresse = h.URL + "/falsch/v1x"
	h.Close()
	if _, err := d.Frage(context.Background(), k, "", "x"); err == nil {
		t.Error("Ausfall nicht gemeldet")
	}
}

func namen(m any) []string { roh, _ := json.Marshal(m); return []string{string(roh)} }

// TestAnbieterAngaben prüft Fallrückwege und die Datenschutzangabe für
// OpenRouter.
func TestAnbieterAngaben(t *testing.T) {
	t.Parallel()
	var fragen []map[string]any
	antworten := []string{}
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/endpoints/zdr") {
			_, _ = w.Write([]byte(`{"data":[{"model_id":"a/b"},{"model_id":"a/b"}]}`))
			return
		}
		x := map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&x)
		fragen = append(fragen, x)
		a := antworten[0]
		antworten = antworten[1:]
		if a == "400" {
			w.WriteHeader(400)
			return
		}
		_, _ = w.Write([]byte(a))
	}))
	defer h.Close()
	d, err := Oeffne(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Alle Namen führen zum Testserver.
	d.client.Transport = umleitung{h.URL}
	k := einstellungen.KI{An: true, Art: einstellungen.KIOpenAI, Adresse: "https://openrouter.ai/api/v1", Modell: "a/b"}
	antworten = []string{"400", `{"choices":[{"message":{"content":"gut"}}]}`}
	if s, err := d.FrageJSON(t.Context(), k, "s", "f"); err != nil || s != "gut" || len(fragen) != 2 {
		t.Fatal(s, err, len(fragen))
	}
	for i, f := range fragen {
		w, _ := f["provider"].(map[string]any)
		if w["data_collection"] != "deny" || w["zdr"] != true {
			t.Errorf("Frage %d ohne Datenschutzangabe: %v", i, f)
		}
		if _, da := f["response_format"]; da != (i == 0) {
			t.Errorf("Frage %d: response_format %v", i, da)
		}
	}
	for a, will := range map[string]string{
		`{"error":{"code":402}}`: "Guthaben",
		`{"choices":[{"message":{"content":""},"finish_reason":"length"}]}`: "zu lang",
		`{"choices":[{"message":{"content":null}}]}`:                        "nichts geantwortet",
	} {
		antworten = []string{a}
		if _, err := d.Frage(t.Context(), k, "s", "f"); err == nil || !strings.Contains(err.Error(), will) {
			t.Errorf("%s: %v", a, err)
		}
	}
	antworten = []string{`{"data":[{"id":"a/b","name":"Firma: A","context_length":64000,"created":1700000000,"supported_parameters":["response_format"],"architecture":{"output_modalities":["text"]},"benchmarks":{"artificial_analysis":{"intelligence_index":44.4}},"pricing":{"prompt":"0.0000015","completion":"0.000002"}},
		{"id":"c/klein","context_length":8000},{"id":"c/bild","architecture":{"output_modalities":["text","image"]}},{"id":"openrouter/fusion"},{"id":"a/b:batch","context_length":64000,"endpoints":["/api/v1/batches"]},
		{"id":"openrouter/auto","pricing":{"prompt":"-1","completion":"-1"}}]}`}
	m, err := d.Modelle(t.Context(), k)
	if err != nil || len(m) != 2 || !m[0].Preis || m[0].Ein != 1.5 || m[1].Preis {
		t.Fatalf("%+v %v", m, err)
	}
	if soll := (Modell{ID: "a/b", Name: "A", Von: "Firma", Kontext: 64000, Preis: true, Ein: 1.5, Aus: 2, Seit: 1700000000, Rang: 1, Klug: 44, JSON: true, OhneSpeicherung: true}); m[0] != soll || m[1].Rang != 6 || m[1].OhneSpeicherung {
		t.Errorf("%+v", m)
	}
}

func TestAndereArt(t *testing.T) {
	t.Parallel()
	for id, soll := range map[string]bool{"gpt-6-luna": false, "mistral-large-latest": false, "text-embedding-3-large": true, "gpt-4o-mini-tts": true, "nomic-embed-text": true, "whisper-1": true, "gemini-3-flash-image": true} {
		if andereArt(id) != soll {
			t.Error(id)
		}
	}
}

// Ausprobierte Zugangsdaten landen weder im Dienst noch auf der Platte.
func TestMit(t *testing.T) {
	t.Parallel()
	d, err := Oeffne(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if x := d.Mit(" probe "); x.lies() != "probe" || d.HatSchluessel() {
		t.Error("Schlüssel vermischt")
	}
	if _, err := os.Stat(d.datei); !os.IsNotExist(err) {
		t.Error("Schlüssel gespeichert")
	}
}

type umleitung struct{ ziel string }

func (u umleitung) RoundTrip(r *http.Request) (*http.Response, error) {
	n, err := http.NewRequestWithContext(r.Context(), r.Method, u.ziel+r.URL.Path, r.Body)
	if err != nil {
		return nil, err
	}
	n.Header = r.Header
	return http.DefaultTransport.RoundTrip(n)
}
