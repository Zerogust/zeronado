package dnsdienst

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/middleware"

	"dnsblocker/internal/einstellungen"
)

const (
	// So lange darf das eigene Auflösen im Wettlauf höchstens dauern.
	wettlaufEigen = 10 * time.Second
	// Cloudflare und Quad9 schließen eine ruhende Verbindung nach gut zehn
	// Sekunden. Der neue Aufbau dauert länger als die Frage selbst.
	warmAbstand = 6 * time.Second
	warmTakt    = 2 * time.Second
	// Fragt so lange kein Gerät mehr, darf die Verbindung enden.
	warmDauer = 5 * time.Minute
)

// heimEndungen gibt es im Internet nicht, oder nur zu Hause haben sie die
// gemeinte Bedeutung. Im Wettlauf erführe der Anbieter sonst Gerätenamen.
var heimEndungen = []string{"local", "localhost", "localdomain", "lan", "home", "internal", "intranet", "private", "corp", "test", "invalid", "onion", "fritz.box", "arpa"}

// wettlaufAnbieter nennt die Anbieter, die neben dem eigenen Auflösen gefragt
// werden dürfen. Ohne sie bleibt es beim üblichen Ablauf.
func (r *Reserve) wettlaufAnbieter(req *dns.Msg, e *einstellungen.Einstellungen, anbieter []einstellungen.Anbieter) []einstellungen.Anbieter {
	if !e.Aufloesung.Schnell || r.probe.kette == nil || !req.RecursionDesired || len(req.Question) != 1 {
		return nil
	}
	q := req.Question[0]
	if q.Qclass != dns.ClassINET || q.Qtype == dns.TypeANY || q.Qtype == dns.TypeAXFR || q.Qtype == dns.TypeIXFR {
		return nil
	}
	name := strings.ToLower(strings.TrimSuffix(q.Name, "."))
	if !strings.Contains(name, ".") || e.DNS.Heimname != "" && unter(name, strings.ToLower(e.DNS.Heimname)) ||
		slices.ContainsFunc(heimEndungen, func(s string) bool { return unter(name, s) }) {
		return nil
	}
	var l []einstellungen.Anbieter
	for _, x := range anbieter {
		if !x.Klartext {
			l = append(l, x)
		}
	}
	return l
}

type lauf struct {
	m       *dns.Msg
	eigen   bool
	gueltig bool
}

// wettlauf löst selbst auf und fragt gleichzeitig den Anbieter. Die erste
// brauchbare Antwort zählt. Der Verlierer läuft zu Ende: Abgebrochen hielte sdns
// das eigene Auflösen für einen Fehler bei DNSSEC, und eine abgebrochene Frage
// kostete die offene Verbindung zum Anbieter.
func (r *Reserve) wettlauf(ctx context.Context, ch *middleware.Chain, req *dns.Msg, anbieter []einstellungen.Anbieter) {
	ziel := make(chan lauf, 2)
	// Jeder Läufer bekommt eine Abschrift, denn die Anfrage gehört dem Gerät nur,
	// bis es seine Antwort hat.
	eigene, fremde := req.Copy(), req.Copy()
	go func() {
		// Ein eigener Zusammenhang, der die Anfrage des Geräts überdauert.
		ctx, stopp := context.WithTimeout(context.Background(), wettlaufEigen)
		defer stopp()
		ctx, _ = middleware.EnsureResolutionAttemptGuard(ctx)
		m, err := r.probe.kette.Query(ctx, eigene)
		// Auch eine abgelehnte Fälschung ist eine Antwort.
		gut := err == nil && m != nil && (m.Rcode != dns.RcodeServerFailure || middleware.IsValidationFailureResponse(ctx, m))
		if gut {
			r.gelingt()
		} else {
			r.scheitert(eigene)
		}
		ziel <- lauf{m, true, gut}
	}()
	go func() {
		for _, x := range anbieter {
			if m, err := r.frage(context.Background(), x, fremde); err == nil {
				ziel <- lauf{m, false, true}
				return
			}
		}
		ziel <- lauf{}
	}()

	var gehalten *dns.Msg
	eigenTot := false
	for range 2 {
		select {
		case <-ctx.Done():
			return
		case l := <-ziel:
			if l.gueltig {
				switch {
				case l.eigen:
					setzeWeg(ctx, WegSelbst)
				case eigenTot:
					setzeWeg(ctx, WegReserve)
					r.zuletzt.Store(time.Now().Unix())
				default:
					setzeWeg(ctx, WegAnbieter)
				}
				_ = ch.Writer.WriteMsg(l.m)
				return
			}
			if l.eigen {
				eigenTot, gehalten = true, l.m
			}
		}
	}
	setzeWeg(ctx, WegSelbst)
	if gehalten != nil {
		_ = ch.Writer.WriteMsg(gehalten)
		return
	}
	ch.CancelWithRcode(dns.RcodeServerFailure, false)
}

// warm merkt sich den zuletzt benutzten Anbieter.
type warm struct {
	mu      sync.Mutex
	x       einstellungen.Anbieter
	geraet  time.Time // letzte Anfrage eines Geräts
	benutzt time.Time // letzte Frage überhaupt
}

func (w *warm) merke(x einstellungen.Anbieter) {
	w.mu.Lock()
	w.x, w.geraet = x, time.Now()
	w.benutzt = w.geraet
	w.mu.Unlock()
}

// faellig nennt den Anbieter, dessen Verbindung sonst bald endet.
func (w *warm) faellig(jetzt time.Time) (einstellungen.Anbieter, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.geraet.IsZero() || jetzt.Sub(w.geraet) > warmDauer || jetzt.Sub(w.benutzt) < warmAbstand {
		return einstellungen.Anbieter{}, false
	}
	w.benutzt = jetzt
	return w.x, true
}

// halteWarm fragt den Anbieter zwischendurch nach der Wurzel, solange Geräte
// ihn brauchen. Das verrät nichts und hält die Verbindung offen.
func (r *Reserve) halteWarm(ctx context.Context) {
	t := time.NewTicker(warmTakt)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case jetzt := <-t.C:
			r.waerme(ctx, jetzt)
		}
	}
}

func (r *Reserve) waerme(ctx context.Context, jetzt time.Time) {
	x, ok := r.warm.faellig(jetzt)
	a := &r.Zustand.Load().Einstellungen().Aufloesung
	// Ein ausgeschalteter Anbieter wird nicht mehr gefragt.
	if !ok || a.Modus == einstellungen.ModusSelbst || !slices.ContainsFunc(a.Anbieter, func(y einstellungen.Anbieter) bool { return y.An && y == x }) {
		return
	}
	ctx, stopp := context.WithTimeout(ctx, anbieterWarten)
	defer stopp()
	f := new(dns.Msg).SetQuestion(".", dns.TypeNS)
	f.SetEdns0(maxUDPAntwort, false)
	_, _ = r.verschluesselt(ctx, x, f) // Scheitert es, wählt die nächste Frage neu.
}
