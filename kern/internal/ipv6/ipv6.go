// Package ipv6 achtet darauf, dass kein Router die Geräte über IPv6 am Blocker
// vorbeischickt. Viele Router nennen sich in ihren Ankündigungen selbst als
// DNS-Server. Geräte fragen dann dort, auch wenn für IPv4 alles stimmt.
//
// Ab Werk hört das Paket nur zu. Auf Wunsch nennt es den Blocker selbst als
// DNS-Server, tritt dabei aber nie als Router auf.
package ipv6

import (
	"cmp"
	"context"
	"log"
	"math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"
)

const (
	takt       = 250 * time.Millisecond
	sucheAlle  = 10 * time.Second // nach neuen Anschlüssen
	frageAlle  = 4 * time.Second  // RFC 4861: höchstens drei Anfragen
	maxFragen  = 3
	frist      = 15 * time.Second // danach gilt Schweigen als Antwort
	maxRouter  = 16
	hausnetz   = 30 * time.Minute // so selten darf sich ein Router höchstens melden
	ansageAlle = 200 * time.Second
	ansageGilt = 3 * ansageAlle
	// RFC 4861: zu Beginn häufiger, aber nie dichter als alle drei Sekunden.
	ansageAnfang  = 3
	ansageAbstand = 3 * time.Second
)

// Fehler ist für die Anzeige gedacht.
type Fehler string

func (f Fehler) Error() string { return string(f) }

// Einstellungen: Zuhören geschieht immer, Nennen nur auf ausdrücklichen Wunsch.
type Einstellungen struct {
	Nennen  bool       `json:"nennen"`
	Adresse netip.Addr `json:"adresse"` // leer: selbst wählen
}

// Router ist ein Gerät, das sich im Netz ankündigt.
type Router struct {
	Adresse       netip.Addr   `json:"adresse"`
	MAC           string       `json:"mac"`
	Hersteller    string       `json:"hersteller"`
	Schnittstelle string       `json:"schnittstelle"`
	DNS           []netip.Addr `json:"dns"`
	Fremd         []netip.Addr `json:"fremd"` // DNS-Server, die nicht zum Blocker gehören
	Domains       []string     `json:"domains"`
	DHCPv6        bool         `json:"dhcpv6"` // verweist für Weiteres auf DHCPv6
	Zuletzt       time.Time    `json:"zuletzt"`
}

// Stufen des Zustands.
const (
	Aus       = "aus" // auf diesem System nicht möglich
	Prueft    = "prueft"
	KeinIPv6  = "kein_ipv6"
	AllesGut  = "gut"
	Unklar    = "unklar"
	HatLuecke = "luecke"
)

// Zustand ist für die Anzeige gedacht.
type Zustand struct {
	Stufe       string       `json:"stufe"`
	Text        string       `json:"text"`
	Rat         string       `json:"rat"`
	Router      []Router     `json:"router"`
	Hinweise    []string     `json:"hinweise"`
	Genannt     []netip.Addr `json:"genannt"` // so nennt sich dieser Server gerade selbst
	Anleitungen []Anleitung  `json:"anleitungen"`
}

// Dienst hört auf allen Anschlüssen zu. Alle Rückrufe dürfen fehlen und müssen
// schnell zurückkehren.
type Dienst struct {
	Einstellungen func() Einstellungen
	// Eigene nennt weitere Adressen, unter denen der Blocker antwortet, etwa
	// die des anderen Servers.
	Eigene func() []netip.Addr
	// Gemeinsam liefert die gemeinsame IPv6-Adresse und ob der andere Server
	// sie gerade übernehmen könnte.
	Gemeinsam func() (a netip.Addr, andererDa bool)
	// DarfNennen ist bei zwei Servern nur beim Halter wahr.
	DarfNennen func() bool
	Hersteller func(mac string) string

	mu      sync.Mutex
	start   time.Time
	fragen  int // zählt hoch, wenn neu gefragt werden soll
	fehler  string
	router  map[schluessel]*eintrag
	genannt map[string]netip.Addr // je Schnittstelle
	stufe   string

	// Nur Tests tauschen diese aus.
	moeglich    bool
	anschluesse func() []anschluss
	oeffne      func(anschluss) (draht, error)
}

