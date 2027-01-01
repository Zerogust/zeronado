package betrug

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
)

// NeuQuelle nennt Domains der letzten sieben Tage, etwa drei Millionen.
const NeuQuelle = "https://raw.githubusercontent.com/hagezi/nrd/main/domains/nrd7.txt"

// Werte für Einstellungen.Aehnlich und Einstellungen.Neu.
const (
	Aus      = "aus"
	Hinweis  = "hinweis"    // Aehnlich: nur melden, nie sperren
	Sperren  = "blockieren" // Aehnlich: ab BlockierenAb Punkten sperren
	NurMit   = "aehnlich"   // Neu: nur sperren, was auch einer Marke ähnelt
	NeuImmer = "immer"      // Neu: alles sperren, auch harmlose neue Seiten
)

// Einstellungen steuern den Schutz vor Betrugsseiten.
type Einstellungen struct {
	Aehnlich string `json:"aehnlich"`
	// Neu wirkt auch, wenn Aehnlich aus ist.
	Neu         string   `json:"neu"`
	NeuAdressen []string `json:"neu_adressen"`
	// Ausnahmen gelten samt Unterdomains. Hierher gehört auch die Suchdomain
	// des Heimnetzes, denn Geräte hängen sie an: paypal.com.zuhause.example.
	Ausnahmen []string `json:"ausnahmen"`
}

// Vorgabe sperrt deutliche Fälschungen und nutzt neue Domains nur als
// zusätzliches Merkmal.
func Vorgabe() Einstellungen {
	return Einstellungen{Aehnlich: Sperren, Neu: NurMit, NeuAdressen: []string{NeuQuelle}, Ausnahmen: []string{}}
}

// Pruefe weist ungültige Werte ab.
func (e *Einstellungen) Pruefe() error {
	if !slices.Contains([]string{Aus, Hinweis, Sperren}, e.Aehnlich) {
		return fmt.Errorf("unbekannter Wert %q für aehnlich", e.Aehnlich)
	}
	if !slices.Contains([]string{Aus, NurMit, NeuImmer}, e.Neu) {
		return fmt.Errorf("unbekannter Wert %q für neu", e.Neu)
	}
	if len(e.NeuAdressen) > 5 {
		return errors.New("höchstens fünf Quellen für neue Domains")
	}
	for _, a := range e.NeuAdressen {
		if err := pruefeAdresse(a); err != nil {
			return err
		}
	}
	return nil
}

type lage struct {
	aehnlich, neu string
	ausnahmen     map[string]bool
}

// Schutz verbindet die Ähnlichkeit mit dem Alter einer Domain.
type Schutz struct {
	neue *neue
	lage atomic.Pointer[lage]
}

// NeuerSchutz legt seine Dateien in ordner ab. Bis Setze ist alles aus.
func NeuerSchutz(ordner string, client *http.Client) (*Schutz, error) {
	if err := os.MkdirAll(ordner, 0o700); err != nil {
		return nil, err
	}
	s := &Schutz{neue: neueQuellen(ordner, client)}
	s.lage.Store(&lage{aehnlich: Aus, neu: Aus})
	return s, nil
}

// Setze übernimmt Einstellungen im laufenden Betrieb.
func (s *Schutz) Setze(e Einstellungen) error {
	if err := e.Pruefe(); err != nil {
		return err
	}
	l := &lage{aehnlich: e.Aehnlich, neu: e.Neu, ausnahmen: map[string]bool{}}
	for _, d := range e.Ausnahmen {
		l.ausnahmen[strings.ToLower(strings.Trim(strings.TrimSpace(d), "."))] = true
	}
	if e.Neu == Aus {
		s.neue.setze(nil) // gibt den Speicher frei
	} else {
		s.neue.setze(e.NeuAdressen)
	}
	s.lage.Store(l)
	return nil
}

// Erneuere lädt fällige Quellen, je Quelle höchstens einmal am Tag. Der Aufruf
// darf beliebig oft kommen.
func (s *Schutz) Erneuere(ctx context.Context) error { return s.neue.erneuere(ctx) }

// Quellen beschreibt die Quellen neuer Domains.
func (s *Schutz) Quellen() []QuellenStand { return s.neue.stand() }

// Neu meldet, ob eine Domain erst seit kurzem registriert ist.
func (s *Schutz) Neu(domain string) bool {
	z, ok := zerlege(domain)
	return ok && s.neue.kennt(&z)
}

// Pruefe bewertet eine Domain nach den Einstellungen. Gesperrt werden soll sie
// nur bei StufeBlockieren.
func (s *Schutz) Pruefe(domain string) (Befund, bool) {
	l := s.lage.Load()
	if l.aehnlich == Aus && l.neu == Aus {
		return Befund{}, false
	}
	z, ok := zerlege(domain)
	if !ok || z.echt() || l.ausgenommen(z.ganz) {
		return Befund{}, false
	}
	f := z.finde()
	aehnlich := f.punkte >= HinweisAb
	neu := l.neu != Aus && (aehnlich || l.neu == NeuImmer) && s.neue.kennt(&z)
	switch {
	case aehnlich && neu:
		b := f.befund(&z)
		b.Stufe = StufeBlockieren
		b.Merkmale = append(b.Merkmale, MerkmalNeu)
		b.Text = strings.TrimSuffix(b.Text, ".") + ", außerdem ist sie erst seit kurzem registriert."
		return b, true
	case neu:
		return Befund{Stufe: StufeBlockieren, Merkmale: []string{MerkmalNeu}, Text: "Die Domain ist erst seit kurzem registriert."}, true
	case aehnlich && l.aehnlich != Aus:
		b := f.befund(&z)
		if l.aehnlich == Hinweis {
			b.Stufe = StufeHinweis
		}
		return b, true
	}
	return Befund{}, false
}

func (l *lage) ausgenommen(d string) bool {
	for len(l.ausnahmen) > 0 {
		if l.ausnahmen[d] {
			return true
		}
		_, rest, ok := strings.Cut(d, ".")
		if !ok {
			return false
		}
		d = rest
	}
	return false
}
