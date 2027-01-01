package stolperfallen

import (
	"context"
	"net/http"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/listen"
)

// liesKatalog lädt alle Listen des Katalogs nach ordner, falls sie dort fehlen.
func liesKatalog(t *testing.T, ordner string) (*listen.Index, []einstellungen.Auswahl) {
	kat := einstellungen.Katalog()
	l := &listen.Lager{Ordner: ordner, Clients: []*http.Client{{Timeout: 2 * time.Minute}}}
	var wg sync.WaitGroup
	platz := make(chan struct{}, 6)
	for _, a := range kat {
		for _, u := range a.Adressen {
			if _, da := l.Alter(u); da {
				continue
			}
			wg.Go(func() {
				platz <- struct{}{}
				defer func() { <-platz }()
				if err := l.Hole(context.Background(), u, listen.PruefeListe); err != nil {
					t.Logf("%s: %v", a.ID, err)
				}
			})
		}
	}
	wg.Wait()
	x := listen.NeuerIndex(len(kat))
	for i, a := range kat {
		for _, u := range a.Adressen {
			f, err := l.Oeffne(u)
			if err != nil {
				t.Errorf("%s fehlt", a.ID)
				continue
			}
			if err := x.Lies(i, f); err != nil {
				t.Error(err)
			}
			f.Close()
		}
	}
	return x, kat
}

// Von Hand mit den echten Listen: STOLPER_LAGER=ordner go test -run Abgleich -v
// Fehlende Listen werden geladen. Schlägt fehl, wenn eine Domain von keiner Liste
// mehr gesperrt wird oder Listen im Katalog nicht mehr stimmt.
func TestAbgleich(t *testing.T) {
	o := os.Getenv("STOLPER_LAGER")
	if o == "" {
		t.Skip("nur von Hand")
	}
	x, kat := liesKatalog(t, o)
	for _, e := range Katalog() {
		var maske uint64
		for _, d := range e.Domains {
			m := uint64(x.Treffer(d))
			if m == 0 {
				t.Errorf("%s: %s sperrt keine Liste", e.ID, d)
			}
			maske |= m
		}
		ist := []string{}
		for i, a := range kat {
			if maske&(1<<i) != 0 {
				ist = append(ist, a.ID)
			}
		}
		if !slices.Equal(ist, e.Listen) {
			t.Errorf("%s: LISTEN %q", e.ID, ist)
		}
	}
}
