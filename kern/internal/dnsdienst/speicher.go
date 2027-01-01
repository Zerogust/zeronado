package dnsdienst

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/config"
	"github.com/semihalev/sdns/middleware"
	"github.com/semihalev/sdns/middleware/cache"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/regeln"
)

// So lange dürfen laufende Anfragen den abgelösten Speicher noch benutzen.
const speicherNachlauf = 30 * time.Second

// Speicher hüllt den Zwischenspeicher von sdns ein. Der kennt weder Leeren noch
// eine neue Größe. Dafür entsteht hier ein frischer, der den alten ablöst.
type Speicher struct {
	jetzt atomic.Pointer[cache.Cache]
	seit  atomic.Int64
	// sofort darf fehlen.
	sofort *Sofort

	mu  sync.Mutex
	cfg config.Config
	// Diese Verbindungen stellt sdns einmal beim Start her.
	verbinde []func(*cache.Cache)
}

func neuerSpeicher(cfg *config.Config) *Speicher {
	s := &Speicher{cfg: *cfg}
	s.nimm(cache.New(&s.cfg))
	return s
}

func (s *Speicher) nimm(c *cache.Cache) *cache.Cache {
	s.seit.Store(time.Now().Unix())
	if s.sofort != nil { // zählt ab hier mit dem neuen Speicher
		s.sofort.treffer.Store(0)
		s.sofort.alt.Store(0)
	}
	return s.jetzt.Swap(c)
}

func (s *Speicher) merke(f func(*cache.Cache)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.verbinde = append(s.verbinde, f)
	f(s.jetzt.Load())
}

// tausche baut einen neuen Speicher auf. Mit behalten zieht der Inhalt um.
func (s *Speicher) tausche(cfg config.Config, behalten bool) error {
	alt := s.jetzt.Load()
	datei := filepath.Join(cfg.Directory, "cache.snapshot")
	if behalten {
		ctx, stopp := context.WithTimeout(context.Background(), 5*time.Second)
		alt.Persist(ctx)
		stopp()
	} else if err := os.Remove(datei); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err // Sonst wäre der alte Inhalt nach einem Absturz wieder da.
	}
	eigen := cfg // cache.New behält den Zeiger
	c := cache.New(&eigen)
	for _, f := range s.verbinde {
		f(c)
	}
	if behalten {
		c.Restore()
	}
	s.cfg = cfg
	s.nimm(c)
	time.AfterFunc(speicherNachlauf, alt.Stop)
	return nil
}

// Leere vergisst alle Antworten.
func (s *Speicher) Leere() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.tausche(s.cfg, false)
	if s.sofort != nil {
		s.sofort.vergiss("")
	}
	return err
}

// Vergiss entfernt nur die Antworten zu einer Domain, auch bei den
// Nameservern, die sich die Auflösung gemerkt hat.
func (s *Speicher) Vergiss(domain string) {
	if s.sofort != nil {
		defer s.sofort.vergiss(domain)
	}
	alle := []middleware.Purger{s}
	if p := middleware.GlobalPipeline(); p != nil {
		alle = p.Purgers()
	}
	for _, typ := range []uint16{dns.TypeA, dns.TypeAAAA, dns.TypeHTTPS, dns.TypeSVCB, dns.TypeCNAME, dns.TypeNS, dns.TypeSOA, dns.TypeMX, dns.TypeTXT, dns.TypeSRV, dns.TypePTR, dns.TypeCAA, dns.TypeDS, dns.TypeDNSKEY} {
		for _, p := range alle {
			p.Purge(dns.Question{Name: dns.Fqdn(domain), Qtype: typ, Qclass: dns.ClassINET})
		}
	}
}

// Setze übernimmt geänderte Einstellungen ohne Neustart.
func (s *Speicher) Setze(d *einstellungen.DNS) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.CacheSize == d.Speicher && s.cfg.ServeStale == d.AlteAntworten {
		return nil
	}
	cfg := s.cfg
	cfg.CacheSize, cfg.ServeStale = d.Speicher, d.AlteAntworten
	return s.tausche(cfg, true)
}

// SpeicherStand ist für die Anzeige gedacht.
type SpeicherStand struct {
	Eintraege  int   `json:"eintraege"`
	Platz      int   `json:"platz"`
	Treffer    int64 `json:"treffer"`
	Fehlt      int64 `json:"fehlt"`
	Vorab      int64 `json:"vorab"`      // vor dem Ablauf erneuert
	Sofort     int64 `json:"sofort"`     // abgelaufen beantwortet, danach erneuert
	Verdraengt int64 `json:"verdraengt"` // aus Platzmangel entfernt
	Seit       int64 `json:"seit"`
}

func (s *Speicher) Stand() SpeicherStand {
	s.mu.Lock()
	platz := s.cfg.CacheSize
	s.mu.Unlock()
	w := s.jetzt.Load().Stats()
	n := func(k string) int64 { x, _ := w[k].(int64); return x }
	da, _ := w["positive_size"].(int)
	var sofort int64
	if s.sofort != nil {
		sofort = s.sofort.alt.Load()
	}
	return SpeicherStand{Eintraege: da, Platz: platz, Sofort: sofort, Treffer: n("hits") + s.sofortTreffer(), Fehlt: n("misses"), Vorab: n("prefetches"), Verdraengt: n("evictions"), Seit: s.seit.Load()}
}

// sofortTreffer zählt, was gar nicht erst beim Zwischenspeicher ankam.
func (s *Speicher) sofortTreffer() int64 {
	if s.sofort == nil {
		return 0
	}
	return s.sofort.treffer.Load() + s.sofort.alt.Load()
}

