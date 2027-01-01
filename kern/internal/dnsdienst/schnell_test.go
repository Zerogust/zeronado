package dnsdienst

import (
	"context"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/middleware"

	"dnsblocker/internal/einstellungen"
)

// eigenes steht für das eigene Auflösen im Wettlauf.
type eigenes struct {
	dauer  time.Duration
	rcode  int
	bogus  bool
	fertig chan error
}

func (k *eigenes) Query(ctx context.Context, q *dns.Msg) (*dns.Msg, error) {
	time.Sleep(k.dauer)
	k.fertig <- ctx.Err()
	m := new(dns.Msg).SetRcode(q, k.rcode)
	if k.bogus {
		middleware.MarkValidationFailureResponse(ctx, m)
	}
	return m, nil
}

func TestWettlauf(t *testing.T) {
	gut, pool, fragen := anbieter(t, dns.RcodeSuccess)
	schlecht, pool2, fragen2 := anbieter(t, dns.RcodeServerFailure)
	a := einstellungen.Anbieter{Name: "A", Adresse: gut, TLSName: "dns.test.example", An: true}
	defekt := einstellungen.Anbieter{Name: "B", Adresse: schlecht, TLSName: "dns.test.example", An: true}
	offen := einstellungen.Anbieter{Name: "C", Adresse: gut, Klartext: true, An: true}
	const lang = 500 * time.Millisecond
	for _, f := range []struct {
		name   string
		eigen  eigenes
		x      einstellungen.Anbieter
		domain string
		rcode  int
		weg    string
		fremd  bool // der Anbieter erfährt den Namen
		lauf   bool // es gibt einen Wettlauf
	}{
		{"Anbieter schneller", eigenes{dauer: lang}, a, "x.example.", dns.RcodeSuccess, WegAnbieter, true, true},
		{"selbst schneller", eigenes{rcode: dns.RcodeNameError}, a, "x.example.", dns.RcodeNameError, WegSelbst, true, true},
		{"Fälschung erkannt", eigenes{rcode: dns.RcodeServerFailure, bogus: true}, a, "x.example.", dns.RcodeServerFailure, WegSelbst, true, true},
		{"selbst gescheitert", eigenes{rcode: dns.RcodeServerFailure}, a, "x.example.", dns.RcodeSuccess, WegReserve, true, true},
		{"Anbieter gescheitert", eigenes{dauer: lang}, defekt, "x.example.", dns.RcodeSuccess, WegSelbst, true, true},
		{"beide gescheitert", eigenes{rcode: dns.RcodeServerFailure}, defekt, "x.example.", dns.RcodeServerFailure, WegSelbst, true, true},
		{"unverschlüsselt läuft nicht mit", eigenes{}, offen, "x.example.", dns.RcodeSuccess, WegSelbst, false, false},
		{"Heimname bleibt hier", eigenes{}, a, "drucker.home.", dns.RcodeSuccess, WegSelbst, false, false},
		{"FRITZ!Box bleibt hier", eigenes{}, a, "nas.Fritz.Box.", dns.RcodeSuccess, WegSelbst, false, false},
		{"ohne Punkt bleibt hier", eigenes{}, a, "drucker.", dns.RcodeSuccess, WegSelbst, false, false},
		{"Umkehrfrage bleibt hier", eigenes{}, a, "9.1.168.192.in-addr.arpa.", dns.RcodeSuccess, WegSelbst, false, false},
		{"blockiert", eigenes{}, a, "werbung.example.", dns.RcodeSuccess, WegBlockiert, false, false},
	} {
		t.Run(f.name, func(t *testing.T) {
			fragen.Store(0)
			fragen2.Store(0)
			z := zustand(t, f.x)
			z.Load().Einstellungen().Aufloesung.Schnell = true
			erneuere(t, z)
			k := f.eigen
			k.fertig = make(chan error, 1)
			w := pool
			if f.x.Name == "B" {
				w = pool2
			}
			r := &Reserve{Wurzeln: w, probe: eigeneProbe{kette: &k, wecke: make(chan struct{}, 1)}}
			start := time.Now()
			l, e := stelle(z, r, f.domain, dns.TypeA, antworte(dns.RcodeSuccess))
			dauer := time.Since(start)
			if l.zahl != 1 || l.antwort.Rcode != f.rcode || e.Weg != f.weg {
				t.Fatalf("%d Antworten, %s, Weg %q", l.zahl, dns.RcodeToString[l.antwort.Rcode], e.Weg)
			}
			if f.weg == WegAnbieter && dauer > lang-100*time.Millisecond {
				t.Errorf("auf das eigene Auflösen gewartet: %v", dauer)
			}
			if f.lauf {
				select {
				case err := <-k.fertig:
					if err != nil {
						t.Error("das eigene Auflösen wurde abgebrochen")
					}
				case <-time.After(3 * time.Second):
					t.Error("das eigene Auflösen lief nicht")
				}
			}
			time.Sleep(100 * time.Millisecond) // der Verlierer darf später kommen
			if da := fragen.Load()+fragen2.Load() > 0; da != f.fremd {
				t.Errorf("Anbieter gefragt: %v", da)
			}
			if gesetzt := !r.Zuletzt().IsZero(); gesetzt != (f.weg == WegReserve) {
				t.Errorf("als Einsatz der Reserve gezählt: %v", gesetzt)
			}
		})
	}
}

func TestWarm(t *testing.T) {
	adr, pool, fragen := anbieter(t, dns.RcodeSuccess)
	a := einstellungen.Anbieter{Name: "A", Adresse: adr, TLSName: "dns.test.example", An: true}
	z := zustand(t, a)
	r := &Reserve{Zustand: z, Wurzeln: pool}
	jetzt := time.Now()
	nach := func(d time.Duration, soll int32, was string) {
		t.Helper()
		fragen.Store(0)
		r.waerme(t.Context(), jetzt.Add(d))
		if fragen.Load() != soll {
			t.Errorf("%s: %d Fragen statt %d", was, fragen.Load(), soll)
		}
	}
	nach(time.Hour, 0, "noch nie gebraucht")
	if _, err := r.frage(t.Context(), a, new(dns.Msg).SetQuestion("x.example.", dns.TypeA)); err != nil {
		t.Fatal(err)
	}
	nach(time.Second, 0, "gerade benutzt")
	nach(7*time.Second, 1, "ruht")
	nach(8*time.Second, 0, "gerade gewärmt")
	nach(14*time.Second, 1, "ruht wieder")
	nach(time.Hour, 0, "niemand fragt mehr")
	z.Load().Einstellungen().Aufloesung.Anbieter[0].An = false
	erneuere(t, z)
	nach(30*time.Second, 0, "Anbieter ausgeschaltet")
}
