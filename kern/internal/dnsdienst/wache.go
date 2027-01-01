package dnsdienst

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/middleware"

	"dnsblocker/internal/ausfall"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/regeln"
)

// Wege, auf denen eine Antwort zustande kommt.
const (
	WegBlockiert = "blockiert"
	WegSpeicher  = "zwischenspeicher"
	WegSelbst    = "selbst"
	WegReserve   = "reserve"
	WegAnbieter  = "anbieter"
	WegEigen     = "eigen"
)

// Eintrag ist eine Zeile im Protokoll.
type Eintrag struct {
	Nr        uint64
	Zeit      time.Time
	IP        netip.Addr
	ID        string // Gerätekennung oder, falls unbekannt, die Adresse
	Wer       string
	Domain    string
	Typ       string
	Weg       string
	Grund     string
	Kategorie string
	Dienst    string
	Code      string `json:",omitempty"`
	Ergebnis  string
	Dauer     time.Duration
}

// Protokoll hält die letzten Anfragen im Arbeitsspeicher.
type Protokoll struct {
	mu    sync.Mutex
	ring  []Eintrag
	naech int
	voll  bool
	nr    uint64
	// Melde wird, falls gesetzt, für jeden Eintrag aufgerufen.
	Melde func(Eintrag)
	// Filter darf fehlen. Er kürzt einen Eintrag vor dem Festhalten oder
	// verwirft ihn mit false. Melde bekommt ihn trotzdem ungekürzt.
	Filter func(*Eintrag) bool
	// Halte bekommt, was nach dem Filter übrig ist.
	Halte func(Eintrag)
}

// Fuelle übernimmt ältere Einträge, den ältesten zuerst.
func (p *Protokoll) Fuelle(l []Eintrag) {
	m, h, f := p.Melde, p.Halte, p.Filter
	p.Melde, p.Halte, p.Filter = nil, nil, nil
	for _, e := range l {
		p.Schreibe(e)
	}
	p.Melde, p.Halte, p.Filter = m, h, f
}

func NeuesProtokoll(groesse int) *Protokoll { return &Protokoll{ring: make([]Eintrag, groesse)} }

// Schreibe nimmt einen Eintrag auf und vergibt seine Nummer.
func (p *Protokoll) Schreibe(e Eintrag) {
	if p.Melde != nil {
		p.Melde(e)
	}
	if p.Filter != nil && !p.Filter(&e) {
		return
	}
	p.mu.Lock()
	p.nr++
	e.Nr = p.nr
	p.ring[p.naech] = e
	p.naech = (p.naech + 1) % len(p.ring)
	p.voll = p.voll || p.naech == 0
	p.mu.Unlock()
	if p.Halte != nil {
		p.Halte(e)
	}
}

// Leere vergisst alle Einträge. Die Nummern laufen weiter.
func (p *Protokoll) Leere() {
	p.mu.Lock()
	defer p.mu.Unlock()
	clear(p.ring)
	p.naech, p.voll = 0, false
}

// Letzte liefert höchstens n passende Einträge, den neuesten zuerst.
// passt darf fehlen. Einträge bis einschließlich nach bleiben außen vor.
func (p *Protokoll) Letzte(n int, nach uint64, passt func(*Eintrag) bool) []Eintrag {
	aus := []Eintrag{}
	p.mu.Lock()
	vor := p.nr + 1
	p.mu.Unlock()
	// Stückweise und ohne Sperre gefiltert, denn jede Anfrage wartet darauf.
	var stueck [128]Eintrag
	for len(aus) < n {
		l := p.vor(vor, stueck[:])
		if len(l) == 0 {
			break
		}
		vor = l[len(l)-1].Nr
		for i := range l {
			if l[i].Nr <= nach || len(aus) == n {
				return aus
			}
			if passt == nil || passt(&l[i]) {
				aus = append(aus, l[i])
			}
		}
	}
	return aus
}

