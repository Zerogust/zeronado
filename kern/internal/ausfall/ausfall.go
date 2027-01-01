// Package ausfall lässt zwei gekoppelte Server eine gemeinsame IP-Adresse
// führen. Genau einer hält sie, im Normalfall der Hauptserver. Fällt er aus oder
// beantwortet er kein DNS mehr, übernimmt der andere binnen weniger Sekunden und
// gibt sie zurück, sobald der Hauptserver wieder stabil läuft.
//
// Die Server schicken sich einen verschlüsselten Herzschlag. Die Adresse trägt
// der Kernel nur für wenige Sekunden ein und sie wird laufend verlängert. Stürzt
// das Programm ab, verschwindet sie deshalb von selbst.
package ausfall

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// Port ist die Vorgabe für den Herzschlag (UDP).
const Port = 5380

const (
	takt        = 250 * time.Millisecond
	pruefTakt   = time.Second
	fernTakt    = 10 * time.Second
	neuerAnlauf = 5 * time.Second
)

// Fehler ist für die Anzeige gedacht.
type Fehler string

func (f Fehler) Error() string { return string(f) }

// Einstellungen gelten bis auf die Schnittstelle auf beiden Servern gleich.
type Einstellungen struct {
	An            bool       `json:"an"`
	Partner       string     `json:"partner"` // Kennung der Kopplung im Verbund
	Adresse       netip.Addr `json:"adresse"`
	Adresse6      netip.Addr `json:"adresse6"`      // darf fehlen
	Schnittstelle string     `json:"schnittstelle"` // leer: die passende
	Port          int        `json:"port"`          // 0: Vorgabe
}

func (e Einstellungen) adressen() (aus []netip.Addr) {
	for _, a := range []netip.Addr{e.Adresse, e.Adresse6} {
		if a.IsValid() {
			aus = append(aus, a)
		}
	}
	return aus
}

func (e Einstellungen) port() int {
	if e.Port == 0 {
		return Port
	}
	return e.Port
}

// Guete sagt, wie gut ein Server gerade DNS beantwortet.
type Guete int

const (
	Stumm    Guete = iota // antwortet nicht
	Begrenzt              // antwortet, kann aber nicht auflösen
	Gesund
)

// Zustand ist für die Anzeige gedacht.
type Zustand struct {
	Stufe     string       `json:"stufe"` // aus, fehler, start, haelt, bereit, wartet
	Text      string       `json:"text"`
	Haelt     bool         `json:"haelt"`
	Adressen  []netip.Addr `json:"adressen"`
	Seit      time.Time    `json:"seit"` // letzter Wechsel
	Guete     Guete        `json:"guete"`
	PartnerDa bool         `json:"partner_da"`
	Partner   Guete        `json:"partner_guete"`
	Hinweise  []string     `json:"hinweise"`
	Dieser    Seite        `json:"dieser"`
	Anderer   Seite        `json:"anderer"`

	partnerHaelt bool
}

// Dienst führt die gemeinsame Adresse. Alle Rückrufe müssen schnell zurückkehren.
type Dienst struct {
	Einstellungen func() Einstellungen
	// Gegenueber liefert Adresse und Schlüssel zur Kopplung und ob dieser
	// Server der Hauptserver ist, siehe verbund.Gegenueber.
	Gegenueber func(id string) (ip netip.Addr, schluessel [][]byte, haupt, ok bool)
	// Gesund prüft den eigenen DNS-Dienst, siehe PruefeDNS.
	Gesund func(context.Context) Guete
	// Wechsel, ImDHCP und DNSAdressen dürfen fehlen. Wechsel meldet jede
	// Übernahme und Abgabe, ImDHCP nennt den Grund, falls eine Adresse verteilt
	// wird, DNSAdressen sagt, worauf der DNS-Dienst lauscht.
	Wechsel     func(haelt bool)
	ImDHCP      func(netip.Addr) string
	DNSAdressen func() []string
	// Nachpruefen darf fehlen. Es soll bald neu feststellen, ob dieser Server
	// auflösen kann, weil es der andere nicht mehr kann.
	Nachpruefen func()
	// Name und Programm (Fassung) zeigt der andere Server an. Vor Laufe setzen.
	Name, Programm string

	mu      sync.Mutex
	stand   Zustand
	pfad    string
	verlauf []Wechsel
	abgabe  chan chan error

	// Nur Tests tauschen diese aus.
	netzwerk func(string, []netip.Addr) (netz, error)
	leitung  func(port int) (leitung, error)
	fern     func(context.Context, netip.Addr) bool
}