type schluessel struct {
	schnittstelle string
	ip            netip.Addr
}

type eintrag struct {
	mac     string
	flags   byte
	bis     time.Time // als Router
	dns     map[netip.Addr]time.Time
	domains map[string]time.Time
	zuletzt time.Time
}

type anschluss struct {
	name     string
	index    int
	mac      net.HardwareAddr
	adressen []netip.Addr
}

// draht schickt und empfängt ICMPv6 an einem Anschluss. empfange liefert nur
// Anfragen und Ankündigungen, die nachweislich aus dem eigenen Netz stammen.
type draht interface {
	empfange() (b []byte, von netip.Addr, err error)
	sende(an netip.Addr, b []byte) error
	hoereAnfragen(an bool) error
	schliesse()
}

func Neu(e func() Einstellungen) *Dienst {
	return &Dienst{moeglich: Moeglich, Einstellungen: e, router: map[schluessel]*eintrag{}, genannt: map[string]netip.Addr{}, anschluesse: anschluesse, oeffne: oeffneDraht}
}

// Pruefe fragt die Router neu, etwa nach einer Umstellung dort.
func (d *Dienst) Pruefe() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.fragen++
	d.start = time.Now()
	clear(d.router)
}

// Laufe hört zu, bis ctx endet, und nimmt eigene Ansagen dann zurück.
func (d *Dienst) Laufe(ctx context.Context) {
	if !d.moeglich {
		return
	}
	d.mu.Lock()
	d.start = time.Now()
	d.mu.Unlock()
	var alle sync.WaitGroup
	defer alle.Wait()
	type lauf struct {
		stopp  func()
		fertig chan struct{}
	}
	laeuft := map[string]lauf{}
	for {
		fehler, da := "", map[string]bool{}
		for _, a := range d.anschluesse() {
			key := a.name + " " + a.mac.String()
			da[key] = true
			if l, ok := laeuft[key]; ok {
				select {
				case <-l.fertig: // Anschluss war weg
				default:
					continue
				}
			}
			dr, err := d.oeffne(a)
			if err != nil {
				fehler = err.Error()
				continue
			}
			c, stopp := context.WithCancel(ctx)
			l := lauf{stopp, make(chan struct{})}
			laeuft[key] = l
			alle.Go(func() {
				defer close(l.fertig)
				defer stopp()
				d.bediene(c, a, dr)
			})
		}
		for key, l := range laeuft {
			if !da[key] {
				l.stopp()
				delete(laeuft, key)
			}
		}
		d.mu.Lock()
		d.fehler = fehler
		d.mu.Unlock()
		d.melde()
		select {
		case <-ctx.Done():
			return
		case <-time.After(sucheAlle):
		}
	}
}

// melde schreibt einen neuen Stand einmal ins Protokoll.
func (d *Dienst) melde() {
	z := d.Zustand()
	d.mu.Lock()
	defer d.mu.Unlock()
	if z.Stufe != d.stufe && z.Stufe != Prueft {
		d.stufe = z.Stufe
		log.Printf("IPv6: %s", z.Text)
	}
}

type paket struct {
	b   []byte
	von netip.Addr
}