// vor füllt ziel mit den Einträgen vor der Nummer nr, den neuesten zuerst.
func (p *Protokoll) vor(nr uint64, ziel []Eintrag) []Eintrag {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for ; n < len(ziel); n++ {
		// Die Nummern sind lückenlos, der Abstand zur letzten nennt den Platz.
		x := nr - 1 - uint64(n)
		zurueck := p.nr - x + 1
		if x == 0 || zurueck > uint64(len(p.ring)) {
			break
		}
		e := &p.ring[(p.naech-int(zurueck)+len(p.ring))%len(p.ring)]
		if e.Nr != x {
			break // geleert
		}
		ziel[n] = *e
	}
	return ziel[:n]
}

// spur reist mit der Anfrage mit. Wer sie beantwortet, trägt den Weg ein.
type spur struct{ weg atomic.Value }

type spurKey struct{}

func setzeWeg(ctx context.Context, weg string) {
	if s, ok := ctx.Value(spurKey{}).(*spur); ok {
		s.weg.Store(weg)
	}
}

// Wache prüft jede Anfrage eines Geräts, bevor Zwischenspeicher und
// Auflösung an die Reihe kommen.
type Wache struct {
	Zustand   *atomic.Pointer[regeln.Zustand]
	Protokoll *Protokoll
	Jetzt     func() time.Time
	Eigen     func(name string, ip netip.Addr) bool // siehe Starte

	selbst string // Adresse, unter der sich der Server selbst fragt
}

func (w *Wache) Name() string { return "wache" }

// ClientOnly nimmt eigene Hilfsanfragen der Auflösung aus. Sonst könnte ein
// blockierter Nameserver fremde, erlaubte Domains mitreißen.
func (w *Wache) ClientOnly() bool { return true }

func (w *Wache) ServeDNS(ctx context.Context, ch *middleware.Chain) {
	ctx, req := ch.Materialize(ctx)
	if req == nil {
		return
	}
	if len(req.Question) != 1 {
		ch.Next(ctx)
		return
	}
	start := w.Jetzt()
	q := req.Question[0]
	name := strings.ToLower(strings.TrimSuffix(q.Name, "."))
	ip, _ := netip.AddrFromSlice(ch.Writer.RemoteIP())
	if name == ausfall.PruefName || w.Eigen != nil && w.Eigen(name, ip) {
		// Die Gesundheitsprüfung fragt jede Sekunde, das gehört nicht ins Protokoll.
		m := leer(req)
		m.Rcode = dns.RcodeNameError
		_ = ch.Writer.WriteMsg(m)
		ch.Cancel()
		return
	}
	z := w.Zustand.Load()
	wer := z.Wer(ip)
	unterwegs, _ := ctx.Value(geraetKey{}).(string)
	if unterwegs != "" {
		var da bool
		if wer, da = z.WerID(unterwegs); !da {
			_ = ch.Writer.WriteMsg(new(dns.Msg).SetRcode(req, dns.RcodeRefused))
			ch.Cancel()
			return
		}
		// Zeitkonten und Wächter kennen das Gerät unter seiner Adresse zu Hause.
		ip = z.Adresse(unterwegs)
		wer.Name += Unterwegs
	}
	e := z.Entscheide(wer, name, start)

	id := wer.Geraet
	if id == "" {
		id = ip.Unmap().WithZone("").String()
	}
	code := e.Code
	melde := func(weg, grund string, rcode int) {
		w.Protokoll.Schreibe(Eintrag{Zeit: start, IP: ip.Unmap().WithZone(""), ID: id, Wer: wer.Name, Domain: name, Typ: dns.TypeToString[q.Qtype], Weg: weg, Grund: grund, Kategorie: e.Kategorie, Dienst: e.Dienst, Code: code, Ergebnis: dns.RcodeToString[rcode], Dauer: w.Jetzt().Sub(start)})
	}

	d := &z.Einstellungen().DNS
	seite := &z.Einstellungen().Kinder.Seite
	m, grund := (*dns.Msg)(nil), ""
	if seite.An && name == seite.Name && unterwegs == "" {
		m, grund = mitAdresse(req, serverAdresse(ip, seite.Adresse)), "Anfrageseite"
	} else if e.Code != regeln.CodeGesperrt && e.Code != regeln.CodeRuhe {
		// Das Heimnetz bleibt erreichbar, auch wenn das Internet gesperrt ist.
		if m, grund = w.eigene(ctx, ch, z, req, name); m == nil && !e.Blockiert && !ch.Handoff() {
			m, grund = w.umwege(ctx, ch, d, wer, req, name)
		}
		if ch.Handoff() {
			return
		}
	}
	if m != nil {
		if e.Kurz {
			m = kuerze(m)
		}
		_ = ch.Writer.WriteMsg(m)
		ch.Cancel()
		code = ""
		melde(WegEigen, grund, m.Rcode)
		return
	}
	if e.Blockiert {
		m := blockAntwort(req, d, e.Code, e.Grund)
		if seite.An && unterwegs == "" && seite.Umleiten && Umleitbar(e.Code) && req.Question[0].Qtype == dns.TypeA {
			if a := serverAdresse(ip, seite.Adresse); a.IsValid() {
				m = mitAdresse(req, a)
				begruende(req, m, e.Code, e.Grund)
			}
		}
		_ = ch.Writer.WriteMsg(m)
		ch.Cancel()
		melde(WegBlockiert, e.Grund, dns.RcodeSuccess)
		return
	}

	// Ab hier kann es dauern. Auch der Zwischenspeicher antwortet im schnellen
	// Durchgang nicht mehr, weil die Anfrage schon entpackt ist.
	if gibAb(ch) {
		return
	}
	s := new(spur)
	ctx = context.WithValue(ctx, spurKey{}, s)
	vorher := ch.Writer
	p := &pruefer{ResponseWriter: vorher, req: req, d: d, kurz: e.Kurz, probe: e.Probe}
	if !e.Fest {
		p.heim = d.Heimschutz
		p.liste = func(ziel string) string { return z.Liste(wer, ziel) }
	}
	ch.Writer = p
	defer func() { ch.Writer = vorher }()
	ch.Next(ctx)

	if !vorher.Written() {
		return
	}
	if p.grund != "" && !e.Probe {
		code = p.code
		melde(WegBlockiert, p.grund, dns.RcodeSuccess)
		return
	}
	weg, _ := s.weg.Load().(string)
	if weg == "" {
		weg = WegSpeicher
	}
	if e.Grund == "" {
		e.Grund = p.grund // Fund eines Probelaufs
	}
	melde(weg, e.Grund, vorher.Rcode())
}