// Neu legt einen Dienst an. Laufe startet ihn.
func Neu(e func() Einstellungen, gegenueber func(string) (netip.Addr, [][]byte, bool, bool), gesund func(context.Context) Guete) *Dienst {
	return &Dienst{Einstellungen: e, Gegenueber: gegenueber, Gesund: gesund, abgabe: make(chan chan error),
		stand:    Zustand{Stufe: "aus", Text: "Keine gemeinsame Adresse eingerichtet."},
		netzwerk: oeffneNetz, leitung: oeffneLeitung,
		fern: func(ctx context.Context, a netip.Addr) bool {
			return PruefeDNS(func() string { return net.JoinHostPort(a.String(), "53") }, nil)(ctx) != Stumm
		},
	}
}

// Zustand beschreibt die Lage in Worten.
func (d *Dienst) Zustand() Zustand {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.stand
}

// Haelt meldet, ob dieser Server gerade die gemeinsame Adresse hat.
func (d *Dienst) Haelt() bool { return d.Zustand().Haelt }

// DarfDHCP ist ohne gemeinsame Adresse immer wahr, sonst nur beim Halter.
func (d *Dienst) DarfDHCP() bool { return !d.Einstellungen().An || d.Haelt() }

func (d *Dienst) setze(z Zustand) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if z.Text != d.stand.Text {
		log.Printf("Gemeinsame Adresse: %s", z.Text)
	}
	d.stand = z
}

// Laufe hält die Adresse nach den Einstellungen, bis ctx endet, und gibt sie
// dann ab.
func (d *Dienst) Laufe(ctx context.Context) {
	for ctx.Err() == nil {
		e := d.Einstellungen()
		warte := pruefTakt
		if !e.An {
			d.setze(Zustand{Stufe: "aus", Text: "Die gemeinsame Adresse ist ausgeschaltet."})
		} else if err := d.betreibe(ctx, e); err != nil {
			d.setze(Zustand{Stufe: "fehler", Text: err.Error(), Adressen: e.adressen()})
			warte = neuerAnlauf
		}
		select {
		case <-ctx.Done():
		case <-time.After(warte):
		}
	}
}