func (d *Dienst) bediene(ctx context.Context, a anschluss, dr draht) {
	var liest sync.WaitGroup
	defer liest.Wait()
	defer dr.schliesse()
	post := make(chan paket, 16)
	zu := make(chan struct{})
	ende := make(chan struct{})
	defer close(ende)
	liest.Go(func() {
		defer close(zu)
		for {
			b, von, err := dr.empfange()
			if err != nil {
				return
			}
			select {
			case post <- paket{b, von}:
			case <-ende:
				return
			}
		}
	})
	s := sprecher{d: d, a: a, dr: dr}
	defer s.verstumme()
	var (
		runde, fragen int
		naechste      time.Time
	)
	t := time.NewTicker(takt)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-zu:
			return
		case p := <-post:
			if len(p.b) > 0 && p.b[0] == typAnfrage {
				s.gefragt(time.Now())
			} else if x, ok := lies(p.b); ok && p.von.IsLinkLocalUnicast() && !slices.Contains(a.adressen, p.von) {
				d.nimm(schluessel{a.name, p.von}, x, time.Now())
			}
		case <-t.C:
			jetzt := time.Now()
			d.mu.Lock()
			if runde != d.fragen {
				runde, fragen, naechste = d.fragen, 0, jetzt
			}
			d.mu.Unlock()
			if fragen < maxFragen && !jetzt.Before(naechste) && !d.kennt(a.name) {
				fragen, naechste = fragen+1, jetzt.Add(frageAlle)
				_ = dr.sende(alleRouter, anfrage(a.mac)) // Ohne IPv6 geht das nicht, dann gibt es auch nichts zu hören.
			}
			s.takte(jetzt)
		}
	}
}

func (d *Dienst) nimm(k schluessel, x ankuendigung, jetzt time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e := d.router[k]
	if e == nil {
		if d.raeume(jetzt); len(d.router) >= maxRouter {
			return
		}
		e = &eintrag{dns: map[netip.Addr]time.Time{}, domains: map[string]time.Time{}}
		d.router[k] = e
	}
	if x.dauer == 0 && x.netz {
		// Ein Router ohne Internet verteilt trotzdem Adressen im Haus.
		x.dauer = hausnetz
	}
	e.flags, e.bis, e.zuletzt = x.flags, jetzt.Add(x.dauer), jetzt
	if x.mac != "" {
		e.mac = x.mac
	}
	// Eine Ankündigung darf Angaben weglassen. Sie gelten dann weiter, bis sie
	// ablaufen oder mit Dauer 0 zurückgenommen werden.
	trage(e.dns, x.dns, jetzt)
	trage(e.domains, x.domains, jetzt)
	d.raeume(jetzt)
}

func trage[T comparable](m map[T]time.Time, l []angabe[T], jetzt time.Time) {
	for _, x := range l {
		if _, da := m[x.wert]; da || len(m) < 2*maxJeAnsage {
			m[x.wert] = jetzt.Add(x.dauer)
		}
	}
}

// raeume vergisst Abgelaufenes. mu ist gehalten.
func (d *Dienst) raeume(jetzt time.Time) {
	for k, e := range d.router {
		for ip, bis := range e.dns {
			if !jetzt.Before(bis) {
				delete(e.dns, ip)
			}
		}
		for n, bis := range e.domains {
			if !jetzt.Before(bis) {
				delete(e.domains, n)
			}
		}
		if !jetzt.Before(e.bis) && len(e.dns) == 0 {
			delete(d.router, k)
		}
	}
}

func (d *Dienst) kennt(schnittstelle string) bool {
	_, da := d.flags(schnittstelle)
	return da
}

// flags liefert M und O des zuletzt gehörten Routers.
func (d *Dienst) flags(schnittstelle string) (flags byte, da bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	jetzt := time.Now()
	d.raeume(jetzt)
	var zuletzt time.Time
	for k, e := range d.router {
		if k.schnittstelle == schnittstelle && jetzt.Before(e.bis) && !e.zuletzt.Before(zuletzt) {
			flags, da, zuletzt = e.flags, true, e.zuletzt
		}
	}
	return flags, da
}

