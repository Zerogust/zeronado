package dnsdienst

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/middleware"

	"dnsblocker/internal/regeln"
)

const (
	// So lange nach dem Ablauf gilt eine Antwort noch als brauchbar.
	sofortNachlauf = time.Hour
	// Kurz, damit ein Gerät mit einer veralteten Adresse gleich noch einmal
	// fragt und dann die neue bekommt.
	sofortTTL      = 5
	sofortPlaetze  = 10_000
	sofortGroesste = 4096
	sofortParallel = 128 // Große Seiten fragen Dutzende Namen auf einmal.
	sofortFrist    = 10 * time.Second
)

// Sofort steht vor dem Zwischenspeicher. Der lässt Geräte warten, sobald eine
// Antwort abgelaufen ist, und setzt Verweise auf andere Namen jedes Mal neu
// zusammen. Sofort merkt sich die fertige Antwort, gibt sie auch kurz nach dem
// Ablauf heraus und erneuert sie danach im Hintergrund.
type Sofort struct {
	Zustand *atomic.Pointer[regeln.Zustand]

	kette  middleware.Queryer
	lager  func(*dns.Msg) (*dns.Msg, bool) // liest den Zwischenspeicher
	mu     sync.Mutex
	da     map[sofortFrage]*sofortAntwort
	laeuft atomic.Int32

	treffer atomic.Int64 // noch gültig
	alt     atomic.Int64 // abgelaufen, wird erneuert
}

type sofortFrage struct {
	name string
	typ  uint16
	cd   bool
}

type sofortAntwort struct {
	verpackt []byte
	kette    bool      // enthält Verweise
	bis      time.Time // Ablauf
	ende     time.Time // danach unbrauchbar
	// erneuert sperrt eine zweite Erneuerung. Nach einer gescheiterten bleibt
	// es gesetzt, dann warten Geräte wieder auf eine frische Antwort.
	erneuert    atomic.Bool
	gescheitert atomic.Bool
}

func (s *Sofort) Name() string { return "sofort" }

// ClientOnly hält eigene Hilfsanfragen heraus, sonst erneuerte sich eine alte
// Antwort aus sich selbst.
func (s *Sofort) ClientOnly() bool { return true }

// SetQueryer bekommt beim Start die Kette für eigene Anfragen.
func (s *Sofort) SetQueryer(q middleware.Queryer) { s.kette = q }

func (s *Sofort) ServeDNS(ctx context.Context, ch *middleware.Chain) {
	if !s.Zustand.Load().Einstellungen().DNS.SofortAntworten || ch.Writer.Internal() {
		ch.Next(ctx)
		return
	}
	ctx, req := ch.Materialize(ctx)
	if req == nil {
		return
	}
	k, ok := sofortSchluessel(req)
	if !ok {
		ch.Next(ctx)
		return
	}
	jetzt := time.Now()
	s.mu.Lock()
	a := s.da[k]
	s.mu.Unlock()
	if a != nil {
		if jetzt.Before(a.bis) {
			if !a.kette { // Das kann der Zwischenspeicher genauso gut.
				ch.Next(ctx)
				return
			}
			if m := a.fuer(req, uint32(a.bis.Sub(jetzt)/time.Second), false); m != nil {
				s.treffer.Add(1)
				_ = ch.Writer.WriteMsg(m)
				ch.Cancel()
				return
			}
		} else if jetzt.Before(a.ende) && !a.gescheitert.Load() && !s.frischDa(req, k.typ) {
			if m := a.fuer(req, sofortTTL, true); m != nil && s.erneuere(k, a, req) {
				s.alt.Add(1)
				_ = ch.Writer.WriteMsg(m)
				ch.Cancel()
				return
			}
		}
	}

	meta := middleware.ResponseMetaFrom(ctx)
	if meta == nil {
		meta = new(middleware.ResponseMeta)
		ctx = middleware.WithResponseMeta(ctx, meta)
	}
	vorher := ch.Writer
	w := &mitleser{ResponseWriter: vorher}
	ch.Writer = w
	defer func() { ch.Writer = vorher }()
	ch.Next(ctx)
	if w.m != nil {
		s.merke(k, w.m, meta)
	}
}

