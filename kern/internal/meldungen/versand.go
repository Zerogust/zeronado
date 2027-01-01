package meldungen

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"dnsblocker/internal/meldungen/vorgaben"
)

const (
	maxAusgang  = 100 // je Weg
	maxStunde   = 30  // Nachrichten je Weg und Stunde
	buendelAb   = 4   // so viele auf einmal werden eine Nachricht
	verfaellt   = 24 * time.Hour
	sendeGrenze = 30 * time.Second
)

// warten liegt zwischen den Versuchen. Danach wird die Nachricht verworfen.
var warten = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 4 * time.Hour}

// wartenKind ist kürzer, eine Vorwarnung nützt nur vor der Sperre.
var wartenKind = []time.Duration{15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute}

func pausen(weg string) []time.Duration {
	if strings.HasPrefix(weg, vorgaben.Kind) {
		return wartenKind
	}
	return warten
}

// Nachricht ist, was am Ende verschickt wird. HTML darf fehlen.
type Nachricht struct {
	Titel string `json:"titel"`
	Text  string `json:"text"`
	HTML  string `json:"html,omitempty"`
}

// sendung wartet auf einem Weg. Den Wortlaut bekommt sie erst beim Senden,
// damit immer die aktuellen Einstellungen gelten.
type sendung struct {
	Weg      string     `json:"weg"`
	Ereignis *Ereignis  `json:"ereignis,omitempty"`
	Weitere  int        `json:"weitere,omitempty"`
	Bericht  *Nachricht `json:"bericht,omitempty"`
	Warnung  *warnung   `json:"warnung,omitempty"`
	Zeit     time.Time  `json:"zeit"`
	Ab       time.Time  `json:"ab"`
	Versuche int        `json:"versuche,omitempty"`
}

type wegstand struct {
	fehler       string
	fehlerZeit   time.Time
	erfolg       time.Time
	sperre       time.Time   // vorher kein neuer Versuch
	letzteStunde []time.Time // Zeitpunkte der jüngsten Nachrichten
}

// Weg zeigt, wie es um einen Versandweg steht.
type Weg struct {
	An         bool      `json:"an"`
	Hinterlegt bool      `json:"hinterlegt"`
	Fehler     string    `json:"fehler"`
	FehlerZeit time.Time `json:"fehler_zeit,omitzero"`
	Erfolg     time.Time `json:"erfolg,omitzero"`
	Wartend    int       `json:"wartend"`
}

func wegAn(e *vorgaben.Einstellungen, weg string) bool {
	switch weg {
	case vorgaben.Ntfy:
		return e.Ntfy.An
	case vorgaben.Webhook:
		return e.Webhook.An
	case vorgaben.Mail:
		return e.Mail.An
	}
	r, da := e.Vorwarnung.Finde(weg)
	return da && r.An && e.Vorwarnung.An
}

// alleWege nennt die Wege für die Eltern und die für Kinder.
func alleWege(e *vorgaben.Einstellungen) []string {
	aus := slices.Clone(vorgaben.Wege)
	for _, r := range e.Vorwarnung.Empfaenger {
		aus = append(aus, vorgaben.Kind+r.ID)
	}
	return aus
}

// weg liefert den Stand eines Weges. mu ist gehalten.
func (d *Dienst) weg(name string) *wegstand {
	w := d.wege[name]
	if w == nil {
		w = new(wegstand)
		d.wege[name] = w
	}
	return w
}

// raeumeAuf vergisst, was zu entfernten Empfängern gehört.
func (d *Dienst) raeumeAuf() {
	da := alleWege(d.einst())
	fehlt := func(w string) bool { return !slices.Contains(da, w) }
	d.mu.Lock()
	n := len(d.s.Ausgang)
	d.s.Ausgang = slices.DeleteFunc(d.s.Ausgang, func(s *sendung) bool { return fehlt(s.Weg) })
	d.dreckig = d.dreckig || len(d.s.Ausgang) != n
	maps.DeleteFunc(d.wege, func(w string, _ *wegstand) bool { return fehlt(w) })
	d.mu.Unlock()
	if err := d.geheim.entferne(fehlt); err != nil {
		log.Printf("Geheimnisse der Meldungen: %v", err)
	}
}

// Wege liefert den Stand aller Versandwege, die für Kinder unter
// vorgaben.Kind und der Kennung des Empfängers.
func (d *Dienst) Wege() map[string]Weg {
	e := d.einst()
	d.mu.Lock()
	defer d.mu.Unlock()
	aus := map[string]Weg{}
	for _, w := range alleWege(e) {
		s := d.weg(w)
		x := Weg{An: wegAn(e, w), Hinterlegt: d.geheim.hat(w), Fehler: s.fehler, FehlerZeit: s.fehlerZeit, Erfolg: s.erfolg}
		for _, y := range d.s.Ausgang {
			if y.Weg == w {
				x.Wartend++
			}
		}
		aus[w] = x
	}
	return aus
}

