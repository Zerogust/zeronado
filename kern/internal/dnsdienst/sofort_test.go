package dnsdienst

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/middleware"
)

// quelle steht für alles hinter Sofort, vorn wie im Hintergrund.
type quelle struct {
	t         *testing.T
	adresse   string
	ttl       int
	rcode     int
	kaputt    bool
	dauer     time.Duration
	vorn, bau int
	frist     time.Duration // so lange ist der Server der Domain zuständig
}

func (q *quelle) antwort(req *dns.Msg) *dns.Msg {
	m := new(dns.Msg).SetRcode(req, q.rcode)
	n := req.Question[0].Name
	if q.rcode == dns.RcodeSuccess && n == "verweis.example." {
		m.Answer = []dns.RR{rr(q.t, fmt.Sprintf("%s %d IN CNAME ziel.example.", n, q.ttl)), rr(q.t, fmt.Sprintf("ziel.example. %d IN A %s", q.ttl, q.adresse))}
	} else if q.rcode == dns.RcodeSuccess {
		m.Answer = []dns.RR{rr(q.t, fmt.Sprintf("%s %d IN A %s", n, q.ttl, q.adresse))}
	}
	return m
}

func (q *quelle) Query(_ context.Context, req *dns.Msg) (*dns.Msg, error) {
	q.bau++
	time.Sleep(q.dauer)
	if q.kaputt {
		return nil, errors.New("kaputt")
	}
	return q.antwort(req), nil
}