// Zustand bewertet, was bisher zu hören war.
func (d *Dienst) Zustand() Zustand {
	z := Zustand{Router: []Router{}, Hinweise: []string{}, Genannt: []netip.Addr{}, Anleitungen: []Anleitung{}}
	if !d.moeglich {
		z.Stufe, z.Text = Aus, "Die Prüfung auf IPv6-Lücken gibt es nur auf Linux."
		return z
	}
	var unsere []netip.Addr
	selbstIPv6 := false
	for _, a := range d.anschluesse() {
		unsere = append(unsere, a.adressen...)
		selbstIPv6 = selbstIPv6 || slices.ContainsFunc(a.adressen, func(x netip.Addr) bool { return x.Is6() && !x.IsLinkLocalUnicast() })
	}
	if d.Eigene != nil {
		unsere = append(unsere, d.Eigene()...)
	}
	if d.Gemeinsam != nil {
		a, _ := d.Gemeinsam()
		unsere = append(unsere, a)
	}

	d.mu.Lock()
	jetzt := time.Now()
	d.raeume(jetzt)
	for _, a := range d.genannt {
		z.Genannt = append(z.Genannt, a)
	}
	for k, e := range d.router {
		r := Router{Adresse: k.ip, MAC: e.mac, Schnittstelle: k.schnittstelle, DNS: []netip.Addr{}, Fremd: []netip.Addr{}, Domains: []string{},
			DHCPv6: e.flags&(flagVerwaltet|flagWeitere) != 0, Zuletzt: e.zuletzt}
		for ip := range e.dns {
			r.DNS = append(r.DNS, ip)
			if !slices.Contains(unsere, ip) {
				r.Fremd = append(r.Fremd, ip)
			}
		}
		for n := range e.domains {
			r.Domains = append(r.Domains, n)
		}
		if !jetzt.Before(e.bis) && len(r.Fremd) == 0 {
			continue // kein Router, sondern der andere Blocker
		}
		slices.SortFunc(r.DNS, netip.Addr.Compare)
		slices.SortFunc(r.Fremd, netip.Addr.Compare)
		slices.Sort(r.Domains)
		z.Router = append(z.Router, r)
	}
	seit, fehler := jetzt.Sub(d.start), d.fehler
	d.mu.Unlock()
	slices.SortFunc(z.Genannt, netip.Addr.Compare)
	slices.SortFunc(z.Router, func(a, b Router) int {
		return cmp.Or(cmp.Compare(a.Schnittstelle, b.Schnittstelle), a.Adresse.Compare(b.Adresse))
	})
	if d.Hersteller != nil {
		for i := range z.Router {
			z.Router[i].Hersteller = d.Hersteller(z.Router[i].MAC)
		}
	}
	z.bewerte(seit, selbstIPv6, fehler)
	return z
}

// sprecher nennt den Blocker an einem Anschluss als DNS-Server.
type sprecher struct {
	d        *Dienst
	a        anschluss
	dr       draht
	flags    byte
	adresse  netip.Addr
	gesendet int
	naechste time.Time
	letzte   time.Time
}

func (s *sprecher) takte(jetzt time.Time) {
	e, d := s.d.Einstellungen(), s.d
	flags, routerDa := d.flags(s.a.name)
	soll := netip.Addr{}
	// Ohne Router gibt es im Netz kein IPv6, das am Blocker vorbeiführt.
	if e.Nennen && routerDa && (d.DarfNennen == nil || d.DarfNennen()) {
		soll = s.waehle(e)
	}
	if soll != s.adresse {
		if s.adresse.IsValid() && (!e.Nennen || !s.uebernimmtAnderer()) {
			s.sende(0, jetzt)
		}
		if soll.IsValid() != s.adresse.IsValid() {
			if err := s.dr.hoereAnfragen(soll.IsValid()); err != nil {
				log.Printf("IPv6 auf %s: %v", s.a.name, err)
			}
		}
		s.adresse, s.gesendet, s.naechste = soll, 0, jetzt
		if s.letzte.Add(ansageAbstand).After(jetzt) {
			s.naechste = s.letzte.Add(ansageAbstand)
		}
		d.mu.Lock()
		if delete(d.genannt, s.a.name); soll.IsValid() {
			d.genannt[s.a.name] = soll
		}
		d.mu.Unlock()
	}
	s.flags = flags
	if s.adresse.IsValid() && !jetzt.Before(s.naechste) {
		s.sende(ansageGilt, jetzt)
		s.gesendet++
		s.naechste = jetzt.Add(ansageAlle - rand.N(ansageAlle/4))
		if s.gesendet < ansageAnfang {
			s.naechste = jetzt.Add(ansageAbstand + rand.N(ansageAbstand))
		}
	}
}

