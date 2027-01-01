package kern

import (
	"context"
	"log"
	"time"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/listen"
)

// zweitListen geben eine zweite Meinung zu einzelnen Domains. Sie sind streng
// und treffen als Ganzes öfter daneben, deshalb sperren sie hier nichts selbst.
var zweitListen = []string{"streng", "oisd", "adguard", "tracking"}

// Zweitmeinung nennt je Domain die strengen Listen, auf denen sie steht. Die
// Listen werden höchstens einmal in der Woche geladen und nur überflogen.
func (k *Kern) Zweitmeinung(ctx context.Context, domains []string) map[string][]string {
	aus := map[string][]string{}
	if len(domains) == 0 {
		return aus
	}
	for _, l := range einstellungen.Katalog() {
		dabei := false
		for _, id := range zweitListen {
			dabei = dabei || id == l.ID
		}
		if !dabei {
			continue
		}
		for _, a := range l.Adressen {
			if alter, da := k.lager.Alter(a); !da || alter > 7*24*time.Hour {
				if err := k.lager.Hole(ctx, a, listen.PruefeListe); err != nil {
					log.Printf("Zweite Meinung, %s: %v", l.Name, err)
				}
			}
			f, err := k.lager.Oeffne(a)
			if err != nil {
				continue
			}
			t, err := listen.Suche(f, domains)
			f.Close()
			if err != nil {
				log.Printf("Zweite Meinung, %s: %v", l.Name, err)
			}
			for d := range t {
				aus[d] = append(aus[d], l.Name)
			}
		}
	}
	return aus
}

// Nutzen sagt, was eine Liste beiträgt.
type Nutzen struct {
	ID      string `json:"id"`
	Domains int    `json:"domains"`
	Nur     int    `json:"nur"` // stehen auf keiner anderen eingeschalteten Liste
	// Treffer zählt blockierte Anfragen, bei denen die Liste mitwirkt, Allein
	// die, bei denen nur sie sperrt.
	Treffer uint32 `json:"treffer"`
	Allein  uint32 `json:"allein"`
}

// Nutzen vergleicht die eingeschalteten Listen anhand wirklich gefragter
// Domains.
func (k *Kern) Nutzen(gefragt map[string]uint32) []Nutzen {
	k.mu.Lock()
	x, e := k.index, k.Einstellungen()
	k.mu.Unlock()
	nur := x.Nur()
	aus := make([]Nutzen, len(e.Listen))
	for i, l := range e.Listen {
		aus[i] = Nutzen{ID: l.ID, Domains: x.Anzahl[i], Nur: nur[i]}
	}
	for d, n := range gefragt {
		t := x.Treffer(d)
		for i := range aus {
			if t&(1<<i) != 0 {
				aus[i].Treffer += n
				if t == 1<<i {
					aus[i].Allein += n
				}
			}
		}
	}
	return aus
}
