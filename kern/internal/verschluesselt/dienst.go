package verschluesselt

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
)

// Frage beantwortet eine Anfrage. Die Kennung ist leer, wenn das Gerät nur über
// ein erlaubtes Netz darf.
type Frage func(ctx context.Context, ip netip.Addr, kennung string, m *dns.Msg) (*dns.Msg, error)

const (
	maxAnfrage     = 4096 // Bytes, echte Anfragen bleiben unter 500
	maxVerbindung  = 1000 // je Port
	maxJeIP        = 64
	maxGleichzeitg = 16 // Anfragen je DoT- oder QUIC-Verbindung

	zeitAntwort = 10 * time.Second
	zeitEinzeln = 5 * time.Second // Handschlag und Übertragung einer Nachricht
	zeitLeer    = time.Minute     // so lange darf eine DoT-Verbindung ruhen
)

// Dienst nimmt die verschlüsselten Anfragen an.
type Dienst struct {
	frage  Frage
	zert   *zertifikate
	stand  atomic.Pointer[stand]
	grenze grenze

	anfragen, abgelehnt atomic.Uint64

	mu               sync.Mutex
	e                Einstellungen
	doh, dot, h3, dq tor
	geaendert        chan struct{} // wird bei jeder Änderung geschlossen und ersetzt
}

// tor ist der Stand eines Ports.
type tor struct {
	laeuft bool
	fehler string
}

// Neu legt den Dienst an, ausgeschaltet. ordner nimmt die automatisch geholten
// Zertifikate auf.
func Neu(ordner string, frage Frage) *Dienst {
	d := &Dienst{frage: frage, zert: &zertifikate{ordner: ordner}, geaendert: make(chan struct{}), e: Vorgabe()}
	d.stand.Store(d.e.stand())
	return d
}

// Setze übernimmt geprüfte Einstellungen, auch im laufenden Betrieb.
// Entfernte Kennungen gelten ab der nächsten Anfrage nicht mehr.
func (d *Dienst) Setze(e Einstellungen) error {
	if err := e.Pruefe(); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.e = e
	d.stand.Store(e.stand())
	d.zert.setze(e.Name, e.Zertifikat)
	close(d.geaendert)
	d.geaendert = make(chan struct{})
	return nil
}

// TLS liefert die Einstellungen für den HTTPS-Port der Weboberfläche. Sie
// folgen jedem späteren Wechsel des Zertifikats und gelten auch, wenn der
// Zugang für unterwegs aus ist.
func (d *Dienst) TLS() *tls.Config { return d.zert.tls("h2", "http/1.1") }

// Zustand ist der Stand für die Oberfläche.
type Zustand struct {
	DoH bool `json:"doh"`
	DoT bool `json:"dot"`
	// HTTP3 und DoQ laufen über UDP auf denselben Ports.
	HTTP3 bool `json:"h3"`
	DoQ   bool `json:"doq"`
	// Anfragen und Abgelehnt zählen seit dem Start.
	Anfragen   uint64    `json:"anfragen"`
	Abgelehnt  uint64    `json:"abgelehnt"`
	Fehler     string    `json:"fehler"`
	Zertifikat ZertStand `json:"zertifikat"`
}

func (d *Dienst) Zustand() Zustand {
	d.mu.Lock()
	defer d.mu.Unlock()
	f := strings.Join(slices.DeleteFunc([]string{d.doh.fehler, d.dot.fehler, d.h3.fehler, d.dq.fehler}, func(s string) bool { return s == "" }), "\n")
	return Zustand{DoH: d.doh.laeuft, DoT: d.dot.laeuft, HTTP3: d.h3.laeuft, DoQ: d.dq.laeuft, Anfragen: d.anfragen.Load(), Abgelehnt: d.abgelehnt.Load(), Fehler: f, Zertifikat: d.zert.stand()}
}

// Laufe bedient die Ports, bis ctx endet. Fehler stehen im Zustand, danach
// folgt alle 30 Sekunden ein neuer Versuch.
func (d *Dienst) Laufe(ctx context.Context) {
	var fertig sync.WaitGroup
	quic := func(e *Einstellungen, adresse string) string {
		if e.QUIC {
			return adresse
		}
		return ""
	}
	fertig.Go(func() { d.port(ctx, &d.doh, func(e *Einstellungen) string { return e.DoH }, oeffneTCP(d.bedieneDoH)) })
	fertig.Go(func() { d.port(ctx, &d.dot, func(e *Einstellungen) string { return e.DoT }, oeffneTCP(d.bedieneDoT)) })
	fertig.Go(func() { d.port(ctx, &d.h3, func(e *Einstellungen) string { return quic(e, e.DoH) }, d.oeffneHTTP3()) })
	fertig.Go(func() { d.port(ctx, &d.dq, func(e *Einstellungen) string { return quic(e, e.DoT) }, d.oeffneDoQ()) })
	fertig.Go(func() { d.holeZertifikat(ctx) })
	fertig.Wait()
}

