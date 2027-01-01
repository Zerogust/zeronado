// Package probelauf hilft, wenn eine Seite nicht geht: Ein Gerät kommt für ein
// paar Minuten an den Blocklisten vorbei, und wir merken uns, was sie sonst
// gesperrt hätten. Eigene Regeln, Zeitkonten und Sperren gelten weiter.
package probelauf

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/regeln"
)

const (
	aufheben  = time.Hour // so lange bleibt das Ergebnis stehen
	maxLaeufe = 100
	maxFunde  = 300
)

// Fund ist eine Domain, die sonst gesperrt gewesen wäre.
type Fund struct {
	Domain    string    `json:"domain"`
	Grund     string    `json:"grund"`
	Kategorie string    `json:"kategorie"`
	Zuerst    time.Time `json:"zuerst"`
	Zahl      int       `json:"zahl"`
}

type lauf struct {
	Beginn time.Time       `json:"beginn"`
	Bis    time.Time       `json:"bis"`
	Funde  map[string]Fund `json:"funde"`
}

// Ergebnis ist ein Lauf für die Anzeige.
type Ergebnis struct {
	Beginn time.Time `json:"beginn"`
	Bis    time.Time `json:"bis"`
	Laeuft bool      `json:"laeuft"`
	Funde  []Fund    `json:"funde"`
}

// Buch hält alles nur im Arbeitsspeicher.
type Buch struct {
	mu sync.Mutex
	l  map[string]*lauf
}

func Neu() *Buch { return &Buch{l: map[string]*lauf{}} }

// Starte beginnt einen Lauf und vergisst den vorigen des Geräts.
func (b *Buch) Starte(geraet string, dauer time.Duration, jetzt time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.raeume(jetzt)
	b.l[geraet] = &lauf{Beginn: jetzt, Bis: jetzt.Add(dauer), Funde: map[string]Fund{}}
}

// Beende stoppt den Lauf. Das Ergebnis bleibt noch eine Weile.
func (b *Buch) Beende(geraet string, jetzt time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if x := b.l[geraet]; x != nil && jetzt.Before(x.Bis) {
		x.Bis = jetzt
	}
}

func (b *Buch) raeume(jetzt time.Time) {
	maps.DeleteFunc(b.l, func(_ string, x *lauf) bool { return jetzt.Sub(x.Bis) > aufheben })
	for len(b.l) >= maxLaeufe {
		alt := ""
		for k, x := range b.l {
			if alt == "" || x.Beginn.Before(b.l[alt].Beginn) {
				alt = k
			}
		}
		delete(b.l, alt)
	}
}

// Laeuft fragt der DNS-Dienst, wenn eine Blockliste greifen würde.
func (b *Buch) Laeuft(geraet string, jetzt time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	x := b.l[geraet]
	return x != nil && jetzt.Before(x.Bis)
}

// Nimm sammelt, was durchgelassen wurde.
func (b *Buch) Nimm(e dnsdienst.Eintrag) {
	grund, ok := strings.CutPrefix(e.Grund, regeln.Probelauf)
	if !ok {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	x := b.l[e.ID]
	if x == nil {
		return
	}
	f, da := x.Funde[e.Domain]
	if !da {
		if len(x.Funde) >= maxFunde {
			return
		}
		f = Fund{Domain: e.Domain, Grund: grund, Kategorie: e.Kategorie, Zuerst: e.Zeit}
	}
	f.Zahl++
	x.Funde[e.Domain] = f
}

// Stand liefert den letzten Lauf eines Geräts, die ersten Domains zuerst.
func (b *Buch) Stand(geraet string, jetzt time.Time) (Ergebnis, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	x := b.l[geraet]
	if x == nil || jetzt.Sub(x.Bis) > aufheben {
		return Ergebnis{}, false
	}
	f := slices.SortedFunc(maps.Values(x.Funde), func(a, b Fund) int {
		return cmp.Or(a.Zuerst.Compare(b.Zuerst), strings.Compare(a.Domain, b.Domain))
	})
	return Ergebnis{x.Beginn, x.Bis, jetzt.Before(x.Bis), append([]Fund{}, f...)}, true
}

// Teile und Mische gleichen die Läufe mit anderen Servern ab. Das Gerät kann
// ja gerade den anderen fragen.
func (b *Buch) Teile() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return json.Marshal(b.l)
}

func (b *Buch) Mische(roh []byte, jetzt time.Time) error {
	var l map[string]*lauf
	if err := json.Unmarshal(roh, &l); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for k, y := range l {
		// Kein Lauf dauert länger als eine Stunde, siehe web.
		if y == nil || jetzt.Sub(y.Bis) > aufheben || y.Bis.Sub(jetzt) > aufheben || len(y.Funde) > maxFunde {
			continue
		}
		x := b.l[k]
		if x == nil || y.Beginn.After(x.Beginn) {
			if x == nil && len(b.l) >= maxLaeufe {
				continue
			}
			x = &lauf{Beginn: y.Beginn, Bis: y.Bis, Funde: map[string]Fund{}}
			b.l[k] = x
		} else if y.Beginn.Before(x.Beginn) {
			continue
		}
		if y.Bis.Before(x.Bis) {
			x.Bis = y.Bis
		}
		for d, f := range y.Funde {
			if alt, da := x.Funde[d]; (da || len(x.Funde) < maxFunde) && f.Zahl > alt.Zahl {
				x.Funde[d] = f
			}
		}
	}
	return nil
}
