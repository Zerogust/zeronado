package web

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"dnsblocker/internal/einstellungen"
)

const (
	tempoDatei  = "anbietertempo.json"
	tempoProben = 3
	tempoWarten = 20 * time.Second
	// Erst wer so viel schneller ist, überholt. Sonst spränge die Reihenfolge
	// jeden Tag wegen Zufällen hin und her.
	tempoAnteil = 0.8
	tempoMinMs  = 3
)

// tempoWert ist die gemessene Geschwindigkeit eines Anbieters.
type tempoWert struct {
	Adresse   string  `json:"adresse"`
	Protokoll string  `json:"protokoll,omitempty"`
	Ms        float64 `json:"ms"`
	Ok        bool    `json:"ok"`
}

type tempoStand struct {
	Zeit  time.Time   `json:"zeit"`
	Werte []tempoWert `json:"werte"`
}

// tempoBuch hält die letzte Messung, auch über einen Neustart.
type tempoBuch struct {
	laeuft  sync.Mutex
	mu      sync.Mutex
	gelesen bool
	stand   tempoStand
}

func (s *Server) tempoLetzte() tempoStand {
	t := &s.tempo
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.gelesen {
		t.gelesen = true
		if roh, err := os.ReadFile(filepath.Join(s.Ordner, tempoDatei)); err == nil && json.Unmarshal(roh, &t.stand) != nil {
			t.stand = tempoStand{} // unlesbar, die nächste Messung ersetzt sie
		}
	}
	return tempoStand{t.stand.Zeit, slices.Clone(t.stand.Werte)}
}

func (s *Server) tempoMerke(x tempoStand) {
	t := &s.tempo
	t.mu.Lock()
	defer t.mu.Unlock()
	t.gelesen, t.stand = true, x
	if s.Ordner == "" {
		return
	}
	roh, err := json.Marshal(x)
	if err == nil {
		err = os.WriteFile(filepath.Join(s.Ordner, tempoDatei), roh, 0o600)
	}
	if err != nil {
		log.Printf("Geschwindigkeit der DNS-Anbieter: %v", err)
	}
}

// messeAnbieter fragt jeden eingeschalteten Anbieter mehrmals. Es zählt der
// mittlere Wert, ein einzelner Ausreißer ändert nichts.
func (s *Server) messeAnbieter(ctx context.Context, l []einstellungen.Anbieter) []tempoWert {
	ctx, stopp := context.WithTimeout(ctx, tempoWarten)
	defer stopp()
	var (
		aus   []tempoWert
		offen sync.WaitGroup
	)
	for _, x := range l {
		if x.An {
			aus = append(aus, tempoWert{Adresse: x.Adresse, Protokoll: x.Protokoll})
		}
	}
	i := 0
	for _, x := range l {
		if !x.An {
			continue
		}
		w := &aus[i]
		i++
		offen.Go(func() {
			var ms []float64
			for range tempoProben {
				if d, err := s.Reserve.Teste(ctx, x); err == nil {
					ms = append(ms, float64(d.Microseconds())/1000)
				}
			}
			// Wer meistens schweigt, gilt als nicht erreichbar.
			if len(ms) > tempoProben/2 {
				slices.Sort(ms)
				w.Ms, w.Ok = ms[len(ms)/2], true
			}
		})
	}
	offen.Wait()
	return aus
}