// pruefer schaut sich die Weiterleitungen (CNAME) einer Antwort an. Tracker
// verstecken sich gern hinter einer harmlosen Unterdomain der Seite selbst.
type pruefer struct {
	middleware.ResponseWriter
	req   *dns.Msg
	d     *einstellungen.DNS
	liste func(string) string
	heim  bool // Adressen aus dem Heimnetz nicht durchlassen
	grund string
	code  string
	kurz  bool
	probe bool
}

func (p *pruefer) WriteMsg(m *dns.Msg) error {
	if p.heim {
		if a := heimadresse(m); a != "" {
			p.grund, p.code = regeln.Heimweg+"zeigt auf "+a+" im Heimnetz", regeln.CodeHeimweg
			if !p.probe {
				return p.ResponseWriter.WriteMsg(blockAntwort(p.req, p.d, p.code, p.grund))
			}
			p.grund = regeln.Probelauf + p.grund
		}
	}
	if p.liste != nil && p.grund == "" {
		for _, rr := range m.Answer {
			c, ok := rr.(*dns.CNAME)
			if !ok {
				continue
			}
			ziel := strings.ToLower(strings.TrimSuffix(c.Target, "."))
			if l := p.liste(ziel); l != "" {
				p.code, p.grund = regeln.CodeUmweg, "Liste: "+l+", über die Weiterleitung zu "+ziel
				if p.probe {
					p.grund = regeln.Probelauf + p.grund
					break
				}
				return p.ResponseWriter.WriteMsg(blockAntwort(p.req, p.d, p.code, p.grund))
			}
		}
	}
	if p.kurz {
		m = kuerze(m)
	}
	return p.ResponseWriter.WriteMsg(m)
}

