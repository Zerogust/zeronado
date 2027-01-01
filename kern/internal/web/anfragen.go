package web

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"dnsblocker/internal/einstellungen"
)

// Wunsch ist eine offene Bitte: eine Domain für ein Gerät freizugeben oder,
// mit Art "zeit", mehr Zeit auf einem Zeitkonto.
type Wunsch struct {
	ID       string    `json:"id"`
	Benutzer string    `json:"benutzer"`
	Name     string    `json:"name"`
	Geraet   string    `json:"geraet"`
	Domain   string    `json:"domain"`
	Zeit     time.Time `json:"zeit"`
	Art      string    `json:"art"`
	Konto    string    `json:"konto"`
	Minuten  int       `json:"minuten"`
	Text     string    `json:"text"`
	// Neu heißt: Der Hauptserver kennt den Wunsch noch nicht.
	Neu bool `json:"neu,omitempty"`
}

func (w *Wunsch) gleich(x *Wunsch) bool {
	return w.ID == x.ID || w.Geraet == x.Geraet && w.Domain == x.Domain && w.Konto == x.Konto
}

// Anfragen hält alle offenen Wünsche.
type Anfragen struct {
	pfad string
	mu   sync.Mutex
	l    []Wunsch
}

const (
	maxWuensche = 20 // je Benutzer oder Gerät
	maxAlle     = 500
)

func OeffneAnfragen(ordner string) (*Anfragen, error) {
	a := &Anfragen{pfad: filepath.Join(ordner, "anfragen.json")}
	roh, err := os.ReadFile(a.pfad)
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return nil, err
	}
	return a, json.Unmarshal(roh, &a.l)
}

func (a *Anfragen) Alle() []Wunsch {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.l)
}

// setze sichert und übernimmt. mu ist gehalten.
func (a *Anfragen) setze(l []Wunsch) error {
	roh, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(a.pfad+".neu", roh, 0o600); err != nil {
		return err
	}
	if err := os.Rename(a.pfad+".neu", a.pfad); err != nil {
		return err
	}
	a.l = l
	return nil
}

func (a *Anfragen) Stelle(b Benutzer, w Wunsch) error {
	w.ID, w.Benutzer, w.Name, w.Zeit, w.Neu = einstellungen.NeueID(), b.ID, b.Name, time.Now(), true
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for i := range a.l {
		if a.l[i].gleich(&w) {
			return nil // schon gefragt
		}
		if a.l[i].Benutzer == b.ID {
			n++
		}
	}
	if n >= maxWuensche || len(a.l) >= maxAlle {
		return falsch("Es gibt schon viele offene Anfragen. Warte, bis sie beantwortet sind.")
	}
	return a.setze(append(slices.Clone(a.l), w))
}

// Entferne streicht alle Wünsche, auf die weg zutrifft.
func (a *Anfragen) Entferne(weg func(Wunsch) bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	l := slices.DeleteFunc(slices.Clone(a.l), weg)
	if len(l) == len(a.l) {
		return nil
	}
	return a.setze(l)
}

// Neue nennt, was der Hauptserver noch nicht hat.
func (a *Anfragen) Neue() []Wunsch {
	return slices.DeleteFunc(a.Alle(), func(w Wunsch) bool { return !w.Neu })
}

// Dazu nimmt Wünsche eines Nebenservers auf.
func (a *Anfragen) Dazu(l []Wunsch) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	neu := slices.Clone(a.l)
	for _, w := range l {
		if len(neu) < maxAlle && !slices.ContainsFunc(neu, func(x Wunsch) bool { return x.gleich(&w) }) {
			neu = append(neu, w)
		}
	}
	if len(neu) == len(a.l) {
		return nil
	}
	return a.setze(neu)
}

// Gleiche übernimmt die Liste des Hauptservers. Was seit dem Senden dazukam,
// bleibt stehen und geht beim nächsten Mal mit.
func (a *Anfragen) Gleiche(gesendet, haupt []Wunsch) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	neu := make([]Wunsch, 0, len(haupt))
	for _, w := range haupt {
		w.Neu = false
		neu = append(neu, w)
	}
	for _, w := range a.l {
		if w.Neu && !slices.ContainsFunc(gesendet, func(x Wunsch) bool { return x.ID == w.ID }) {
			neu = append(neu, w)
		}
	}
	if slices.EqualFunc(neu, a.l, func(x, y Wunsch) bool { return x.ID == y.ID && x.Neu == y.Neu }) {
		return nil
	}
	return a.setze(neu)
}