// ordneAnbieter sortiert die eingeschalteten Anbieter nach Geschwindigkeit,
// ausgeschaltete behalten ihren Platz. Unverschlüsselte stehen immer hinter den
// verschlüsselten: Ein Router im eigenen Netz wäre sonst stets der schnellste,
// und alle Anfragen gingen offen hinaus.
func ordneAnbieter(l []einstellungen.Anbieter, werte []tempoWert) []einstellungen.Anbieter {
	wert := func(x *einstellungen.Anbieter) (tempoWert, bool) {
		i := slices.IndexFunc(werte, func(w tempoWert) bool { return w.Adresse == x.Adresse && w.Protokoll == x.Protokoll })
		if i < 0 {
			return tempoWert{}, false
		}
		return werte[i], true
	}
	if !slices.ContainsFunc(werte, func(w tempoWert) bool { return w.Ok }) {
		return l // vermutlich fehlt das Internet, das sagt nichts über die Anbieter
	}
	// vor meldet, ob y deutlich besser ist und deshalb vor x gehört.
	vor := func(y, x *einstellungen.Anbieter) bool {
		if x.Klartext != y.Klartext {
			return x.Klartext
		}
		a, da1 := wert(x)
		b, da2 := wert(y)
		if !da1 || !da2 || !b.Ok {
			return false // noch nicht gemessen oder nicht erreichbar
		}
		return !a.Ok || b.Ms < a.Ms*tempoAnteil && a.Ms-b.Ms >= tempoMinMs
	}
	var an []einstellungen.Anbieter
	for _, x := range l {
		if x.An {
			an = append(an, x)
		}
	}
	for i := range an {
		// Der Beste vom Rest rückt vor, wenn er den bisherigen klar schlägt.
		b := i
		for j := i + 1; j < len(an); j++ {
			if !vor(&an[j], &an[i]) {
				continue
			}
			if b == i || an[b].Klartext && !an[j].Klartext {
				b = j
				continue
			}
			w1, _ := wert(&an[b])
			w2, _ := wert(&an[j])
			if an[b].Klartext == an[j].Klartext && w2.Ok && (!w1.Ok || w2.Ms < w1.Ms) {
				b = j
			}
		}
		if b != i {
			x := an[b]
			an = slices.Insert(slices.Delete(an, b, b+1), i, x)
		}
	}
	aus, i := slices.Clone(l), 0
	for k := range aus {
		if aus[k].An {
			aus[k] = an[i]
			i++
		}
	}
	return aus
}

// ordneNachTempo misst und stellt den schnellsten Anbieter nach vorn.
func (s *Server) ordneNachTempo(ctx context.Context) (bool, error) {
	s.tempo.laeuft.Lock()
	defer s.tempo.laeuft.Unlock()
	werte := s.messeAnbieter(ctx, s.Kern.Einstellungen().Aufloesung.Anbieter)
	if err := ctx.Err(); err != nil {
		return false, err
	}
	s.tempoMerke(tempoStand{time.Now(), werte})
	neu := func(e *einst) []einstellungen.Anbieter {
		if !e.Aufloesung.NachTempo {
			return e.Aufloesung.Anbieter
		}
		return ordneAnbieter(e.Aufloesung.Anbieter, werte)
	}
	if e := s.Kern.Einstellungen(); slices.Equal(neu(e), e.Aufloesung.Anbieter) {
		return false, nil
	}
	return true, s.Kern.AendereAls("Automatisch", "DNS-Anbieter nach Geschwindigkeit geordnet", func(e *einst) error {
		e.Aufloesung.Anbieter = neu(e)
		return nil
	})
}

func tempoFaellig(seit time.Duration, stunde, soll int) bool {
	return seit > 30*time.Hour || seit > 20*time.Hour && stunde == soll
}

// LaufeTempo misst einmal am Tag, zur Stunde, in der auch die Listen laden. Ein
// Nebenserver misst nicht, er übernimmt die Reihenfolge vom Hauptserver.
func (s *Server) LaufeTempo(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		e := s.Kern.Einstellungen()
		n := 0
		for _, x := range e.Aufloesung.Anbieter {
			if x.An {
				n++
			}
		}
		if !e.Aufloesung.NachTempo || n < 2 || e.Aufloesung.Modus == einstellungen.ModusSelbst || s.Verbund.Folgt() != nil {
			continue
		}
		if !tempoFaellig(time.Since(s.tempoLetzte().Zeit), time.Now().Hour(), e.Stunde) {
			continue
		}
		if _, err := s.ordneNachTempo(ctx); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("DNS-Anbieter ordnen: %v", err)
		}
	}
}

func (s *Server) tempoJetzt(a *anfrage) (any, error) {
	if h := s.Verbund.Folgt(); h != nil {
		return nil, falsch("Die Reihenfolge bestimmt der Hauptserver " + h.Adresse + ". Öffne sie dort.")
	}
	geaendert, err := s.ordneNachTempo(a.Context())
	if err != nil {
		return nil, err
	}
	return map[string]any{"geaendert": geaendert, "tempo": s.tempoLetzte()}, nil
}
