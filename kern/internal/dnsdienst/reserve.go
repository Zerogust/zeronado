package dnsdienst

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/middleware"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/regeln"
)

const (
	// Scheitern so viele verschiedene Domains in Folge, liegt es wohl nicht an
	// ihnen, sondern am eigenen Auflösen. Ist es gestört, wird kürzer gewartet,
	// aber weiter jedes Mal probiert.
	stoerungAb      = 5
	stoerungWarten  = 300 * time.Millisecond
	jedeVolleProbe  = 10
	anbieterWarten  = 3 * time.Second
	maxUDPAntwort   = 1232
	groessterPuffer = dns.MaxMsgSize
)

// Reserve steht direkt vor der eigenen Auflösung. Scheitert die, fragt sie
// beim ersten erreichbaren Anbieter nach.
type Reserve struct {
	Zustand *atomic.Pointer[regeln.Zustand]
	// Wurzeln ist nur für Tests gesetzt, sonst gelten die des Systems.
	Wurzeln *x509.CertPool
	zuletzt atomic.Int64
	leitung leitungen
	fern    fernwege

	mu       sync.Mutex
	kaputt   map[string]bool // Domains, die seit der letzten Antwort scheiterten
	fehler   atomic.Uint32   // deren Zahl
	versuche atomic.Uint32   // Anfragen während der Störung
	probe    eigeneProbe
	warm     warm
}

// Zuletzt ist der Zeitpunkt des letzten Einsatzes, sonst die Nullzeit.
func (r *Reserve) Zuletzt() time.Time {
	if s := r.zuletzt.Load(); s != 0 {
		return time.Unix(s, 0)
	}
	return time.Time{}
}

func (r *Reserve) Name() string { return "reserve" }

// ClientOnly ist falsch, damit im Anbieter-Betrieb auch das Vorladen über den
// Anbieter läuft. Sonst bleiben eigene Hilfsanfragen beim eigenen Weg.
func (r *Reserve) ClientOnly() bool { return false }

// Gestoert meldet, ob das Auflösen gerade durchgehend scheitert, im
// Anbieter-Betrieb das beim Anbieter. Darüber entscheidet die eigene Probe.
// Nur solange es noch keine gab, zählen die Anfragen der Geräte.
func (r *Reserve) Gestoert() bool {
	if l := r.probe.lage.Load(); l != lageOffen {
		return l == lageGestoert
	}
	return r.fehler.Load() >= stoerungAb
}

// scheitert merkt sich eine Domain ohne Antwort. Eine einzelne kaputte Domain
// zählt auch dann nur einmal, wenn ein Gerät ständig nach ihr fragt.
func (r *Reserve) scheitert(req *dns.Msg) {
	if len(req.Question) != 1 || !req.RecursionDesired {
		return // Ohne den Wunsch nach Auflösung lehnt sdns selbst ab.
	}
	t := dns.SplitDomainName(strings.ToLower(req.Question[0].Name))
	haupt := strings.Join(t[max(0, len(t)-2):], ".")
	r.mu.Lock()
	if r.kaputt == nil {
		r.kaputt = map[string]bool{}
	}
	if len(r.kaputt) < stoerungAb {
		r.kaputt[haupt] = true
	}
	n := len(r.kaputt)
	r.fehler.Store(uint32(n))
	r.mu.Unlock()
	if n >= stoerungAb {
		r.PruefeBald()
	}
}

func (r *Reserve) gelingt() {
	if r.fehler.Load() == 0 {
		return
	}
	r.mu.Lock()
	clear(r.kaputt)
	r.fehler.Store(0)
	r.mu.Unlock()
}

