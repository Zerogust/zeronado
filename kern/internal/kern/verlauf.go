package kern

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"dnsblocker/internal/einstellungen"
)

// Vor jeder Änderung hebt der Verlauf den bisherigen Stand auf, damit sie sich
// zurücknehmen lässt.

const maxVerlauf = 50

var verlaufDatei = regexp.MustCompile(`^\d{19}\.json$`)

// Aenderung beschreibt, wer wann was geändert hat.
type Aenderung struct {
	ID   string    `json:"id"`
	Zeit time.Time `json:"zeit"`
	Wer  string    `json:"wer"`
	Was  string    `json:"was"`
}

type verlaufStand struct {
	Aenderung
	Vorher json.RawMessage `json:"vorher"`
}

// AendereAls ist wie Aendere und merkt sich den Stand davor.
func (k *Kern) AendereAls(wer, was string, f func(*einstellungen.Einstellungen) error) error {
	return k.aendere(f, k.Sperre, func(alt *einstellungen.Einstellungen) {
		if err := k.merke(Aenderung{Zeit: time.Now(), Wer: wer, Was: was}, alt); err != nil {
			log.Printf("Verlauf: %v", err)
		}
	})
}

func (k *Kern) verlaufNamen() []string {
	var aus []string
	d, _ := os.ReadDir(k.verlauf)
	for _, x := range d {
		if verlaufDatei.MatchString(x.Name()) {
			aus = append(aus, x.Name())
		}
	}
	slices.Sort(aus)
	return aus
}

// merke läuft unter mu.
func (k *Kern) merke(a Aenderung, alt *einstellungen.Einstellungen) error {
	vorher, err := json.Marshal(alt)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(k.verlauf, 0o700); err != nil {
		return err
	}
	da := k.verlaufNamen()
	a.ID = fmt.Sprintf("%019d", a.Zeit.UnixNano())
	// Auf manchen Systemen ist die Uhr grob, zwei Änderungen fielen zusammen.
	if n := len(da); n > 0 && a.ID+".json" <= da[n-1] {
		var letzte int64
		_, _ = fmt.Sscanf(da[n-1], "%d", &letzte)
		a.ID = fmt.Sprintf("%019d", letzte+1)
	}
	roh, err := json.Marshal(verlaufStand{a, vorher})
	if err != nil {
		return err
	}
	pfad := filepath.Join(k.verlauf, a.ID+".json")
	if err := os.WriteFile(pfad+".neu", roh, 0o600); err != nil {
		return err
	}
	if err := os.Rename(pfad+".neu", pfad); err != nil {
		return err
	}
	for _, x := range da[:max(0, len(da)+1-maxVerlauf)] {
		_ = os.Remove(filepath.Join(k.verlauf, x))
	}
	return nil
}

func (k *Kern) liesVerlauf(name string) (x verlaufStand, err error) {
	roh, err := os.ReadFile(filepath.Join(k.verlauf, name))
	if err == nil {
		err = json.Unmarshal(roh, &x)
	}
	x.ID = strings.TrimSuffix(name, ".json")
	return x, err
}

// Verlauf listet die letzten Änderungen, die neueste zuerst.
func (k *Kern) Verlauf() []Aenderung {
	k.mu.Lock()
	defer k.mu.Unlock()
	aus := []Aenderung{}
	for _, n := range k.verlaufNamen() {
		if x, err := k.liesVerlauf(n); err == nil {
			aus = append(aus, x.Aenderung)
		}
	}
	slices.Reverse(aus)
	return aus
}

// Vor liefert die Einstellungen, wie sie vor der Änderung id waren.
func (k *Kern) Vor(id string) (Aenderung, *einstellungen.Einstellungen, error) {
	if !verlaufDatei.MatchString(id + ".json") {
		return Aenderung{}, nil, os.ErrNotExist
	}
	x, err := k.liesVerlauf(id + ".json")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = os.ErrNotExist
		}
		return Aenderung{}, nil, err
	}
	e, err := einstellungen.Lies(x.Vorher)
	return x.Aenderung, e, err
}
