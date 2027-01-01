package web

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/idna"

	"dnsblocker/internal/nutzung"
)

const (
	maxAppsAus    = 60 // je Kategorie
	maxAppDomains = 12
)

type appGeraet struct {
	ID        string `json:"id"`
	Minuten   int    `json:"minuten"`
	Anfragen  uint32 `json:"anfragen"`
	Blockiert uint32 `json:"blockiert"`
}

type appAus struct {
	Name string `json:"name"`
	// Art ist app, website oder technik (Verteilnetze, Zeitserver).
	Art       string `json:"art"`
	Domain    string `json:"domain,omitempty"` // Hauptdomain einer Website
	Minuten   int    `json:"minuten"`          // geschätzt, 0 heißt nur Hintergrund
	Anfragen  uint32 `json:"anfragen"`
	Blockiert uint32 `json:"blockiert"`
	// Geraete fehlt, wenn das Protokoll keine Geräte nennen darf.
	Geraete []*appGeraet `json:"geraete"`
	Domains [][3]any     `json:"domains"` // die häufigsten: Name, Anfragen, blockiert
	Zahl    int          `json:"zahl"`    // verschiedene Domains
}

// apps zeigt, welche Apps und Websites hinter einer Kategorie stecken. Die
// Anfragen kommen aus der Statistik, die Zeiten sind geschätzt.
func (s *Server) apps(a *anfrage) (any, error) {
	tage, _ := strconv.Atoi(a.FormValue("tage"))
	if tage != 7 && tage != 30 {
		tage = 1
	}
	kat, gruppe := a.FormValue("kategorie"), a.FormValue("gruppe")
	z := a.sichtb.z
	l := &z.Einstellungen().Log
	mitGeraet := nutzung.Erfasst(l, "")

	type summe struct {
		appAus
		je map[string]*appGeraet
		d  map[string][2]uint32
	}
	alle := map[string]*summe{}
	zeigt := func(id string) bool {
		if !a.sichtb.sieht(id) || slices.Contains(l.Ohne, id) {
			return false
		}
		if gruppe == "" {
			return true
		}
		w, da := z.WerID(id)
		return da && w.Gruppe == gruppe
	}
	w := s.Statistik.Werte(tage)
	for roh, x := range w.Geraete {
		id := kennung(z, roh)
		if !zeigt(id) || slices.Contains(l.Ohne, roh) {
			continue
		}
		for d, n := range x.Domains {
			zu := w.Domains[d]
			if zu[0] != kat {
				continue
			}
			k := nutzung.Schluessel(d, zu[0], zu[1])
			if k == "" {
				continue // Namen aus dem Heimnetz
			}
			y := alle[k]
			if y == nil {
				y = &summe{je: map[string]*appGeraet{}, d: map[string][2]uint32{}}
				y.Name, y.Art = zu[1], "app"
				if k == nutzung.Technik {
					y.Name, y.Art = "Verteilnetze und Technik", "technik"
				} else if zu[1] == "" {
					y.Domain, y.Art = k[strings.LastIndexByte(k, ':')+1:], "website"
					y.Name = y.Domain
					if u, err := idna.Display.ToUnicode(y.Domain); err == nil {
						y.Name = u
					}
				}
				alle[k] = y
			}
			g := y.je[id]
			if g == nil {
				g = &appGeraet{ID: id}
				y.je[id] = g
			}
			g.Anfragen += n[0]
			g.Blockiert += n[1]
			y.Anfragen += n[0]
			y.Blockiert += n[1]
			v := y.d[d]
			y.d[d] = [2]uint32{v[0] + n[0], v[1] + n[1]}
		}
	}

	var seit time.Time
	if mitGeraet && !nutzung.OhneZeit(kat) {
		var m map[string]map[string]int
		m, seit = s.Nutzung.Minuten(tage, time.Now())
		for roh, x := range m {
			id := kennung(z, roh)
			for k, n := range x {
				if y := alle[k]; y != nil && y.je[id] != nil {
					y.je[id].Minuten += n
					y.Minuten += n
				}
			}
		}
	}

	aus := make([]*summe, 0, len(alle))
	for _, y := range alle {
		aus = append(aus, y)
	}
	slices.SortFunc(aus, func(x, y *summe) int {
		return cmp.Or(cmp.Compare(y.Minuten, x.Minuten), cmp.Compare(y.Anfragen, x.Anfragen), cmp.Compare(x.Name, y.Name))
	})
	weitere := max(0, len(aus)-maxAppsAus)
	liste := []appAus{}
	for _, y := range aus[:len(aus)-weitere] {
		y.Geraete = []*appGeraet{}
		if mitGeraet {
			for _, g := range y.je {
				y.Geraete = append(y.Geraete, g)
			}
			slices.SortFunc(y.Geraete, func(x, y *appGeraet) int {
				return cmp.Or(cmp.Compare(y.Minuten, x.Minuten), cmp.Compare(y.Anfragen, x.Anfragen), cmp.Compare(x.ID, y.ID))
			})
		}
		namen, zahl := make([]string, 0, len(y.d)), map[string]uint32{}
		for d, n := range y.d {
			namen, zahl[d] = append(namen, d), n[0]
		}
		sortiere(namen, zahl)
		y.Zahl, y.Domains = len(namen), [][3]any{}
		for _, d := range namen[:min(len(namen), maxAppDomains)] {
			y.Domains = append(y.Domains, [3]any{d, y.d[d][0], y.d[d][1]})
		}
		liste = append(liste, y.appAus)
	}
	return map[string]any{"tage": tage, "apps": liste, "weitere": weitere, "seit": seit, "zeit": mitGeraet && !nutzung.OhneZeit(kat), "mit_geraet": mitGeraet}, nil
}