func (s *sprecher) sende(dauer time.Duration, jetzt time.Time) {
	s.letzte = jetzt
	if err := s.dr.sende(alleGeraete, ansage(s.flags, s.a.mac, s.adresse, dauer)); err != nil {
		log.Printf("IPv6 auf %s: Ansage nicht geschickt: %v", s.a.name, err)
	}
}

// gefragt zieht die nächste Ansage vor, wenn ein Gerät nach Routern sucht.
func (s *sprecher) gefragt(jetzt time.Time) {
	if !s.adresse.IsValid() {
		return
	}
	bald := jetzt.Add(rand.N(500 * time.Millisecond))
	if f := s.letzte.Add(ansageAbstand); f.After(bald) {
		bald = f
	}
	if bald.Before(s.naechste) {
		s.naechste = bald
	}
}

// uebernimmtAnderer: Die gemeinsame Adresse nennt gleich der andere Server.
// Ein Zurücknehmen käme womöglich nach dessen Ansage an und würde sie löschen.
func (s *sprecher) uebernimmtAnderer() bool {
	if s.d.Gemeinsam == nil {
		return false
	}
	a, da := s.d.Gemeinsam()
	return da && a == s.adresse
}

func (s *sprecher) verstumme() {
	if !s.adresse.IsValid() {
		return
	}
	if !s.d.Einstellungen().Nennen || !s.uebernimmtAnderer() {
		for i := range 2 { // Multicast geht im WLAN gern verloren.
			if i > 0 {
				time.Sleep(200 * time.Millisecond)
			}
			s.sende(0, time.Now())
		}
	}
	s.d.mu.Lock()
	delete(s.d.genannt, s.a.name)
	s.d.mu.Unlock()
}

// waehle nimmt eine Adresse, die sich nicht mit dem Anschluss beim Anbieter
// ändert: die eingestellte, die gemeinsame, eine private (ULA) oder die
// des Anschlusses selbst (fe80::).
func (s *sprecher) waehle(e Einstellungen) netip.Addr {
	var gemeinsam netip.Addr
	if s.d.Gemeinsam != nil {
		gemeinsam, _ = s.d.Gemeinsam()
	}
	eigene := s.a.adressen
	for _, a := range s.d.anschluesse() {
		if a.name == s.a.name {
			eigene = a.adressen
		}
	}
	if e.Adresse.IsValid() {
		if e.Adresse == gemeinsam || slices.Contains(eigene, e.Adresse) {
			return e.Adresse
		}
		return netip.Addr{}
	}
	if gemeinsam.IsValid() {
		return gemeinsam
	}
	var lokal netip.Addr
	for _, a := range eigene {
		if a.Is6() && a.IsPrivate() {
			return a
		}
		if a.Is6() && a.IsLinkLocalUnicast() {
			lokal = a
		}
	}
	return lokal
}

func anschluesse() (aus []anschluss) {
	alle, _ := net.Interfaces()
	for _, i := range alle {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagMulticast == 0 || len(i.HardwareAddr) != 6 {
			continue
		}
		a := anschluss{name: i.Name, index: i.Index, mac: i.HardwareAddr}
		adr, _ := i.Addrs()
		for _, x := range adr {
			if p, err := netip.ParsePrefix(x.String()); err == nil {
				a.adressen = append(a.adressen, p.Addr().Unmap())
			}
		}
		aus = append(aus, a)
	}
	return aus
}