func (r *Reserve) ServeDNS(ctx context.Context, ch *middleware.Chain) {
	e := r.Zustand.Load().Einstellungen()
	a := e.Aufloesung
	var anbieter []einstellungen.Anbieter
	for _, x := range a.Anbieter {
		if x.An {
			anbieter = append(anbieter, x)
		}
	}
	allein := a.Modus == einstellungen.ModusAnbieter
	if !allein && (a.Modus == einstellungen.ModusSelbst || len(anbieter) == 0 || ch.Writer.Internal()) {
		setzeWeg(ctx, WegSelbst)
		if ch.Writer.Internal() {
			ch.Next(ctx)
			return
		}
		r.schauZu(ctx, ch)
		return
	}
	ctx, req := ch.Materialize(ctx)
	if req == nil {
		return
	}

	if allein {
		// Zonentransfers und Ähnliches lehnt der nächste Baustein ab.
		if q := req.Question; len(q) != 1 || q[0].Qclass != dns.ClassINET || q[0].Qtype == dns.TypeANY || q[0].Qtype == dns.TypeAXFR || q[0].Qtype == dns.TypeIXFR {
			ch.Next(ctx)
			return
		}
		setzeWeg(ctx, WegAnbieter)
		intern := ch.Writer.Internal()
		for _, x := range anbieter {
			if m, err := r.frage(ctx, x, req); err == nil {
				if !intern {
					r.gelingt()
				}
				_ = ch.Writer.WriteMsg(m)
				return
			}
		}
		if !intern && !errors.Is(ctx.Err(), context.Canceled) {
			r.scheitert(req)
		}
		ch.CancelWithRcode(dns.RcodeServerFailure, false)
		return
	}

	if l := r.wettlaufAnbieter(req, e, anbieter); len(l) > 0 {
		r.wettlauf(ctx, ch, req, l)
		return
	}

	warten := time.Duration(a.WartezeitMS) * time.Millisecond
	if r.Gestoert() && r.versuche.Add(1)%jedeVolleProbe != 0 {
		warten = min(warten, stoerungWarten)
	}
	vorher := ch.Writer
	h := &halter{ResponseWriter: vorher, ctx: ctx}
	ch.Writer = h
	eigen, stopp := context.WithTimeout(ctx, warten)
	func() {
		defer func() { ch.Writer = vorher; stopp() }()
		ch.Next(eigen)
	}()

	if vorher.Written() {
		// Auch "gibt es nicht" und eine abgelehnte Fälschung sind Antworten.
		r.gelingt()
		setzeWeg(ctx, WegSelbst)
		return
	}
	if ch.Handoff() || ctx.Err() != nil && h.gehalten == nil {
		return
	}
	r.scheitert(req)

	for _, x := range anbieter {
		m, err := r.frage(ctx, x, req)
		if err != nil {
			continue
		}
		setzeWeg(ctx, WegReserve)
		r.zuletzt.Store(time.Now().Unix())
		_ = vorher.WriteMsg(m)
		return
	}
	setzeWeg(ctx, WegSelbst)
	if h.gehalten != nil {
		_ = vorher.WriteMsg(h.gehalten)
		return
	}
	ch.CancelWithRcode(dns.RcodeServerFailure, false)
}

// schauZu löst ohne Reserve auf und merkt sich nur, ob es klappt.
func (r *Reserve) schauZu(ctx context.Context, ch *middleware.Chain) {
	vorher := ch.Writer
	h := &zuschauer{ResponseWriter: vorher, ctx: ctx}
	ch.Writer = h
	defer func() { ch.Writer = vorher }()
	ch.Next(ctx)
	if h.gut {
		r.gelingt()
	} else if h.schlecht && !errors.Is(ctx.Err(), context.Canceled) {
		if req := ch.Request.Msg(); req != nil {
			r.scheitert(req)
		}
	}
}

type zuschauer struct {
	middleware.ResponseWriter
	ctx           context.Context //nolint:containedctx // lebt nur für eine Anfrage
	gut, schlecht bool
}

func (z *zuschauer) WriteMsg(m *dns.Msg) error {
	z.schlecht = m.Rcode == dns.RcodeServerFailure && !middleware.IsValidationFailureResponse(z.ctx, m)
	z.gut = !z.schlecht
	return z.ResponseWriter.WriteMsg(m)
}

var errAnbieter = errors.New("Anbieter konnte nicht antworten")

// frage stellt genau die Frage des Geräts, ohne dessen Zusatzangaben wie
// Adresse oder Cookies.
func (r *Reserve) frage(ctx context.Context, x einstellungen.Anbieter, req *dns.Msg) (*dns.Msg, error) {
	f := new(dns.Msg)
	f.SetQuestion(req.Question[0].Name, req.Question[0].Qtype)
	f.Question[0].Qclass = req.Question[0].Qclass
	f.CheckingDisabled = req.CheckingDisabled
	f.SetEdns0(maxUDPAntwort, true)
	if x.Klartext {
		return r.frageOffen(ctx, x, f, req)
	}
	ctx, stopp := context.WithTimeout(ctx, anbieterWarten)
	defer stopp()
	m, err := r.verschluesselt(ctx, x, f)
	if err != nil {
		return nil, err
	}
	r.warm.merke(x)
	return nimmAn(m, f, req)
}

// verschluesselt nimmt den eingestellten Weg. Kommt UDP nicht durch, geht es
// beim selben Anbieter über TCP weiter, nie unverschlüsselt.
func (r *Reserve) verschluesselt(ctx context.Context, x einstellungen.Anbieter, f *dns.Msg) (*dns.Msg, error) {
	cfg := &tls.Config{ServerName: x.TLSName, MinVersion: tls.VersionTLS12, RootCAs: r.Wurzeln}
	if y := ueberTCP(x); y != x {
		name := fernName(x)
		if !r.fern.udpRuht(name) {
			m, err := r.fern.frage(ctx, x, cfg.Clone(), f.Copy())
			if err == nil {
				r.fern.merkeUDP(name, true)
				return m, nil
			}
			if errors.Is(err, errAnbieter) || errors.Is(ctx.Err(), context.Canceled) {
				return nil, err
			}
			r.fern.merkeUDP(name, false)
		}
		x = y
	}
	if x.Protokoll == einstellungen.ProtHTTPS {
		return r.fern.frage(ctx, x, cfg, f.Copy())
	}
	return r.leitung.frage(ctx, &dns.Client{Net: "tcp-tls", UDPSize: groessterPuffer, TLSConfig: cfg}, f, x.Adresse)
}