// reiheEin stellt eine Sendung für alle eingeschalteten Wege der Eltern
// bereit. Kinder bekommen nur, was warne einreiht. mu ist gehalten.
func (d *Dienst) reiheEin(s *sendung) {
	e := d.einst()
	for _, w := range vorgaben.Wege {
		if !wegAn(e, w) {
			continue
		}
		x := *s
		x.Weg = w
		d.s.Ausgang = append(d.s.Ausgang, &x)
		n := 0
		for _, y := range d.s.Ausgang {
			if y.Weg == w {
				n++
			}
		}
		if n > maxAusgang {
			i := slices.IndexFunc(d.s.Ausgang, func(y *sendung) bool { return y.Weg == w })
			d.s.Ausgang = slices.Delete(d.s.Ausgang, i, i+1)
		}
	}
	d.dreckig = true
}

// hole sucht heraus, was auf einem Weg jetzt hinausgehen darf. Was zusammen
// verschickt wird, steht in einer Gruppe.
func (d *Dienst) hole(e *vorgaben.Einstellungen, weg string, jetzt time.Time) [][]*sendung {
	d.mu.Lock()
	defer d.mu.Unlock()
	vorher := len(d.s.Ausgang)
	d.s.Ausgang = slices.DeleteFunc(d.s.Ausgang, func(s *sendung) bool {
		return s.Weg == weg && (!wegAn(e, weg) || jetzt.Sub(s.Zeit) > verfaellt || s.Warnung != nil && !jetzt.Before(s.Warnung.Bis) || s.Ereignis != nil && slices.Contains(e.Aus, s.Ereignis.Art))
	})
	d.dreckig = d.dreckig || len(d.s.Ausgang) != vorher
	w := d.weg(weg)
	w.letzteStunde = slices.DeleteFunc(w.letzteStunde, func(t time.Time) bool { return jetzt.Sub(t) >= time.Hour })
	if jetzt.Before(w.sperre) {
		return nil
	}
	var aus [][]*sendung
	var l []*sendung
	for _, s := range d.s.Ausgang {
		switch {
		case s.Weg != weg || jetzt.Before(s.Ab):
		case s.Ereignis == nil:
			aus = append(aus, []*sendung{s})
		case !e.Ruhe.Gilt(jetzt):
			l = append(l, s)
		}
	}
	// Ein Programm am Webhook will jedes Ereignis einzeln.
	if len(l) >= buendelAb && weg != vorgaben.Webhook {
		aus = append(aus, l)
	} else {
		for _, s := range l {
			aus = append(aus, []*sendung{s})
		}
	}
	return aus[:min(len(aus), max(0, maxStunde-len(w.letzteStunde)))]
}

// sende bedient alle Wege zugleich, damit ein hängender keinen anderen aufhält.
func (d *Dienst) sende(ctx context.Context) {
	e, jetzt := d.einst(), d.Jetzt()
	var fertig sync.WaitGroup
	for _, weg := range alleWege(e) {
		l := d.hole(e, weg, jetzt)
		if len(l) == 0 {
			continue
		}
		fertig.Go(func() {
			for _, g := range l {
				err := d.schicke(ctx, e, weg, g, jetzt)
				if ctx.Err() != nil {
					return // beim Beenden abgebrochen, bleibt liegen
				}
				if !d.verbuche(weg, g, err, jetzt) {
					return
				}
			}
		})
	}
	fertig.Wait()
}

// verbuche hält das Ergebnis fest. Falsch heißt: Der Weg ist gerade gestört,
// weitere Nachrichten würden auch scheitern.
func (d *Dienst) verbuche(weg string, g []*sendung, err error, jetzt time.Time) bool {
	var s spaeter
	nochmal := errors.As(err, &s)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.dreckig = true
	w, p := d.weg(weg), pausen(weg)
	w.merke(err, jetzt)
	if nochmal {
		w.sperre = jetzt.Add(p[0])
	}
	d.s.Ausgang = slices.DeleteFunc(d.s.Ausgang, func(x *sendung) bool {
		if !slices.Contains(g, x) {
			return false
		}
		if !nochmal || x.Versuche >= len(p) {
			return true
		}
		x.Ab = jetzt.Add(p[x.Versuche])
		x.Versuche++
		return false
	})
	if err != nil {
		log.Printf("Meldung über %s: %v", weg, err)
	}
	return !nochmal
}

