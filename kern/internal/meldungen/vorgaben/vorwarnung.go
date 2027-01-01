package vorgaben

import (
	"regexp"
	"slices"
	"strings"
)

// Kind steht vor der Kennung eines Empfängers, wo sonst ein Versandweg steht.
const Kind = "kind:"

// Vorwarnung sagt dem Kind Bescheid, bevor ein Zeitkonto sperrt.
type Vorwarnung struct {
	An bool `json:"an"`
	// Schwellen in Minuten vor der Sperre.
	Schwellen  []int        `json:"schwellen"`
	Empfaenger []Empfaenger `json:"empfaenger"`
}

// Empfaenger bekommt nur Vorwarnungen, nie die Meldungen der Eltern.
type Empfaenger struct {
	ID string `json:"id"`
	An bool   `json:"an"`
	// Fuer enthält "g:<Gruppe>" oder "d:<Gerät>".
	Fuer    []string `json:"fuer"`
	Weg     string   `json:"weg"` // ntfy oder webhook
	Adresse string   `json:"adresse"`
	Thema   string   `json:"thema"` // nur bei ntfy
}

// Finde sucht einen Empfänger über seinen Weg "kind:<Kennung>".
func (v *Vorwarnung) Finde(weg string) (Empfaenger, bool) {
	id, ok := strings.CutPrefix(weg, Kind)
	if i := slices.IndexFunc(v.Empfaenger, func(r Empfaenger) bool { return r.ID == id }); ok && i >= 0 {
		return v.Empfaenger[i], true
	}
	return Empfaenger{}, false
}

// Zu nennt die Empfänger für ein Gerät. Eigene gehen denen der Gruppe vor.
func (v *Vorwarnung) Zu(geraet, gruppe string) []Empfaenger {
	for _, ziel := range []string{"d:" + geraet, "g:" + gruppe} {
		var aus []Empfaenger
		for _, r := range v.Empfaenger {
			if r.An && len(ziel) > 2 && slices.Contains(r.Fuer, ziel) {
				aus = append(aus, r)
			}
		}
		if len(aus) > 0 {
			return aus
		}
	}
	return nil
}

// Ziele nennt alles, was auf Gruppen und Geräte verweist, zum Prüfen.
func (e *Einstellungen) Ziele() []string {
	aus := slices.Clone(e.Bericht.Ziele)
	for _, r := range e.Vorwarnung.Empfaenger {
		aus = append(aus, r.Fuer...)
	}
	return aus
}

// EntferneZiel streicht ein gelöschtes Gerät oder eine Gruppe. Empfänger, die
// dann für niemanden gelten, entfallen.
func (e *Einstellungen) EntferneZiel(ziel string) {
	ist := func(z string) bool { return z == ziel }
	e.Bericht.Ziele = slices.DeleteFunc(e.Bericht.Ziele, ist)
	l := e.Vorwarnung.Empfaenger
	for i := range l {
		l[i].Fuer = slices.DeleteFunc(l[i].Fuer, ist)
	}
	e.Vorwarnung.Empfaenger = slices.DeleteFunc(l, func(r Empfaenger) bool { return len(r.Fuer) == 0 })
}

var kennung = regexp.MustCompile(`^[-_A-Za-z0-9]{1,40}$`)

func (e *Einstellungen) pruefeVorwarnung(add func(string, ...any)) {
	v := &e.Vorwarnung
	if len(v.Schwellen) > 5 || v.An && len(v.Schwellen) == 0 {
		add("Vorwarnung: Nötig sind eine bis fünf Schwellen")
	}
	for i, s := range v.Schwellen {
		if s < 1 || s > 120 || slices.Contains(v.Schwellen[:i], s) {
			add("Vorwarnung: Die Schwelle %d ist doppelt oder liegt nicht zwischen 1 und 120 Minuten", s)
		}
	}
	if len(v.Empfaenger) > 50 {
		add("Vorwarnung: Mehr als 50 Empfänger sind nicht möglich")
	}
	ids := map[string]bool{}
	for _, r := range v.Empfaenger {
		wo := "Vorwarnung " + r.ID
		if !kennung.MatchString(r.ID) || ids[r.ID] {
			add("Vorwarnung: Kennung %q fehlt, ist ungültig oder kommt doppelt vor", r.ID)
		}
		ids[r.ID] = true
		if len(r.Fuer) == 0 {
			add("%s: Der Empfänger gilt für niemanden", wo)
		}
		for _, z := range r.Fuer {
			if art, id, _ := strings.Cut(z, ":"); art != "g" && art != "d" || id == "" {
				add("%s: %q ist weder ein Gerät noch eine Gruppe", wo, z)
			}
		}
		// Auf demselben Ziel bekäme das Kind alles mit, was für die Eltern ist.
		gleich := false
		switch r.Weg {
		case Ntfy:
			pruefeNtfy(wo, NtfyWeg{An: r.An, Adresse: r.Adresse, Thema: r.Thema}, add)
			a, err1 := Adresse(r.Adresse)
			b, err2 := Adresse(e.Ntfy.Adresse)
			gleich = err1 == nil && err2 == nil && r.Thema != "" && r.Thema == e.Ntfy.Thema && Herkunft(a) == Herkunft(b)
		case Webhook:
			pruefeWebhook(wo, WebhookWeg{An: r.An, Adresse: r.Adresse}, add)
			if r.Thema != "" {
				add("%s: Ein Webhook hat kein Thema", wo)
			}
			gleich = r.Adresse != "" && r.Adresse == e.Webhook.Adresse && !strings.Contains(r.Adresse, Platzhalter)
		default:
			add("%s: Den Weg %q gibt es hier nicht", wo, r.Weg)
		}
		if gleich {
			add("%s: Dorthin gehen schon die Meldungen für die Eltern. Nimm für das Kind ein eigenes Ziel", wo)
		}
	}
}
