package einstellungen

import (
	"net/url"
	"strings"
	"time"
)

// KIDaten sind die Angaben, die sich bei Fragen an die KI einzeln weglassen
// lassen.
var KIDaten = []string{"geraete", "gruppen", "netze", "regeln", "uhrzeit", "grund"}

// KIAnbieter beschreibt einen Dienst, der sich ohne Nachschlagen anbinden
// lässt. Stand der Angaben: Dezember 2026, geprüft in den Unterlagen der
// Anbieter.
type KIAnbieter struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Adresse string `json:"adresse"`
	Text    string `json:"text"`
	// Daten sagt, was der Anbieter mit den Fragen macht.
	Daten string `json:"daten"`
	// Konto ist die Seite, auf der es den Schlüssel gibt.
	Konto string `json:"konto,omitempty"`
	Lokal bool   `json:"lokal,omitempty"`
	// Laenge ist der Name des Feldes für die Höchstlänge der Antwort, leer
	// heißt: weglassen.
	Laenge string `json:"-"`
	// JSON heißt: response_format json_object ist belegt.
	JSON bool `json:"-"`
}

// KIKatalog in der Reihenfolge der Oberfläche.
var KIKatalog = []KIAnbieter{
	{ID: KIAnthropic, Name: "Claude von Anthropic", Text: "Direkt beim Hersteller.", Daten: "Anthropic speichert Anfragen an Claude Opus 5.6 für 30 Tage.", Konto: "https://platform.claude.com"},
	{ID: "openrouter", Name: "OpenRouter", Adresse: "https://openrouter.ai/api/v1", Text: "Ein Schlüssel für mehrere hundert Modelle vieler Anbieter, auch kostenlose.", Daten: "Es werden nur Anbieter benutzt, die mit deinen Fragen nicht trainieren.", Konto: "https://openrouter.ai/settings/keys", Laenge: "max_tokens", JSON: true},
	{ID: "openai", Name: "OpenAI", Adresse: "https://api.openai.com/v1", Text: "Die Modelle hinter ChatGPT.", Daten: "Über diesen Weg trainiert OpenAI nach eigenen Angaben nicht mit deinen Fragen.", Konto: "https://platform.openai.com/api-keys", Laenge: "max_completion_tokens", JSON: true},
	{ID: "gemini", Name: "Google Gemini", Adresse: "https://generativelanguage.googleapis.com/v1beta/openai", Text: "Mit kostenlosem Kontingent.", Daten: "Google trainiert im kostenlosen Tarif mit Fragen, für Nutzer in der EU nach eigenen Angaben nicht.", Konto: "https://aistudio.google.com/apikey"},
	{ID: "mistral", Name: "Mistral", Adresse: "https://api.mistral.ai/v1", Text: "Anbieter aus Frankreich.", Daten: "Speichert in der EU. Im kostenlosen Tarif trainiert Mistral mit Fragen, das lässt sich dort abschalten.", Konto: "https://console.mistral.ai", Laenge: "max_tokens", JSON: true},
	{ID: "groq", Name: "Groq", Adresse: "https://api.groq.com/openai/v1", Text: "Offene Modelle, sehr schnelle Antworten.", Daten: "Trainiert nach eigenen Angaben nicht mit deinen Fragen, speichert in den USA.", Konto: "https://console.groq.com/keys", Laenge: "max_completion_tokens", JSON: true},
	{ID: "deepseek", Name: "DeepSeek", Adresse: "https://api.deepseek.com", Text: "Günstiger Anbieter aus China.", Daten: "Speichert in China. Laut Datenschutzerklärung können Fragen ins Training eingehen.", Konto: "https://platform.deepseek.com", Laenge: "max_tokens", JSON: true},
	{ID: "xai", Name: "xAI Grok", Adresse: "https://api.grok.com/v1", Text: "Die Modelle hinter Grok.", Daten: "Speichert Fragen nach eigenen Angaben 30 Tage und trainiert nicht damit.", Konto: "https://console.x.ai", Laenge: "max_completion_tokens"},
	{ID: "ollama", Name: "Ollama im eigenen Netz", Adresse: "http://192.168.1.10:11434/v1", Text: "Läuft auf deinem eigenen Rechner. Stelle dort eine Kontextlänge von mindestens 16.000 ein, sonst wird die Frage abgeschnitten.", Daten: "Es verlässt nichts dein Netz, solange du kein Cloud-Modell wählst.", Lokal: true, Laenge: "max_tokens", JSON: true},
	{ID: "lmstudio", Name: "LM Studio im eigenen Netz", Adresse: "http://192.168.1.10:1234/v1", Text: "Läuft auf deinem eigenen Rechner.", Daten: "Es verlässt nichts dein Netz.", Lokal: true, Laenge: "max_tokens"},
	{ID: "eigen", Name: "Anderer Dienst", Text: "Alles, was mit der Schnittstelle von OpenAI arbeitet.", Daten: "Was der Dienst mit deinen Fragen macht, steht in seinen Bedingungen."},
}