// harmlos prüft eine verpackte Antwort, ohne sie zu entpacken. Was es nicht
// versteht oder was zu ändern wäre, geht den Weg über WriteMsg.
func (p *pruefer) harmlos(b []byte) bool {
	if p.kurz {
		return false
	}
	if !p.heim && p.liste == nil {
		return true
	}
	if len(b) < 12 {
		return false
	}
	fragen, antworten := binary.BigEndian.Uint16(b[4:]), binary.BigEndian.Uint16(b[6:])
	i := 12
	for range fragen {
		if i = nachName(b, i) + 4; i < 4 || i > len(b) {
			return false
		}
	}
	for range antworten {
		if i = nachName(b, i); i < 0 || i+10 > len(b) {
			return false
		}
		typ, daten := binary.BigEndian.Uint16(b[i:]), i+10
		ende := daten + int(binary.BigEndian.Uint16(b[i+8:]))
		if ende > len(b) {
			return false
		}
		switch typ {
		case dns.TypeA, dns.TypeAAAA:
			if a, ok := netip.AddrFromSlice(b[daten:ende]); p.heim && (!ok || heim(a)) {
				return false
			}
		case dns.TypeCNAME:
			if p.liste == nil {
				continue
			}
			ziel, _, err := dns.UnpackDomainName(b, daten)
			if err != nil || p.liste(strings.ToLower(strings.TrimSuffix(ziel, "."))) != "" {
				return false
			}
		}
		i = ende
	}
	return true
}

// nachName überspringt einen Namen und liefert die Stelle dahinter, sonst -1.
func nachName(b []byte, i int) int {
	for i >= 0 && i < len(b) {
		switch n := int(b[i]); {
		case n == 0:
			return i + 1
		case n&0xc0 == 0xc0:
			return i + 2
		case n&0xc0 != 0:
			return -1
		default:
			i += n + 1
		}
	}
	return -1
}

// WireReady und WriteWire nehmen fertig verpackte Antworten aus dem
// Zwischenspeicher an. Bei ErrWireFallback kommt dieselbe Antwort noch einmal
// über WriteMsg.
func (p *pruefer) WireReady() (middleware.WireCapability, bool) {
	w, ok := p.ResponseWriter.(middleware.WireWriter)
	if !ok || p.kurz {
		return middleware.WireCapability{}, false
	}
	return w.WireReady()
}

func (p *pruefer) WriteWire(b []byte, info middleware.WireInfo) error {
	w, ok := p.ResponseWriter.(middleware.WireWriter)
	if !ok || !p.harmlos(b) {
		return middleware.ErrWireFallback
	}
	return w.WriteWire(b, info)
}

func (p *pruefer) Write(b []byte) (int, error) {
	if p.harmlos(b) {
		return p.ResponseWriter.Write(b)
	}
	m := new(dns.Msg)
	if err := m.Unpack(b); err != nil {
		return 0, err
	}
	return len(b), p.WriteMsg(m)
}

// blockAntwort nennt in der Vorgabe für A und AAAA eine Adresse, unter der nichts läuft. So
// geben Geräte sofort auf, statt es bei einem anderen Server zu versuchen.
func blockAntwort(req *dns.Msg, d *einstellungen.DNS, code, grund string) *dns.Msg {
	m := new(dns.Msg)
	defer func() { begruende(req, m, code, grund) }()
	m.SetReply(req)
	m.RecursionAvailable = true
	q := req.Question[0]
	blockTTL := uint32(max(d.SperrTTL, 1))
	typ := q.Qtype
	switch d.Blockantwort {
	case einstellungen.AntwortRefused:
		m.Rcode = dns.RcodeRefused
		return m
	case einstellungen.AntwortNXDomain:
		m.Rcode, typ = dns.RcodeNameError, dns.TypeNone
	}
	kopf := dns.RR_Header{Name: q.Name, Rrtype: q.Qtype, Class: dns.ClassINET, Ttl: blockTTL}
	switch typ {
	case dns.TypeA:
		m.Answer = []dns.RR{&dns.A{Hdr: kopf, A: net.IPv4zero}}
	case dns.TypeAAAA:
		m.Answer = []dns.RR{&dns.AAAA{Hdr: kopf, AAAA: net.IPv6zero}}
	default:
		kopf.Rrtype = dns.TypeSOA
		m.Ns = []dns.RR{&dns.SOA{Hdr: kopf, Ns: "blockiert.invalid.", Mbox: "blockiert.invalid.", Serial: 1, Refresh: 3600, Retry: 600, Expire: 86400, Minttl: blockTTL}}
	}
	return m
}