// Ab hier reicht der Speicher alles weiter, was sdns von ihm erwartet.

func (s *Speicher) Name() string        { return "cache" }
func (s *Speicher) InlineBarrier() bool { return s.jetzt.Load().InlineBarrier() }
func (s *Speicher) ServeDNS(ctx context.Context, ch *middleware.Chain) {
	s.jetzt.Load().ServeDNS(ctx, ch)
}
func (s *Speicher) Purge(q dns.Question)        { s.jetzt.Load().Purge(q) }
func (s *Speicher) Restore()                    { s.jetzt.Load().Restore() }
func (s *Speicher) Persist(ctx context.Context) { s.jetzt.Load().Persist(ctx) }
func (s *Speicher) Stop()                       { s.jetzt.Load().Stop() }
func (s *Speicher) Store() middleware.Store     { return lager{s} }
func (s *Speicher) SetQueryer(q middleware.Queryer) {
	s.merke(func(c *cache.Cache) { c.SetQueryer(q) })
}
func (s *Speicher) SetPrefetchQueryer(q middleware.Queryer) {
	s.merke(func(c *cache.Cache) { c.SetPrefetchQueryer(q) })
}
func (s *Speicher) SetDNSSECCryptoLimiter(l middleware.DNSSECCryptoLimiter) {
	s.merke(func(c *cache.Cache) { c.SetDNSSECCryptoLimiter(l) })
}
func (s *Speicher) SetSidecarPolicy(p middleware.SidecarPolicyProvider) {
	s.merke(func(c *cache.Cache) { c.SetSidecarPolicy(p) })
}
func (s *Speicher) SetTrustAnchors(f func() []dns.RR) {
	s.merke(func(c *cache.Cache) { c.SetTrustAnchors(f) })
}

// lager bekommt die Auflösung für ihre Hilfsanfragen. Es zeigt immer auf den
// gerade gültigen Speicher.
type lager struct{ s *Speicher }

func (l lager) store() *cache.Store {
	x, _ := l.s.jetzt.Load().Store().(*cache.Store)
	return x
}
func (l lager) Get(r *dns.Msg) (*dns.Msg, bool) { return l.store().Get(r) }
func (l lager) GetWithContext(ctx context.Context, r *dns.Msg) (*dns.Msg, bool) {
	return l.store().GetWithContext(ctx, r)
}
func (l lager) SetFromResponse(m *dns.Msg, cd bool, bis time.Time) {
	l.store().SetFromResponse(m, cd, bis)
}
func (l lager) SetFromResponseWithCut(m *dns.Msg, cd bool, cut middleware.Lease) {
	l.store().SetFromResponseWithCut(m, cd, cut)
}
func (l lager) RecordZoneFailure(q dns.Question, zone string) { l.store().RecordZoneFailure(q, zone) }
func (l lager) ClearZoneFailure(q dns.Question, zone string)  { l.store().ClearZoneFailure(q, zone) }

var (
	_ middleware.ContextStore              = lager{}
	_ middleware.CutStore                  = lager{}
	_ middleware.ResolutionFailureStore    = lager{}
	_ middleware.Purger                    = (*Speicher)(nil)
	_ middleware.InlineBarrier             = (*Speicher)(nil)
	_ middleware.StoreProvider             = (*Speicher)(nil)
	_ middleware.QueryerSetter             = (*Speicher)(nil)
	_ middleware.PrefetchQueryerSetter     = (*Speicher)(nil)
	_ middleware.DNSSECCryptoLimiterSetter = (*Speicher)(nil)
	_ middleware.SidecarPolicySetter       = (*Speicher)(nil)
	_ middleware.TrustAnchorSetter         = (*Speicher)(nil)
	_ middleware.Restorer                  = (*Speicher)(nil)
	_ middleware.Persister                 = (*Speicher)(nil)
)

// haltbar steht hinter dem Speicher und begrenzt, wie lange der und die Geräte
// sich eine Antwort merken.
type haltbar struct {
	zustand *atomic.Pointer[regeln.Zustand]
}

func (h *haltbar) Name() string     { return "haltbar" }
func (h *haltbar) ClientOnly() bool { return false }

func (h *haltbar) ServeDNS(ctx context.Context, ch *middleware.Chain) {
	d := &h.zustand.Load().Einstellungen().DNS
	if d.MerkenMin == 0 && d.MerkenMax == 0 || ch.Writer.Internal() {
		ch.Next(ctx)
		return
	}
	vorher := ch.Writer
	ch.Writer = &haltbarSchreiber{ResponseWriter: vorher, von: uint32(d.MerkenMin), bis: uint32(d.MerkenMax)}
	defer func() { ch.Writer = vorher }()
	ch.Next(ctx)
}

type haltbarSchreiber struct {
	middleware.ResponseWriter
	von, bis uint32
}

func (h *haltbarSchreiber) WriteMsg(m *dns.Msg) error {
	if m.Rcode != dns.RcodeSuccess || len(m.Answer) == 0 {
		return h.ResponseWriter.WriteMsg(m)
	}
	k := m.Copy() // Andere können dieselbe Antwort noch halten.
	for _, rr := range k.Answer {
		t := &rr.Header().Ttl
		*t = max(*t, h.von)
		if h.bis > 0 {
			*t = min(*t, h.bis)
		}
	}
	return h.ResponseWriter.WriteMsg(k)
}

func (h *haltbarSchreiber) Write(b []byte) (int, error) {
	m := new(dns.Msg)
	if err := m.Unpack(b); err != nil {
		return 0, err
	}
	return len(b), h.WriteMsg(m)
}