// frischDa meldet, ob der Zwischenspeicher inzwischen etwas Neueres hat, etwa
// weil er eine beliebte Domain vor dem Ablauf erneuert hat.
func (s *Sofort) frischDa(req *dns.Msg, typ uint16) bool {
	if s.lager == nil {
		return false
	}
	m, ok := s.lager(req)
	return ok && m != nil && vollstaendig(m, typ)
}

// erneuere fragt im Hintergrund nach. Falsch heißt, dass es gerade nicht geht.
func (s *Sofort) erneuere(k sofortFrage, a *sofortAntwort, req *dns.Msg) bool {
	if s.kette == nil {
		return false
	}
	if !a.erneuert.CompareAndSwap(false, true) {
		return true // läuft schon
	}
	if s.laeuft.Add(1) > sofortParallel {
		s.laeuft.Add(-1)
		a.erneuert.Store(false)
		return false
	}
	f := new(dns.Msg).SetQuestion(req.Question[0].Name, k.typ)
	f.CheckingDisabled = k.cd
	f.SetEdns0(maxUDPAntwort, true)
	go func() {
		defer s.laeuft.Add(-1)
		meta := new(middleware.ResponseMeta)
		ctx, stopp := context.WithTimeout(middleware.WithResponseMeta(context.Background(), meta), sofortFrist)
		defer stopp()
		m, err := s.kette.Query(ctx, f)
		if err != nil || m == nil || m.Rcode != dns.RcodeSuccess && m.Rcode != dns.RcodeNameError {
			a.gescheitert.Store(true)
			return
		}
		if !s.merke(k, m, meta) {
			// Die Domain gibt es nicht mehr oder die Antwort darf niemand
			// aufheben. Die alte ist damit überholt.
			s.mu.Lock()
			if s.da[k] == a {
				delete(s.da, k)
			}
			s.mu.Unlock()
		}
	}()
	return true
}

// merke hebt eine vollständige Antwort auf.
func (s *Sofort) merke(k sofortFrage, m *dns.Msg, meta *middleware.ResponseMeta) bool {
	if m.Rcode != dns.RcodeSuccess || m.Truncated || !vollstaendig(m, k.typ) {
		return false
	}
	jetzt := time.Now()
	ttl, ablauf := uint32(86400), jetzt.Add(48*time.Hour)
	a := new(sofortAntwort)
	for _, teil := range [][]dns.RR{m.Answer, m.Ns} {
		for _, rr := range teil {
			switch x := rr.(type) {
			case *dns.RRSIG:
				if t := time.Unix(int64(x.Expiration), 0); t.Before(ablauf) {
					ablauf = t
				}
				continue
			case *dns.CNAME:
				a.kette = true
			case *dns.SOA:
				ttl = min(ttl, x.Minttl)
			}
			ttl = min(ttl, rr.Header().Ttl)
		}
	}
	if d := &s.Zustand.Load().Einstellungen().DNS; len(m.Answer) > 0 && ttl > 0 {
		ttl = max(ttl, uint32(d.MerkenMin))
		if d.MerkenMax > 0 {
			ttl = min(ttl, uint32(d.MerkenMax))
		}
	}
	if ttl == 0 {
		return false
	}
	a.bis = frueher(jetzt.Add(time.Duration(ttl)*time.Second), ablauf)
	// Wie lange der Server einer Domain zuständig ist, begrenzt nur, was als
	// frisch gilt. Bei vielen großen Seiten sind das wenige Minuten. Eine
	// überholte Antwort ersetzt schon die erste Erneuerung.
	if rest, begrenzt := meta.Cut().Remaining(jetzt); begrenzt {
		a.bis = frueher(a.bis, jetzt.Add(rest))
	}
	// Eine abgelaufene Unterschrift darf dagegen keine Antwort überleben.
	a.ende = frueher(a.bis.Add(sofortNachlauf), ablauf)
	if !a.bis.After(jetzt) {
		return false
	}

	kopie := *m
	kopie.Extra, kopie.Compress = nil, true
	b, err := kopie.Pack()
	if err != nil || len(b) > sofortGroesste {
		return false
	}
	a.verpackt = b
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.da == nil {
		s.da = map[sofortFrage]*sofortAntwort{}
	}
	if _, da := s.da[k]; !da && len(s.da) >= sofortPlaetze {
		s.schaffePlatz(jetzt)
	}
	s.da[k] = a
	return true
}

