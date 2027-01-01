package dnsdienst

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/middleware"

	"dnsblocker/internal/einstellungen"
)

// kette steht für die Auflösung. Ohne Netz schweigt sie bis zum Ablauf der Zeit.
type kette struct {
	mu     sync.Mutex
	tot    bool
	kaputt string
	namen  []string
}

func (k *kette) setze(tot bool) { k.mu.Lock(); k.tot = tot; k.mu.Unlock() }

func (k *kette) Query(ctx context.Context, m *dns.Msg) (*dns.Msg, error) {
	k.mu.Lock()
	k.namen = append(k.namen, m.Question[0].Name)
	tot, kaputt := k.tot, k.kaputt == m.Question[0].Name
	k.mu.Unlock()
	if tot {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if kaputt {
		return nil, errors.New("kaputt")
	}
	return new(dns.Msg).SetReply(m), nil
}

func TestEigeneProbe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stopp := context.WithCancel(t.Context())
		defer stopp()
		k := &kette{kaputt: "com."}
		r := &Reserve{probe: eigeneProbe{kette: k, wecke: make(chan struct{}, 1)}}
		go r.laufeProbe(ctx)
		nach := func(d time.Duration, soll bool, was string) {
			t.Helper()
			time.Sleep(d)
			if r.Gestoert() != soll {
				t.Errorf("%s: gestört %v", was, !soll)
			}
		}
		nach(time.Minute, false, "eine Endung antwortet nicht")
		req := func(i int) *dns.Msg { return new(dns.Msg).SetQuestion(fmt.Sprintf("n%d.example.", i), dns.TypeA) }
		for i := range 3 * stoerungAb {
			r.scheitert(req(i))
		}
		nach(2*time.Second, false, "viele kaputte Domains bei gesundem Netz")
		k.setze(true)
		nach(probeTakt+probeGestoert+2*probeWarten, true, "Netz weg, niemand fragt")
		k.setze(false)
		nach(probeGestoert+probeWarten, false, "Netz wieder da, niemand fragt")
		time.Sleep(probeAbstand)
		k.setze(true)
		r.PruefeBald()
		nach(probeWarten+2*probeAbstand, true, "Netz weg mit Verdacht")
		stopp()
		for _, n := range k.namen {
			if dns.CountLabel(n) != 1 || !slices.ContainsFunc(probeNamen, func(p [2]string) bool { return p[0] == n || p[1] == n }) {
				t.Errorf("Probe fragt nach %s", n)
			}
		}
	})
}

func TestStoerungJeModus(t *testing.T) {
	bogus := func(ctx context.Context, ch *middleware.Chain) {
		m := new(dns.Msg).SetRcode(ch.Request.Msg(), dns.RcodeServerFailure)
		middleware.MarkValidationFailureResponse(ctx, m)
		_ = ch.Writer.WriteMsg(m)
	}
	kaputt := antworte(dns.RcodeServerFailure)
	adr, pool, _ := anbieter(t, dns.RcodeServerFailure)
	for _, modus := range []string{einstellungen.ModusSelbst, einstellungen.ModusAnbieter} {
		z := zustand(t, einstellungen.Anbieter{Name: "A", Adresse: adr, TLSName: "dns.test.example", An: true})
		a := &z.Load().Einstellungen().Aufloesung
		a.Modus = modus
		r := &Reserve{Wurzeln: pool}
		for range 3 * stoerungAb {
			stelle(z, r, "kaputt.example.", dns.TypeA, kaputt)
		}
		if r.Gestoert() {
			t.Errorf("%s: eine kaputte Domain gilt als Störung", modus)
		}
		for i := range stoerungAb {
			stelle(z, r, fmt.Sprintf("n%d.example.", i), dns.TypeA, kaputt)
		}
		if !r.Gestoert() {
			t.Errorf("%s: Störung nicht erkannt", modus)
		}
		if modus == einstellungen.ModusSelbst {
			if stelle(z, r, "falsch.example.", dns.TypeA, bogus); r.Gestoert() {
				t.Error("auch eine abgelehnte Fälschung ist eine Antwort")
			}
		}
	}
}
