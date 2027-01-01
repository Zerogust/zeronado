package ausfall

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"os"
	"slices"
	"time"
)

const maxVerlauf = 20

// Seite beschreibt einen der beiden Server.
type Seite struct {
	Name     string     `json:"name"`
	Adresse  netip.Addr `json:"adresse"`
	Programm string     `json:"programm"`
	Da       bool       `json:"da"`      // Herzschlag kommt an
	Zuletzt  time.Time  `json:"zuletzt"` // letzter Herzschlag seit dem Start, sonst null
	Guete    Guete      `json:"guete"`
	Haelt    bool       `json:"haelt"`
}

// Wechsel ist ein Eintrag im Verlauf. Beide Server führen denselben.
type Wechsel struct {
	Zeit   time.Time `json:"zeit"`
	Hier   bool      `json:"hier"` // dieser Server hat übernommen
	Halter string    `json:"name"` // wer übernommen hat
	Grund  string    `json:"grund"`
	Nr     uint64    `json:"nr"`
}

// Lade liest den Verlauf und merkt sich, wo er liegt. Vor Laufe aufrufen, sonst
// geht er beim Beenden verloren.
func (d *Dienst) Lade(pfad string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pfad = pfad
	roh, err := os.ReadFile(pfad)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(roh, &d.verlauf); err != nil {
		return fmt.Errorf("%s: %w", pfad, err)
	}
	return nil
}

// Verlauf liefert die letzten 20 Wechsel, den neuesten zuerst.
func (d *Dienst) Verlauf() []Wechsel {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]Wechsel{}, d.verlauf...)
}

func (d *Dienst) notiere(w Wechsel) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.verlauf = slices.Insert(d.verlauf, 0, w)
	d.verlauf = d.verlauf[:min(len(d.verlauf), maxVerlauf)]
	if d.pfad == "" {
		return
	}
	roh, err := json.Marshal(d.verlauf)
	if err == nil {
		err = os.WriteFile(d.pfad+".neu", roh, 0o600)
	}
	if err == nil {
		err = os.Rename(d.pfad+".neu", d.pfad)
	}
	if err != nil {
		log.Printf("Verlauf der gemeinsamen Adresse: %v", err)
	}
}
