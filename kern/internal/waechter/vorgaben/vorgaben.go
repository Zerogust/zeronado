// Package vorgaben beschreibt die Einstellungen des Wächters. Es hängt von
// nichts ab, damit das Paket einstellungen es einbinden kann.
package vorgaben

import (
	"errors"
	"fmt"
	"slices"
)

// Stufe sagt, wie ungewöhnlich etwas ist, nicht wie gefährlich.
type Stufe string

const (
	Niedrig Stufe = "niedrig"
	Mittel  Stufe = "mittel"
	Hoch    Stufe = "hoch"
)

var Stufen = []Stufe{Niedrig, Mittel, Hoch}

// Rang ist -1 bei einer unbekannten Stufe.
func (s Stufe) Rang() int { return slices.Index(Stufen, s) }

type Einstellungen struct {
	An       bool `json:"an"`
	Lerntage int  `json:"lerntage"`
	// MeldenAb: Was darunter liegt, steht nur in der Liste.
	MeldenAb Stufe `json:"melden_ab"`
	// JeTag begrenzt die Meldungen je Gerät. Hohe Stufen dürfen doppelt so oft.
	JeTag int `json:"meldungen_je_tag"`
	// Mit und Ohne nennen Geräte, die abweichend von ihrer Art beobachtet
	// oder ausgelassen werden. Ohne geht vor.
	Mit  []string `json:"geraete_mit"`
	Ohne []string `json:"geraete_ohne"`
}

func Vorgabe() Einstellungen {
	return Einstellungen{An: true, Lerntage: 14, MeldenAb: Niedrig, JeTag: 3, Mit: []string{}, Ohne: []string{}}
}

// Arten mit festem Zweck, nach den Symbolnamen der Oberfläche.
var Arten = map[string]string{
	"tv": "Fernseher", "cam": "Kamera", "bell": "Klingel oder Kamera", "bulb": "Licht oder Smart Home", "temp": "Heizung",
	"robo": "Saugroboter", "print": "Drucker", "disk": "Netzwerkspeicher", "server": "Server",
}

// Eng: Hier kommen kaum je neue Ziele dazu. Auf Fernsehern und Servern
// installiert dagegen auch mal jemand etwas.
func Eng(art string) bool {
	return Arten[art] != "" && art != "tv" && art != "disk" && art != "server"
}

// Gilt meldet, ob ein Gerät dieser Art beobachtet wird.
func (e *Einstellungen) Gilt(geraet, art string) bool {
	return e.An && !slices.Contains(e.Ohne, geraet) && (Arten[art] != "" || slices.Contains(e.Mit, geraet))
}

// Pruefe meldet alle Fehler auf einmal.
func (e *Einstellungen) Pruefe() error {
	var f []error
	if e.Lerntage < 1 || e.Lerntage > 90 {
		f = append(f, errors.New("Wächter: Die Lernphase dauert 1 bis 90 Tage"))
	}
	if e.MeldenAb.Rang() < 0 {
		f = append(f, fmt.Errorf("Wächter: Die Stufe %q gibt es nicht", e.MeldenAb))
	}
	if e.JeTag < 1 || e.JeTag > 50 {
		f = append(f, errors.New("Wächter: Möglich sind 1 bis 50 Meldungen je Gerät und Tag"))
	}
	return errors.Join(f...)
}