// schaffePlatz entfernt Unbrauchbares und, wenn das nicht reicht, ein Zehntel
// in zufälliger Reihenfolge.
func (s *Sofort) schaffePlatz(jetzt time.Time) {
	for k, a := range s.da {
		if !jetzt.Before(a.ende) {
			delete(s.da, k)
		}
	}
	for k := range s.da {
		if len(s.da) < sofortPlaetze*9/10 {
			return
		}
		delete(s.da, k)
	}
}

// vergiss entfernt eine Domain, auch als Ziel eines Verweises. Ohne Namen
// entfernt es alles.
func (s *Sofort) vergiss(domain string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if domain == "" {
		clear(s.da)
		return
	}
	name := strings.ToLower(dns.Fqdn(domain))
	for k, a := range s.da {
		weg := k.name == name
		if m := new(dns.Msg); !weg && a.kette && m.Unpack(a.verpackt) == nil {
			for _, rr := range m.Answer {
				weg = weg || strings.EqualFold(rr.Header().Name, name)
			}
		}
		if weg {
			delete(s.da, k)
		}
	}
}

// fuer macht aus dem Gemerkten die Antwort auf eine Frage.
func (a *sofortAntwort) fuer(req *dns.Msg, ttl uint32, alt bool) *dns.Msg {
	m := new(dns.Msg)
	if m.Unpack(a.verpackt) != nil {
		return nil
	}
	ad := m.AuthenticatedData && !req.CheckingDisabled
	m.SetReply(req)
	m.RecursionAvailable, m.AuthenticatedData, m.Compress = true, ad, true
	for _, teil := range [][]dns.RR{m.Answer, m.Ns} {
		for _, rr := range teil {
			rr.Header().Ttl = max(ttl, 1)
		}
	}
	if o := req.IsEdns0(); o != nil {
		m.SetEdns0(o.UDPSize(), o.Do())
		if alt {
			x := m.IsEdns0()
			x.Option = append(x.Option, &dns.EDNS0_EDE{InfoCode: dns.ExtendedErrorCodeStaleAnswer})
		}
	}
	return m
}

func sofortSchluessel(req *dns.Msg) (sofortFrage, bool) {
	if len(req.Question) != 1 || !req.RecursionDesired {
		return sofortFrage{}, false
	}
	q := req.Question[0]
	switch q.Qtype {
	case dns.TypeANY, dns.TypeAXFR, dns.TypeIXFR, dns.TypeRRSIG:
		return sofortFrage{}, false
	}
	if q.Qclass != dns.ClassINET {
		return sofortFrage{}, false
	}
	if o := req.IsEdns0(); o != nil {
		for _, x := range o.Option {
			if x.Option() == dns.EDNS0SUBNET {
				return sofortFrage{}, false // Antwort gilt nur für ein Netz
			}
		}
	}
	return sofortFrage{strings.ToLower(q.Name), q.Qtype, req.CheckingDisabled}, true
}

// vollstaendig meldet, ob eine Antwort das Gefragte enthält oder belegt, dass
// es das nicht gibt. Ein Verweis ohne sein Ziel reicht nicht.
func vollstaendig(m *dns.Msg, typ uint16) bool {
	for _, rr := range m.Answer {
		if rr.Header().Rrtype == typ {
			return true
		}
	}
	for _, rr := range m.Ns {
		if rr.Header().Rrtype == dns.TypeSOA {
			return true
		}
	}
	return false
}

func frueher(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// mitleser behält die Antwort, die vorbeikommt.
type mitleser struct {
	middleware.ResponseWriter
	m *dns.Msg
}

func (w *mitleser) WriteMsg(m *dns.Msg) error {
	w.m = m.Copy() // Weiter vorn wird sie noch verändert.
	return w.ResponseWriter.WriteMsg(m)
}

func (w *mitleser) Write(b []byte) (int, error) {
	m := new(dns.Msg)
	if err := m.Unpack(b); err != nil {
		return 0, err
	}
	return len(b), w.WriteMsg(m)
}
