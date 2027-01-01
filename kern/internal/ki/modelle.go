package ki

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"dnsblocker/internal/einstellungen"
)

// Modell ist ein Angebot des Dienstes. Preise sind Dollar je Million Token.
// Was der Dienst nicht nennt, bleibt leer.
type Modell struct {
	ID      string  `json:"id"`
	Name    string  `json:"name,omitempty"`
	Von     string  `json:"von,omitempty"` // Hersteller
	Kontext int     `json:"kontext,omitempty"`
	Preis   bool    `json:"preis"` // Ein und Aus sind bekannt
	Ein     float64 `json:"ein"`
	Aus     float64 `json:"aus"`
	Seit    int64   `json:"seit,omitempty"` // Unixzeit der Veröffentlichung
	Bis     string  `json:"bis,omitempty"`  // Tag, an dem es abgeschaltet wird
	Rang    int     `json:"rang,omitempty"` // 1 ist das meistbenutzte
	Klug    int     `json:"klug,omitempty"` // Punkte im Vergleich von Artificial Analysis
	// JSON heißt: Es hält die Form ein, die Vorschläge und Listenpflege brauchen.
	JSON bool `json:"json,omitempty"`
	// OhneSpeicherung heißt: Mindestens ein Anbieter hebt die Fragen nicht auf.
	OhneSpeicherung bool `json:"ohne_speicherung,omitempty"`
}

// kleinsterKontext: Frage und Antwort müssen zusammen hineinpassen.
const kleinsterKontext = 16000

// Mit liefert einen Dienst, der nur im Speicher lebt. Damit lassen sich
// Zugangsdaten ausprobieren, bevor sie gespeichert werden.
func (d *Dienst) Mit(schluessel string) *Dienst {
	return &Dienst{AnthropicAdresse: d.AnthropicAdresse, client: d.client, schluessel: strings.TrimSpace(schluessel)}
}

// Modelle fragt den Dienst, welche Modelle zur Wahl stehen. Was keine
// Textfragen beantwortet, fehlt.
func (d *Dienst) Modelle(ctx context.Context, k einstellungen.KI) ([]Modell, error) {
	switch {
	case k.Art != einstellungen.KIOpenAI:
		return d.modelleAnthropic(ctx)
	case k.Anbieter().ID == "openrouter":
		return d.modelleOpenRouter(ctx, k)
	}
	var a struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Seit int64  `json:"created"`
		} `json:"data"`
	}
	if err := d.openAI(ctx, k, http.MethodGet, "/models", nil, &a); err != nil {
		return nil, err
	}
	aus := []Modell{}
	for _, m := range a.Data {
		// Gemini stellt "models/" voran, beim Fragen gilt beides.
		if id := strings.TrimPrefix(m.ID, "models/"); id != "" && !andereArt(id) {
			aus = append(aus, Modell{ID: id, Name: m.Name, Seit: m.Seit})
		}
	}
	slices.SortFunc(aus, func(a, b Modell) int { return cmp.Or(cmp.Compare(b.Seit, a.Seit), strings.Compare(a.ID, b.ID)) })
	return slices.CompactFunc(aus, func(a, b Modell) bool { return a.ID == b.ID }), nil
}

// andereArt erkennt am Namen Modelle für Bilder, Sprache und Suche. Die
// meisten Dienste sagen es nicht anders.
func andereArt(id string) bool {
	id = strings.ToLower(id)
	return slices.ContainsFunc([]string{"embed", "whisper", "tts", "dall-e", "image", "imagen", "veo-", "sora", "lyria", "audio", "realtime", "transcribe", "speech", "moderation", "rerank", "ocr"},
		func(w string) bool { return strings.Contains(id, w) })
}

func (d *Dienst) modelleAnthropic(ctx context.Context) ([]Modell, error) {
	c, err := d.anthropic()
	if err != nil {
		return nil, err
	}
	s, err := c.Models.List(ctx, anthropic.ModelListParams{})
	if err != nil {
		return nil, deute(err)
	}
	aus := []Modell{}
	for _, m := range s.Data {
		aus = append(aus, Modell{ID: m.ID, Name: m.DisplayName, Seit: m.CreatedAt.Unix(), JSON: true})
	}
	return aus, nil
}

// modelleOpenRouter nutzt die Angaben, die nur OpenRouter macht. Beide Listen
// sind öffentlich.
func (d *Dienst) modelleOpenRouter(ctx context.Context, k einstellungen.KI) ([]Modell, error) {
	var a struct {
		Data []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Kontext int    `json:"context_length"`
			Seit    int64  `json:"created"`
			Preis   struct {
				Ein string `json:"prompt"`
				Aus string `json:"completion"`
			} `json:"pricing"`
			Aufbau struct {
				Aus []string `json:"output_modalities"`
			} `json:"architecture"`
			Kann   []string `json:"supported_parameters"`
			Wege   []string `json:"endpoints"`
			Bis    string   `json:"expiration_date"`
			Proben struct {
				AA struct {
					Klug float64 `json:"intelligence_index"`
				} `json:"artificial_analysis"`
			} `json:"benchmarks"`
		} `json:"data"`
	}
	var z struct {
		Data []struct {
			ID string `json:"model_id"`
		} `json:"data"`
	}
	var w sync.WaitGroup
	var errZ error
	w.Go(func() {
		errZ = d.openAI(ctx, k, http.MethodGet, "/endpoints/zdr", nil, &z)
	})
	err := d.openAI(ctx, k, http.MethodGet, "/models?sort=most-popular&limit=1000", nil, &a)
	w.Wait()
	// Ohne die zweite Liste sähe es aus, als speicherte jeder Anbieter.
	if err = cmp.Or(err, errZ); err != nil {
		return nil, err
	}
	ohne := map[string]bool{}
	for _, x := range z.Data {
		ohne[x.ID] = true
	}
	aus := []Modell{}
	for i, m := range a.Data {
		// Manche nehmen nur Sammelaufträge an, die Stunden dauern dürfen.
		if len(m.Wege) > 0 && !slices.Contains(m.Wege, "/api/v1/chat/completions") {
			continue
		}
		// Weichen wählen bei jeder Frage selbst ein Modell, manche nur für
		// Programmcode. Nur die allgemeine ist hier brauchbar.
		if m.ID == "" || strings.HasPrefix(m.ID, "openrouter/") && m.ID != "openrouter/auto" ||
			slices.ContainsFunc(m.Aufbau.Aus, func(s string) bool { return s != "text" }) || m.Kontext > 0 && m.Kontext < kleinsterKontext {
			continue
		}
		x := Modell{ID: m.ID, Name: m.Name, Kontext: m.Kontext, Seit: m.Seit, Bis: m.Bis, Rang: i + 1, Klug: int(math.Round(m.Proben.AA.Klug)),
			JSON: slices.Contains(m.Kann, "response_format"), OhneSpeicherung: ohne[m.ID]}
		if von, name, ok := strings.Cut(m.Name, ": "); ok {
			x.Von, x.Name = von, strings.TrimSpace(strings.TrimSuffix(name, "(free)"))
		}
		// Dollar je Token, -1 heißt: wechselt.
		ein, err1 := strconv.ParseFloat(m.Preis.Ein, 64)
		raus, err2 := strconv.ParseFloat(m.Preis.Aus, 64)
		if x.Preis = err1 == nil && err2 == nil && ein >= 0 && raus >= 0; x.Preis {
			x.Ein, x.Aus = ein*1e6, raus*1e6
		}
		aus = append(aus, x)
	}
	return aus, nil
}