func (w *wegstand) merke(err error, jetzt time.Time) {
	if err == nil {
		w.fehler, w.fehlerZeit, w.erfolg = "", time.Time{}, jetzt
		w.letzteStunde = append(w.letzteStunde, jetzt)
		return
	}
	w.fehler, w.fehlerZeit = err.Error(), jetzt
}

// Teste schickt sofort eine Testnachricht, auch in der Ruhezeit und auch über
// einen noch ausgeschalteten Weg.
func (d *Dienst) Teste(ctx context.Context, weg string) error {
	e, jetzt := d.einst(), d.Jetzt()
	if !slices.Contains(alleWege(e), weg) {
		return Fehler("Diesen Versandweg gibt es nicht.")
	}
	err := d.schicke(ctx, e, weg, []*sendung{{Bericht: &Nachricht{Titel: "Testnachricht", Text: "Der Versand von Zeronado funktioniert."}}}, jetzt)
	d.mu.Lock()
	d.weg(weg).merke(err, jetzt)
	if err == nil {
		d.weg(weg).sperre = time.Time{}
	}
	d.mu.Unlock()
	if err == nil {
		return nil
	}
	return Fehler(err.Error())
}

// domains findet alles, was wie eine Domain aussieht, auch in frei
// geschriebenen Bitten.
var domains = regexp.MustCompile(`(?i)(?:[\p{L}\p{N}_-]+\.)+\p{L}[\p{L}\p{N}-]+`)

// text baut den Wortlaut für draußen.
func (s *sendung) text(e *vorgaben.Einstellungen, jetzt time.Time) Nachricht {
	x := s.Ereignis
	n := Nachricht{Titel: x.Titel, Text: x.Text}
	if e.MitDomains {
		if x.Domain != "" && !strings.Contains(n.Text, x.Domain) {
			n.Text += "\nDomain: " + x.Domain
		}
	} else if x.Art == vorgaben.Umgehung || x.Art == vorgaben.Wunsch || x.Art == vorgaben.Zeit {
		n.Titel = domains.ReplaceAllString(n.Titel, "[Domain]")
		n.Text = domains.ReplaceAllString(n.Text, "[Domain]")
	}
	if s.Weitere > 0 {
		n.Text += fmt.Sprintf("\nDazu weitere Meldungen dieser Art: %d", s.Weitere)
	}
	if jetzt.Sub(x.Zeit) > 5*time.Minute {
		n.Text += "\nZeitpunkt: " + x.Zeit.Format("02.01. 15:04") + " Uhr"
	}
	n.Text = strings.TrimSpace(n.Text)
	if n.Text == "" {
		n.Text = n.Titel
	}
	return n
}

func buendle(g []*sendung, e *vorgaben.Einstellungen, jetzt time.Time) Nachricht {
	var b strings.Builder
	alle := 0
	for i, s := range g {
		alle += 1 + s.Weitere
		if i < 15 {
			x := s.text(e, s.Ereignis.Zeit)
			t, _, _ := strings.Cut(x.Text, "\n")
			fmt.Fprintf(&b, "%s Uhr: %s. %s\n", s.Ereignis.Zeit.Format("02.01. 15:04"), x.Titel, t)
		}
	}
	if len(g) > 15 {
		b.WriteString("Alle stehen in der Oberfläche.\n")
	}
	return Nachricht{Titel: fmt.Sprintf("%d Meldungen", alle), Text: strings.TrimSpace(b.String())}
}

func (d *Dienst) schicke(ctx context.Context, e *vorgaben.Einstellungen, weg string, g []*sendung, jetzt time.Time) error {
	ctx, stopp := context.WithTimeout(ctx, sendeGrenze)
	defer stopp()
	s := g[0]
	if r, da := e.Vorwarnung.Finde(weg); da {
		return d.anKind(ctx, r, s, jetzt)
	}
	var n Nachricht
	switch {
	case s.Bericht != nil:
		n = *s.Bericht
	case len(g) > 1:
		n = buendle(g, e, jetzt)
	default:
		n = s.text(e, jetzt)
	}
	switch weg {
	case vorgaben.Ntfy:
		wichtig := 3
		if x := s.Ereignis; x != nil && (x.Art == vorgaben.Umgehung || x.Art == vorgaben.Aufloesung || x.Art == vorgaben.Server) {
			wichtig = 4
		}
		return d.ntfy(ctx, weg, e.Ntfy.Adresse, e.Ntfy.Thema, wichtig, n)
	case vorgaben.Webhook:
		return d.webhook(ctx, e, s, n, jetzt)
	}
	return d.maile(ctx, e.Mail, n, jetzt)
}