// betreibe endet, wenn sich die Einstellungen ändern oder ctx endet.
func (d *Dienst) betreibe(ctx context.Context, e Einstellungen) error {
	adressen := e.adressen()
	if len(adressen) == 0 {
		return Fehler("Es ist keine gemeinsame Adresse eingetragen.")
	}
	_, _, haupt, ok := d.Gegenueber(e.Partner)
	if !ok {
		return Fehler("Die Kopplung mit dem anderen Server fehlt.")
	}
	n, err := d.netzwerk(e.Schnittstelle, adressen)
	if err != nil {
		return err
	}
	defer n.schliesse()
	l, err := d.leitung(e.port())
	if err != nil {
		return Fehler(fmt.Sprintf("Der Herzschlag kann den UDP-Port %d nicht öffnen: %v", e.port(), err))
	}

	ctx, stopp := context.WithCancel(ctx)
	var alle sync.WaitGroup
	defer alle.Wait()
	defer l.schliesse()
	defer stopp()

	post := make(chan []byte, 16)
	alle.Go(func() {
		for {
			b, err := l.empfange()
			if err != nil {
				return
			}
			select {
			case post <- b:
			case <-ctx.Done():
				return
			}
		}
	})
	guete := make(chan Guete)
	alle.Go(func() { regelmaessig(ctx, pruefTakt, guete, d.Gesund) })
	erreicht := make(chan bool)
	alle.Go(func() {
		regelmaessig(ctx, fernTakt, erreicht, func(ctx context.Context) bool {
			return !d.Zustand().partnerHaelt || d.fern(ctx, adressen[0])
		})
	})
	type fund struct {
		mac string
		err error
	}
	funde := make(chan fund, 1)

	a := &automat{sitzung: rand.Text(), start: time.Now(), vorrang: haupt, adressen: adressen, gesehen: map[string]uint64{}, port: e.port(),
		name: kurz(d.Name, 60), programm: kurz(d.Programm, 60), notiere: d.notiere, nachpruefen: d.Nachpruefen}
	if v := d.Verlauf(); len(v) > 0 {
		a.amt, a.amtSeit = v[0].Nr, v[0].Zeit
	}
	if _, p, err := anschluss(e.Schnittstelle, adressen[0]); err == nil {
		a.ip = p.Addr()
	}
	a.setze = func() error {
		for _, x := range adressen {
			if err := n.setze(x, gilt); err != nil {
				return err
			}
		}
		return nil
	}
	a.nimm = func() {
		for _, x := range adressen {
			if err := n.nimm(x); err != nil {
				log.Printf("Gemeinsame Adresse %s nicht entfernt: %v", x, err)
			}
		}
	}
	a.melde = func() {
		for _, x := range adressen {
			if err := n.melde(x); err != nil {
				log.Printf("Gemeinsame Adresse %s nicht bekannt gemacht: %v", x, err)
			}
		}
	}
	a.frage = func() {
		alle.Go(func() {
			var f fund
			for _, x := range adressen {
				if f.mac, f.err = n.vergeben(ctx, x); f.mac != "" || f.err != nil {
					break
				}
			}
			funde <- f
		})
	}
	a.sende = func(x nachricht) {
		ip, schluessel, _, ok := d.Gegenueber(e.Partner)
		if a.gekoppelt = ok; !ok || !ip.IsValid() {
			return
		}
		if b, err := versiegle(schluessel[0], x); err == nil {
			_ = l.sende(b, netip.AddrPortFrom(ip, uint16(e.port()))) // Der nächste folgt gleich.
		}
	}
	zeige := func() {
		z := a.zustand(time.Now())
		z.Anderer.Adresse, _, _, _ = d.Gegenueber(e.Partner)
		d.setze(z)
	}
	a.wechsel = func(haelt bool) {
		zeige()
		if d.Wechsel != nil {
			d.Wechsel(haelt)
		}
	}
	defer func() { d.setze(Zustand{Stufe: "aus", Text: ruhtHier, Adressen: adressen}) }()
	defer a.beende()

	t := time.NewTicker(takt)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case b := <-post:
			_, schluessel, _, _ := d.Gegenueber(e.Partner)
			for _, s := range schluessel {
				if x, ok := oeffne(s, b); ok {
					a.empfange(x, time.Now())
					break
				}
			}
		case g := <-guete:
			a.pruefe(g)
		case ok := <-erreicht:
			a.erreiche(ok)
		case f := <-funde:
			a.gefragt(f.mac, f.err, time.Now())
		case r := <-d.abgabe:
			r <- a.gibAb(time.Now())
		case <-t.C:
			if d.Einstellungen() != e {
				return nil
			}
			a.takte(time.Now())
		}
		zeige()
	}
}

func regelmaessig[T any](ctx context.Context, alle time.Duration, ziel chan<- T, f func(context.Context) T) {
	for {
		kurz, stopp := context.WithTimeout(ctx, pruefTakt)
		x := f(kurz)
		stopp()
		select {
		case ziel <- x:
		case <-ctx.Done():
			return
		}
		select {
		case <-time.After(alle):
		case <-ctx.Done():
			return
		}
	}
}

// Uebergib gibt die Adresse geplant ab, etwa vor einem Update, und wartet, bis
// der andere Server sie hat. Klappt das nicht, bleibt sie hier.
func (d *Dienst) Uebergib(ctx context.Context) error {
	ctx, stopp := context.WithTimeout(ctx, abgabeFrist)
	defer stopp()
	r := make(chan error, 1)
	select {
	case d.abgabe <- r:
	case <-ctx.Done():
		return Fehler("Die gemeinsame Adresse ist hier nicht in Betrieb.")
	}
	if err := <-r; err != nil {
		return err
	}
	for {
		if d.Zustand().partnerHaelt {
			return nil
		}
		select {
		case <-ctx.Done():
			return Fehler("Der andere Server hat nicht übernommen. Dieser hier macht weiter.")
		case <-time.After(takt / 2):
		}
	}
}

func text(l []netip.Addr) string {
	s := make([]string, len(l))
	for i, a := range l {
		s[i] = a.String()
	}
	return strings.Join(s, " und ")
}