func TestSofort(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		z := zustand(t)
		q := &quelle{t: t, adresse: "203.0.113.1", ttl: 60, dauer: 40 * time.Millisecond}
		s := &Sofort{Zustand: z}
		s.SetQueryer(q)
		frage := func(name string) (string, uint32, time.Duration) {
			t.Helper()
			ch := middleware.NewChain([]middleware.Handler{s, middleware.HandlerFunc(func(ctx context.Context, ch *middleware.Chain) {
				q.vorn++
				if q.frist > 0 {
					middleware.ResponseMetaFrom(ctx).BoundCut(time.Now().Add(q.frist))
				}
				time.Sleep(q.dauer)
				_ = ch.Writer.WriteMsg(q.antwort(ch.Request.Msg()))
			})})
			l, start := new(leitung), time.Now()
			ch.Reset(l, new(dns.Msg).SetQuestion(name, dns.TypeA))
			ch.Next(t.Context())
			if l.zahl != 1 {
				t.Fatalf("%d Antworten", l.zahl)
			}
			if len(l.antwort.Answer) == 0 {
				return dns.RcodeToString[l.antwort.Rcode], 0, time.Since(start)
			}
			x := l.antwort.Answer[len(l.antwort.Answer)-1]
			return x.(*dns.A).A.String(), x.Header().Ttl, time.Since(start)
		}
		pruefe := func(was, name, adresse string, ttl uint32, sofort bool) {
			t.Helper()
			a, x, d := frage(name)
			if a != adresse || x != ttl || (d == 0) != sofort {
				t.Errorf("%s: %s, TTL %d nach %v", was, a, x, d)
			}
		}

		pruefe("erstmals", "verweis.example.", "203.0.113.1", 60, false)
		time.Sleep(20 * time.Second)
		pruefe("Verweis noch gültig", "VERWEIS.example.", "203.0.113.1", 40-0, true)
		time.Sleep(10 * time.Minute)
		q.adresse = "203.0.113.2"
		pruefe("abgelaufen", "verweis.example.", "203.0.113.1", sofortTTL, true)
		pruefe("Erneuerung läuft noch", "verweis.example.", "203.0.113.1", sofortTTL, true)
		time.Sleep(time.Second)
		if q.bau != 1 {
			t.Errorf("%d Erneuerungen", q.bau)
		}
		pruefe("erneuert", "verweis.example.", "203.0.113.2", 59, true)

		time.Sleep(2 * time.Hour)
		pruefe("zu alt", "verweis.example.", "203.0.113.2", 60, false)

		// Eine gescheiterte Erneuerung hält die alte Antwort nicht am Leben.
		time.Sleep(5 * time.Minute)
		q.kaputt = true
		pruefe("Quelle fällt aus", "verweis.example.", "203.0.113.2", sofortTTL, true)
		time.Sleep(time.Second)
		pruefe("danach wieder gewartet", "verweis.example.", "203.0.113.2", 60, false)
		q.kaputt = false

		// Eine gelöschte Domain verschwindet nach der ersten Erneuerung.
		time.Sleep(5 * time.Minute)
		q.rcode = dns.RcodeNameError
		pruefe("gerade gelöscht", "verweis.example.", "203.0.113.2", sofortTTL, true)
		time.Sleep(time.Second)
		pruefe("weg", "verweis.example.", "NXDOMAIN", 0, false)
		q.rcode = dns.RcodeSuccess

		// Ohne Verweis antwortet der Zwischenspeicher selbst, solange es gilt.
		pruefe("ohne Verweis", "a.example.", "203.0.113.2", 60, false)
		pruefe("ohne Verweis gültig", "a.example.", "203.0.113.2", 60, false)
		// Hat der inzwischen etwas Neueres, zählt das.
		time.Sleep(5 * time.Minute)
		s.lager = func(req *dns.Msg) (*dns.Msg, bool) { return q.antwort(req), true }
		pruefe("neuer im Zwischenspeicher", "a.example.", "203.0.113.2", 60, false)
		s.lager = nil

		// Vergessen gilt auch für das Ziel eines Verweises.
		pruefe("neu", "verweis.example.", "203.0.113.2", 60, false)
		pruefe("gemerkt", "verweis.example.", "203.0.113.2", 60, true)
		s.vergiss("Ziel.example")
		pruefe("Ziel vergessen", "verweis.example.", "203.0.113.2", 60, false)
		s.vergiss("")
		pruefe("alles vergessen", "verweis.example.", "203.0.113.2", 60, false)

		q.ttl = 0
		s.vergiss("")
		pruefe("nicht aufheben", "verweis.example.", "203.0.113.2", 0, false)
		pruefe("nicht aufgehoben", "verweis.example.", "203.0.113.2", 0, false)
		q.ttl = 60

		// Eine kurze Zuständigkeit verkürzt nur, was als frisch gilt.
		s.vergiss("")
		q.frist = 20 * time.Second
		pruefe("kurz zuständig", "verweis.example.", "203.0.113.2", 60, false)
		pruefe("noch zuständig", "verweis.example.", "203.0.113.2", 19, true)
		time.Sleep(10 * time.Minute)
		pruefe("Zuständigkeit abgelaufen", "verweis.example.", "203.0.113.2", sofortTTL, true)
		time.Sleep(time.Second)
		q.frist = 0

		z.Load().Einstellungen().DNS.SofortAntworten = false
		pruefe("ausgeschaltet", "verweis.example.", "203.0.113.2", 60, false)
		pruefe("bleibt aus", "verweis.example.", "203.0.113.2", 60, false)
	})
}

func TestSofortPlatz(t *testing.T) {
	s := &Sofort{Zustand: zustand(t)}
	for i := range sofortPlaetze + 50 {
		n := fmt.Sprintf("n%d.example.", i)
		m := new(dns.Msg).SetReply(new(dns.Msg).SetQuestion(n, dns.TypeA))
		m.Answer = []dns.RR{rr(t, n+" 60 IN A 203.0.113.1")}
		if !s.merke(sofortFrage{n, dns.TypeA, false}, m, new(middleware.ResponseMeta)) {
			t.Fatal("nicht gemerkt")
		}
	}
	if n := len(s.da); n > sofortPlaetze || n < sofortPlaetze*8/10 {
		t.Errorf("%d gemerkt", n)
	}
}