// oeffner öffnet einen Port und liefert, was ihn bedient, bis ctx endet.
type oeffner func(ctx context.Context, adresse string) (func(context.Context) error, error)

func oeffneTCP(bediene func(context.Context, net.Listener) error) oeffner {
	return func(ctx context.Context, adresse string) (func(context.Context) error, error) {
		ln, err := new(net.ListenConfig).Listen(ctx, "tcp", adresse)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) error { return bediene(ctx, &begrenzt{Listener: ln}) }, nil
	}
}

// port hält einen Port offen und wechselt ihn, wenn sich seine Adresse ändert.
func (d *Dienst) port(ctx context.Context, t *tor, welche func(*Einstellungen) string, oeffne oeffner) {
	lies := func() (string, <-chan struct{}) {
		d.mu.Lock()
		defer d.mu.Unlock()
		if !d.e.An {
			return "", d.geaendert
		}
		return welche(&d.e), d.geaendert
	}
	merke := func(laeuft bool, err error) {
		d.mu.Lock()
		defer d.mu.Unlock()
		if t.laeuft, t.fehler = laeuft, ""; err != nil {
			t.fehler = err.Error()
			log.Printf("Verschlüsseltes DNS: %v", err)
		}
	}
	defer merke(false, nil)
	for ctx.Err() == nil {
		adresse, neu := lies()
		runde, stopp := context.WithCancel(ctx)
		var ende chan error // nur gesetzt, solange der Port offen ist
		var nochmal <-chan time.Time
		if adresse == "" {
			merke(false, nil)
		} else if bediene, err := oeffne(ctx, adresse); err != nil {
			merke(false, fmt.Errorf("Port %s lässt sich nicht öffnen: %w", adresse, err))
			nochmal = time.After(30 * time.Second)
		} else {
			merke(true, nil)
			ende = make(chan error, 1)
			go func(ende chan<- error) { ende <- bediene(runde) }(ende)
		}
		for a := adresse; a == adresse && ctx.Err() == nil; {
			select {
			case <-ctx.Done():
			case <-neu:
				a, neu = lies()
			case err := <-ende:
				merke(false, fmt.Errorf("Port %s wurde unerwartet geschlossen: %w", adresse, err))
				ende, nochmal = nil, time.After(30*time.Second)
			case <-nochmal:
				a = "nochmal"
			}
		}
		stopp()
		if ende != nil {
			<-ende
		}
	}
}

// beantworte prüft eine Anfrage und liefert die gepackte Antwort samt ihrer
// kürzesten Gültigkeit in Sekunden. Ein Fehler heißt: Das war kein DNS.
func (d *Dienst) beantworte(ctx context.Context, ip netip.Addr, kennung string, roh []byte) (b []byte, ttl uint32, err error) {
	m := new(dns.Msg)
	if err := m.Unpack(roh); err != nil || m.Response || len(m.Question) != 1 {
		return nil, 0, errors.New("keine gültige DNS-Anfrage")
	}
	d.anfragen.Add(1)
	var a *dns.Msg
	switch typ := m.Question[0].Qtype; {
	case m.Opcode != dns.OpcodeQuery:
		a = new(dns.Msg).SetRcode(m, dns.RcodeNotImplemented)
	case typ == dns.TypeAXFR || typ == dns.TypeIXFR:
		a = new(dns.Msg).SetRcode(m, dns.RcodeRefused)
	default:
		ctx, stopp := context.WithTimeout(ctx, zeitAntwort)
		defer stopp()
		if a = d.sicher(ctx, ip, kennung, m.Copy()); a == nil {
			a = new(dns.Msg).SetRcode(m, dns.RcodeServerFailure)
		}
	}
	a.Id, a.Response, a.Question = m.Id, true, m.Question
	fuelle(m, a)
	if b, err = a.Pack(); err != nil || len(b) > dns.MaxMsgSize {
		if b, err = new(dns.Msg).SetRcode(m, dns.RcodeServerFailure).Pack(); err != nil {
			return nil, 0, err
		}
		return b, 0, nil
	}
	return b, gueltig(a), nil
}

// sicher ruft den Rückruf auf. Ein Absturz darin kostet nur diese Antwort.
func (d *Dienst) sicher(ctx context.Context, ip netip.Addr, kennung string, m *dns.Msg) (a *dns.Msg) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Verschlüsseltes DNS: Absturz bei einer Anfrage: %v", r)
			a = nil
		}
	}()
	a, err := d.frage(ctx, ip, kennung, m)
	if err != nil || a == nil {
		return nil
	}
	return a.Copy() // Die Antwort kann aus einem gemeinsamen Speicher stammen.
}