// OhneUDP meldet, ob ein Anbieter mit QUIC oder HTTP/3 gerade ersatzweise über
// TCP gefragt wird.
func (r *Reserve) OhneUDP(x einstellungen.Anbieter) bool { return r.fern.udpRuht(fernName(x)) }

// frageOffen fragt ohne Verschlüsselung und wiederholt gekürzte Antworten
// über TCP.
func (r *Reserve) frageOffen(ctx context.Context, x einstellungen.Anbieter, f, req *dns.Msg) (*dns.Msg, error) {
	ctx, stopp := context.WithTimeout(ctx, anbieterWarten)
	defer stopp()
	m, _, err := (&dns.Client{Net: "udp", UDPSize: maxUDPAntwort}).ExchangeContext(ctx, f, x.Adresse)
	if err == nil && m.Truncated {
		m, _, err = (&dns.Client{Net: "tcp"}).ExchangeContext(ctx, f, x.Adresse)
	}
	if err != nil {
		return nil, err
	}
	return nimmAn(m, f, req)
}

func nimmAn(m, f, req *dns.Msg) (*dns.Msg, error) {
	if m.Rcode != dns.RcodeSuccess && m.Rcode != dns.RcodeNameError || m.Truncated {
		return nil, errAnbieter
	}
	if len(m.Question) != 1 || m.Question[0] != f.Question[0] {
		return nil, errAnbieter
	}
	m.Id = req.Id
	m.RecursionDesired = req.RecursionDesired
	m.CheckingDisabled = req.CheckingDisabled
	// Hier wurde nichts selbst geprüft, also wird es auch nicht behauptet.
	m.AuthenticatedData = false
	return m, nil
}

// halter hält eine gescheiterte Antwort zurück, bis die Reserve gefragt ist.
type halter struct {
	middleware.ResponseWriter
	ctx      context.Context //nolint:containedctx // lebt nur für eine Anfrage
	gehalten *dns.Msg
}

func (h *halter) WriteMsg(m *dns.Msg) error {
	if m.Rcode == dns.RcodeServerFailure && !middleware.IsValidationFailureResponse(h.ctx, m) {
		h.gehalten = m
		return nil
	}
	return h.ResponseWriter.WriteMsg(m)
}

func (h *halter) Write(b []byte) (int, error) {
	m := new(dns.Msg)
	if err := m.Unpack(b); err != nil {
		return 0, err
	}
	return len(b), h.WriteMsg(m)
}

// Written meldet auch eine zurückgehaltene Antwort, damit kein weiterer
// Baustein noch einmal antwortet.
func (h *halter) Written() bool { return h.gehalten != nil || h.ResponseWriter.Written() }

// leitungen hält kurz unbenutzte Verbindungen offen. Der Aufbau über TLS
// dauert länger als die Anfrage selbst.
type leitungen struct {
	mu   sync.Mutex
	frei map[string][]ruhend
}

type ruhend struct {
	c    *dns.Conn
	seit time.Time
}

const (
	ruheDauer  = 8 * time.Second
	maxRuhende = 4
)

func (l *leitungen) nimm(schluessel string) *dns.Conn {
	l.mu.Lock()
	defer l.mu.Unlock()
	for {
		v := l.frei[schluessel]
		if len(v) == 0 {
			return nil
		}
		x := v[len(v)-1]
		l.frei[schluessel] = v[:len(v)-1]
		if time.Since(x.seit) < ruheDauer {
			return x.c
		}
		_ = x.c.Close()
	}
}

func (l *leitungen) gib(schluessel string, c *dns.Conn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.frei == nil {
		l.frei = map[string][]ruhend{}
	}
	if len(l.frei[schluessel]) >= maxRuhende {
		_ = c.Close()
		return
	}
	l.frei[schluessel] = append(l.frei[schluessel], ruhend{c, time.Now()})
}

func (l *leitungen) frage(ctx context.Context, c *dns.Client, f *dns.Msg, adresse string) (*dns.Msg, error) {
	schluessel := adresse + "#" + c.TLSConfig.ServerName
	// Eine ruhende Verbindung kann der Anbieter inzwischen geschlossen haben,
	// dann zählt der Versuch mit einer neuen.
	if v := l.nimm(schluessel); v != nil {
		if m, _, err := c.ExchangeWithConnContext(ctx, f, v); err == nil {
			l.gib(schluessel, v)
			return m, nil
		}
		_ = v.Close()
	}
	v, err := c.DialContext(ctx, adresse)
	if err != nil {
		return nil, err
	}
	m, _, err := c.ExchangeWithConnContext(ctx, f, v)
	if err != nil {
		_ = v.Close()
		return nil, err
	}
	l.gib(schluessel, v)
	return m, nil
}