// Anbieter erkennt den Dienst an seiner Adresse.
func (k *KI) Anbieter() KIAnbieter {
	if k.Art == KIAnthropic {
		return KIKatalog[0]
	}
	u, err := url.Parse(k.Adresse)
	letzter := KIKatalog[len(KIKatalog)-1]
	if err != nil {
		return letzter
	}
	for _, a := range KIKatalog[1 : len(KIKatalog)-1] {
		v, _ := url.Parse(a.Adresse)
		if a.Lokal && u.Port() == v.Port() || !a.Lokal && strings.EqualFold(u.Hostname(), v.Hostname()) || a.ID == "xai" && u.Hostname() == "api.x.ai" {
			return a
		}
	}
	return letzter
}

// Pflege heißt: Die KI prüft einmal am Tag, welche Domains auf die Sperrliste
// gehören oder von ihr herunter.
type Pflege struct {
	// Modus: aus, vorschlag oder auto. Auch auto sperrt nur, was zusätzlich auf
	// einer strengen, von Menschen gepflegten Liste steht, und gibt nie frei.
	Modus string `json:"modus"`
	// JeTag begrenzt, wie viele Domains auto an einem Tag sperrt.
	JeTag int `json:"je_tag"`
	// Eintraege sind die Domains, die so auf die Liste kamen.
	Eintraege []KIEintrag `json:"eintraege"`
}

// KIEintrag ist eine von der KI vorgeschlagene Sperre.
type KIEintrag struct {
	Domain string    `json:"domain"`
	Grund  string    `json:"grund"`
	Seit   time.Time `json:"seit"`
	Auto   bool      `json:"auto"` // ohne Bestätigung gesperrt
}

// Betriebsarten der Listenpflege.
const (
	PflegeAus       = "aus"
	PflegeVorschlag = "vorschlag"
	PflegeAuto      = "auto"
	MaxKIEintraege  = 2000
)

func (p *Pflege) pruefe(add func(string, ...any)) {
	if p.Modus != PflegeAus && p.Modus != PflegeVorschlag && p.Modus != PflegeAuto {
		add("Listenpflege: Die Betriebsart %q gibt es nicht", p.Modus)
	}
	if p.JeTag < 1 || p.JeTag > 100 {
		add("Listenpflege: Zwischen 1 und 100 Domains am Tag sind möglich")
	}
	if len(p.Eintraege) > MaxKIEintraege {
		add("Listenpflege: Höchstens %d Domains sind möglich", MaxKIEintraege)
	}
	for _, x := range p.Eintraege {
		if Domain(x.Domain) == "" || len(x.Grund) > 300 {
			add("Listenpflege: Der Eintrag %q ist ungültig", x.Domain)
		}
	}
}