// fuelle bringt die Antwort auf ein Vielfaches von 468 Bytes, wenn die Anfrage
// ebenfalls aufgefüllt war. Sonst verriete die Größe trotz Verschlüsselung die
// Domain (RFC 7830, RFC 8467 Abschnitt 4.1).
func fuelle(m, a *dns.Msg) {
	o := m.IsEdns0()
	if o == nil {
		return
	}
	gewollt := false
	for _, x := range o.Option {
		_, ja := x.(*dns.EDNS0_PADDING)
		gewollt = gewollt || ja
	}
	if !gewollt {
		return
	}
	r := a.IsEdns0()
	if r == nil {
		a.SetEdns0(o.UDPSize(), o.Do())
		r = a.IsEdns0()
	}
	p := new(dns.EDNS0_PADDING)
	r.Option = append(r.Option, p)
	if n := a.Len(); n < dns.MaxMsgSize-468 {
		// Len ist eine obere Schranke, erst das Packen zeigt die wahre Größe.
		if b, err := a.Pack(); err == nil {
			p.Padding = make([]byte, (468-len(b)%468)%468)
		}
	}
}

// gueltig ist die kürzeste Restzeit aller Einträge (RFC 8484, Abschnitt 5.1).
func gueltig(m *dns.Msg) uint32 {
	kurz, da := uint32(0), false
	for _, l := range [][]dns.RR{m.Answer, m.Ns} {
		for _, rr := range l {
			t := rr.Header().Ttl
			if s, ok := rr.(*dns.SOA); ok && len(m.Answer) == 0 {
				t = min(t, s.Minttl)
			}
			if !da || t < kurz {
				kurz, da = t, true
			}
		}
	}
	return kurz
}

const dnsTyp = "application/dns-message"

// ServeHTTP bedient DNS over HTTPS unter /dns-query und /dns-query/<Kennung>.
func (d *Dienst) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ap, _ := netip.ParseAddrPort(r.RemoteAddr)
	ip, st := ap.Addr().Unmap().WithZone(""), d.stand.Load()
	rest, ok := strings.CutPrefix(r.URL.Path, "/dns-query")
	if ok = ok && (rest == "" || rest[0] == '/'); !ok {
		http.Error(w, "", http.StatusNotFound)
		return
	}
	kennung, ok := st.darf(ip, strings.TrimPrefix(rest, "/"))
	if !ok {
		// Dieselbe Antwort wie auf jeder anderen Seite verrät nichts.
		d.abgelehnt.Add(1)
		http.Error(w, "", http.StatusNotFound)
		return
	}
	if !d.grenze.frei(ip, kennung, st.limit) {
		d.abgelehnt.Add(1)
		w.Header().Set("Retry-After", "60")
		http.Error(w, "", http.StatusTooManyRequests)
		return
	}
	var roh []byte
	var err error
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		// Vor dem Entpacken prüfen, der Text ist um ein Drittel länger.
		t := strings.TrimRight(r.URL.Query().Get("dns"), "=")
		if len(t) > base64.RawURLEncoding.EncodedLen(maxAnfrage) {
			http.Error(w, "", http.StatusRequestEntityTooLarge)
			return
		}
		roh, err = base64.RawURLEncoding.DecodeString(t)
	case http.MethodPost:
		if t, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); t != dnsTyp {
			http.Error(w, "", http.StatusUnsupportedMediaType)
			return
		}
		roh, err = io.ReadAll(http.MaxBytesReader(w, r.Body, maxAnfrage))
		var gross *http.MaxBytesError
		if errors.As(err, &gross) {
			http.Error(w, "", http.StatusRequestEntityTooLarge)
			return
		}
	default:
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, "", http.StatusMethodNotAllowed)
		return
	}
	if err == nil {
		var b []byte
		var ttl uint32
		if b, ttl, err = d.beantworte(r.Context(), ip, kennung, roh); err == nil {
			h := w.Header()
			h.Set("Content-Type", dnsTyp)
			h.Set("Cache-Control", fmt.Sprintf("private, max-age=%d", ttl))
			_, _ = w.Write(b)
			return
		}
	}
	http.Error(w, "", http.StatusBadRequest)
}

func (d *Dienst) bedieneDoH(ctx context.Context, ln net.Listener) error {
	s := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			d.mu.Lock()
			h3, port := d.h3.laeuft, d.e.DoHPort
			d.mu.Unlock()
			if h3 {
				w.Header().Set("Alt-Svc", fmt.Sprintf(`h3=":%d"; ma=3600`, port))
			}
			d.ServeHTTP(w, r)
		}),
		TLSConfig:         d.zert.tls("h2", "http/1.1"),
		ReadHeaderTimeout: zeitEinzeln, ReadTimeout: 2 * zeitEinzeln, WriteTimeout: 2 * zeitAntwort, IdleTimeout: 2 * time.Minute,
		MaxHeaderBytes: 16 << 10, HTTP2: &http.HTTP2Config{MaxConcurrentStreams: 100},
		ErrorLog: log.New(io.Discard, "", 0), // Fehlversuche aus dem Internet füllten sonst das Protokoll
	}
	zu := make(chan struct{})
	go func() {
		defer close(zu)
		<-ctx.Done()
		ende, stopp := context.WithTimeout(context.Background(), 2*time.Second)
		defer stopp()
		if s.Shutdown(ende) != nil {
			_ = s.Close()
		}
	}()
	if err := s.ServeTLS(ln, "", ""); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-zu
	return nil
}
