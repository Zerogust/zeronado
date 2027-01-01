// Package ki fragt den wahlweise angebundenen KI-Dienst. Sie steht neben dem
// DNS-Weg: Fällt sie aus, merkt das kein Gerät. Ändern kann sie nichts, sie
// liefert nur Text.
package ki

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"dnsblocker/internal/einstellungen"
)

// Fehler ist für die Anzeige gedacht.
type Fehler string

func (f Fehler) Error() string { return string(f) }

// Dienst hält den Schlüssel. Nach außen gibt er ihn nie heraus.
type Dienst struct {
	// AnthropicAdresse ist nur für Tests gesetzt.
	AnthropicAdresse string

	datei      string
	mu         sync.Mutex
	schluessel string
	client     *http.Client
}

func Oeffne(ordner string) (*Dienst, error) {
	d := &Dienst{datei: filepath.Join(ordner, "ki-schluessel"), client: &http.Client{
		Timeout: 110 * time.Second,
		// Eine Weiterleitung könnte den Schlüssel zu einem fremden Server tragen.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	roh, err := os.ReadFile(d.datei)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	d.schluessel = string(roh)
	return d, nil
}

// FuerVerbund gibt den Schlüssel heraus, damit ihn der Nebenserver bekommt.
// Er gehört nur in den verschlüsselten Abgleich, nie in eine Antwort, eine
// Sicherung oder das Protokoll.
func (d *Dienst) FuerVerbund() string { return d.lies() }

// HatSchluessel meldet, ob ein Schlüssel hinterlegt ist.
func (d *Dienst) HatSchluessel() bool { return d.lies() != "" }

func (d *Dienst) lies() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.schluessel
}

// SetzeSchluessel ersetzt den Schlüssel, leer entfernt ihn.
func (d *Dienst) SetzeSchluessel(s string) error {
	s = strings.TrimSpace(s)
	if len(s) > 1000 || strings.ContainsAny(s, "\r\n") {
		return Fehler("Der Schlüssel ist ungültig.")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if s == "" {
		if err := os.Remove(d.datei); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else if err := os.WriteFile(d.datei, []byte(s), 0o600); err != nil {
		return err
	}
	d.schluessel = s
	return nil
}

func (d *Dienst) anthropic() (anthropic.Client, error) {
	s := d.lies()
	if s == "" {
		return anthropic.Client{}, Fehler("Es ist noch kein API-Schlüssel hinterlegt.")
	}
	o := []option.RequestOption{option.WithAPIKey(s), option.WithMaxRetries(1), option.WithHTTPClient(d.client)}
	if d.AnthropicAdresse != "" {
		o = append(o, option.WithBaseURL(d.AnthropicAdresse))
	}
	return anthropic.NewClient(o...), nil
}

// Frage schickt eine einzelne Frage und liefert den Antworttext.
func (d *Dienst) Frage(ctx context.Context, k einstellungen.KI, system, frage string) (string, error) {
	return d.frage(ctx, k, system, frage, false)
}

// FrageJSON ist wie Frage, bittet den Dienst aber um reines JSON, wenn er das
// kann. Verlassen darf sich darauf niemand.
func (d *Dienst) FrageJSON(ctx context.Context, k einstellungen.KI, system, frage string) (string, error) {
	return d.frage(ctx, k, system, frage, true)
}

func (d *Dienst) frage(ctx context.Context, k einstellungen.KI, system, frage string, alsJSON bool) (string, error) {
	if k.Art == einstellungen.KIOpenAI {
		return d.frageOpenAI(ctx, k, system, frage, alsJSON)
	}
	c, err := d.anthropic()
	if err != nil {
		return "", err
	}
	p := anthropic.BetaMessageNewParams{
		Model:     k.Modell,
		MaxTokens: 16000,
		System:    []anthropic.BetaTextBlockParam{{Text: system}},
		Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(frage))},
	}
	hat := func(anfang ...string) bool {
		return slices.ContainsFunc(anfang, func(a string) bool { return strings.HasPrefix(k.Modell, a) })
	}
	if hat("claude-opus-5", "claude-sonnet-5", "claude-haiku-5", "claude-fable-5") {
		p.OutputConfig = anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortLow}
	}
	// Lehnt das Modell aus Vorsicht ab, antwortet ersatzweise ein anderes.
	if hat("claude-opus-5", "claude-sonnet-5-5", "claude-sonnet-5-6", "claude-fable-5-1", "claude-fable-5-2") {
		p.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
		p.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
	}
	a, err := c.Beta.Messages.New(ctx, p)
	if err != nil {
		return "", deute(err)
	}
	switch a.StopReason {
	case anthropic.BetaStopReasonRefusal:
		return "", Fehler("Die KI hat diese Frage abgelehnt.")
	case anthropic.BetaStopReasonMaxTokens:
		return "", Fehler("Die Antwort der KI war zu lang und kam unvollständig an.")
	}
	var b strings.Builder
	for _, x := range a.Content {
		if t, ok := x.AsAny().(anthropic.BetaTextBlock); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String(), nil
}

func deute(err error) error {
	var a *anthropic.Error
	if errors.As(err, &a) {
		return status(a.StatusCode)
	}
	return Fehler("Die KI ist gerade nicht erreichbar.")
}

func status(n int) error {
	switch {
	case n == 401 || n == 403:
		return Fehler("Der KI-Dienst nimmt den Schlüssel nicht an.")
	case n == 404:
		return errUnbekannt
	case n == 402:
		return Fehler("Beim KI-Dienst ist kein Guthaben mehr.")
	case n == 429:
		return Fehler("Der KI-Dienst nimmt gerade keine weiteren Fragen an. Versuche es später noch einmal.")
	case n == 400 || n == 422:
		return errAngaben
	}
	return Fehler(fmt.Sprintf("Der KI-Dienst meldet einen Fehler (%d).", n))
}

// maxAntwort begrenzt, was eine Antwort kosten kann. Denkende Modelle brauchen
// davon einen Teil für sich.
const maxAntwort = 12000

func (d *Dienst) frageOpenAI(ctx context.Context, k einstellungen.KI, system, frage string, alsJSON bool) (string, error) {
	type nachricht struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	type antwort struct {
		Choices []struct {
			Message nachricht `json:"message"`
			Ende    string    `json:"finish_reason"`
			Error   *struct{} `json:"error"`
		} `json:"choices"`
		Error *struct {
			Code any `json:"code"`
		} `json:"error"`
	}
	p := map[string]any{"model": k.Modell, "stream": false, "messages": []nachricht{{"system", system}, {"user", frage}}}
	an := k.Anbieter()
	if an.ID == "openrouter" {
		// Ohne diese Angabe darf OpenRouter auch Anbieter nehmen, die mit den
		// Fragen trainieren.
		w := map[string]any{"data_collection": "deny"}
		if !k.SpeicherungErlaubt {
			w["zdr"] = true
		}
		p["provider"] = w
	}
	kuerzbar := false
	if an.Laenge != "" {
		p[an.Laenge], kuerzbar = maxAntwort, true
	}
	if alsJSON && an.JSON {
		p["response_format"], kuerzbar = map[string]string{"type": "json_object"}, true
	}
	var a antwort
	err := d.openAI(ctx, k, http.MethodPost, "/chat/completions", p, &a)
	if kuerzbar && errors.Is(err, errAngaben) {
		// Einzelne Modelle kennen diese Angaben nicht.
		delete(p, an.Laenge)
		delete(p, "response_format")
		a = antwort{}
		err = d.openAI(ctx, k, http.MethodPost, "/chat/completions", p, &a)
	}
	if an.ID == "openrouter" && errors.Is(err, errUnbekannt) {
		return "", errVorgaben
	}
	if err != nil {
		return "", err
	}
	// OpenRouter meldet manche Fehler erst in einer Antwort mit Status 200.
	if a.Error != nil {
		if n, ok := a.Error.Code.(float64); ok {
			if n == 404 && an.ID == "openrouter" {
				return "", errVorgaben
			}
			return "", status(int(n))
		}
		return "", Fehler("Der KI-Dienst meldet einen Fehler.")
	}
	if len(a.Choices) == 0 || a.Choices[0].Error != nil {
		return "", Fehler("Die KI hat nichts geantwortet.")
	}
	c := a.Choices[0]
	switch {
	case c.Ende == "length":
		return "", Fehler("Die Antwort der KI war zu lang und kam unvollständig an. Wähle ein anderes Modell oder frage kürzer.")
	case c.Ende == "content_filter":
		return "", Fehler("Die KI hat diese Frage abgelehnt.")
	case strings.TrimSpace(c.Message.Content) == "":
		return "", Fehler("Die KI hat nichts geantwortet.")
	}
	return c.Message.Content, nil
}

const (
	errUnbekannt = Fehler("Das gewählte Modell oder die Adresse gibt es beim KI-Dienst nicht.")
	errVorgaben  = Fehler("Für dieses Modell hat OpenRouter gerade keinen Anbieter, der zu deinen Datenschutzvorgaben passt. Wähle ein anderes Modell.")
)

// errAngaben heißt: Der Dienst versteht die Frage nicht (400 oder 422).
var errAngaben = Fehler("Der KI-Dienst hat die Frage abgelehnt. Prüfe Modell und Guthaben.")

func (d *Dienst) openAI(ctx context.Context, k einstellungen.KI, methode, weg string, frage, ziel any) error {
	if k.Adresse == "" {
		return Fehler("Es fehlt noch die Adresse des KI-Dienstes.")
	}
	var body io.Reader
	if frage != nil {
		roh, err := json.Marshal(frage)
		if err != nil {
			return err
		}
		body = bytes.NewReader(roh)
	}
	r, err := http.NewRequestWithContext(ctx, methode, strings.TrimRight(k.Adresse, "/")+weg, body)
	if err != nil {
		return Fehler("Die Adresse des KI-Dienstes ist ungültig.")
	}
	r.Header.Set("Content-Type", "application/json")
	if s := d.lies(); s != "" {
		r.Header.Set("Authorization", "Bearer "+s)
	}
	a, err := d.client.Do(r)
	if err != nil {
		return Fehler("Die KI ist unter dieser Adresse nicht erreichbar.")
	}
	defer a.Body.Close()
	if a.StatusCode != http.StatusOK {
		return status(a.StatusCode)
	}
	// Die Modellliste von OpenRouter allein hat über ein Megabyte.
	if err := json.NewDecoder(io.LimitReader(a.Body, 16<<20)).Decode(ziel); err != nil {
		return Fehler("Unter dieser Adresse antwortet kein passender KI-Dienst.")
	}
	return nil
}
