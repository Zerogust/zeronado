// Package dhcp verteilt Adressen in den Netzen, für die das eingeschaltet ist.
// Netze erreicht der Server über eine eigene Schnittstelle oder über ein
// DHCP-Relay im Router.
package dhcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"

	"dnsblocker/internal/einstellungen"
)

const (
	angebotDauer = time.Minute
	sperrDauer   = time.Hour
	// maxVergaben begrenzt, was ein Gerät mit ständig neuen Kennungen belegen kann.
	maxVergaben = 4096
)

// Vergabe ist eine verteilte Adresse.
type Vergabe struct {
	Netz string     `json:"netz"`
	MAC  string     `json:"mac"`
	IP   netip.Addr `json:"ip"`
	Name string     `json:"name"`
	Bis  time.Time  `json:"bis"`
	// Klasse verrät oft das Betriebssystem, etwa "android-dhcp-15".
	Klasse string `json:"klasse,omitempty"`
}

// Schnittstelle ist ein Netzwerkanschluss des Servers.
type Schnittstelle struct {
	Name     string         `json:"name"`
	Adressen []netip.Prefix `json:"adressen"`
}

// Dienst startet und beendet den DHCP-Server je nach Einstellung.
type Dienst struct {
	Einstellungen func() *einstellungen.Einstellungen
	Jetzt         func() time.Time
	// WeitereDNS liefert die übrigen Server im Verbund, darf fehlen.
	WeitereDNS func() []netip.Addr

	datei    string
	mu       sync.Mutex
	vergaben map[string]Vergabe // Netz und MAC
	gesperrt map[netip.Addr]time.Time
	fehler   string
	aktiv    []string
}

// Oeffne liest die bisher verteilten Adressen.
func Oeffne(ordner string, e func() *einstellungen.Einstellungen) (*Dienst, error) {
	d := &Dienst{Einstellungen: e, Jetzt: time.Now, datei: filepath.Join(ordner, "dhcp.json"), vergaben: map[string]Vergabe{}, gesperrt: map[netip.Addr]time.Time{}}
	roh, err := os.ReadFile(d.datei)
	if errors.Is(err, os.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return nil, err
	}
	var l []Vergabe
	if err := json.Unmarshal(roh, &l); err != nil {
		return nil, fmt.Errorf("%s: %w", d.datei, err)
	}
	for _, v := range l {
		d.vergaben[v.Netz+"|"+v.MAC] = v
	}
	return d, nil
}

// Vergaben listet alle gültigen Adressen.
func (d *Dienst) Vergaben() []Vergabe {
	d.mu.Lock()
	defer d.mu.Unlock()
	aus := []Vergabe{}
	for _, v := range d.vergaben {
		if d.Jetzt().Before(v.Bis) {
			aus = append(aus, v)
		}
	}
	slices.SortFunc(aus, func(a, b Vergabe) int { return a.IP.Compare(b.IP) })
	return aus
}

// Stand nennt die Schnittstellen, auf denen der Server lauscht, und den
// letzten Fehler.
func (d *Dienst) Stand() (aktiv []string, fehler string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.aktiv), d.fehler
}

// Schnittstellen listet Anschlüsse mit einer IPv4-Adresse.
func Schnittstellen() []Schnittstelle {
	aus := []Schnittstelle{}
	alle, _ := net.Interfaces()
	for _, i := range alle {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		s := Schnittstelle{Name: i.Name}
		adr, _ := i.Addrs()
		for _, a := range adr {
			if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && !p.Addr().IsLinkLocalUnicast() {
				s.Adressen = append(s.Adressen, p)
			}
		}
		if len(s.Adressen) > 0 {
			aus = append(aus, s)
		}
	}
	return aus
}

func eingeschaltet(e *einstellungen.Einstellungen) bool {
	return slices.ContainsFunc(e.Netze, func(n einstellungen.Netz) bool { return n.DHCP != nil && n.DHCP.An })
}

// Laufe passt den Betrieb an die Einstellungen an, bis ctx endet.
func (d *Dienst) Laufe(ctx context.Context) {
	takt := time.NewTicker(2 * time.Second)
	defer takt.Stop()
	leitungen := map[string]net.PacketConn{}
	zu := func(n string) {
		_ = leitungen[n].Close()
		delete(leitungen, n)
		log.Printf("DHCP auf %s beendet", n)
	}
	defer func() {
		for n := range leitungen {
			zu(n)
		}
	}()
	letzterFehler := ""
	for {
		soll := []Schnittstelle{}
		if eingeschaltet(d.Einstellungen()) {
			soll = Schnittstellen()
		}
		for n := range leitungen {
			if !slices.ContainsFunc(soll, func(s Schnittstelle) bool { return s.Name == n }) {
				zu(n)
			}
		}
		fehler := ""
		for _, s := range soll {
			if leitungen[s.Name] != nil {
				continue
			}
			l, err := lausche(ctx, s.Name, dhcpv4.ServerPort)
			if err != nil {
				fehler = fmt.Sprintf("DHCP startet auf %s nicht: %v", s.Name, err)
				continue
			}
			leitungen[s.Name] = l
			log.Printf("DHCP läuft auf %s", s.Name)
			go d.bediene(l, s.Name)
		}
		if fehler != "" && fehler != letzterFehler {
			log.Print(fehler)
		}
		letzterFehler = fehler
		aktiv := []string{}
		for n := range leitungen {
			aktiv = append(aktiv, n)
		}
		slices.Sort(aktiv)
		d.mu.Lock()
		d.aktiv, d.fehler = aktiv, fehler
		d.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-takt.C:
		}
	}
}

func (d *Dienst) bediene(l net.PacketConn, name string) {
	puffer := make([]byte, 1500)
	for {
		n, _, err := l.ReadFrom(puffer)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		frage, err := dhcpv4.FromBytes(puffer[:n])
		if err != nil {
			continue
		}
		alle := Schnittstellen()
		i := slices.IndexFunc(alle, func(s Schnittstelle) bool { return s.Name == name })
		if i < 0 {
			continue
		}
		antwort := d.antworte(frage, alle[i])
		if antwort == nil {
			continue
		}
		if _, err := l.WriteTo(antwort.ToBytes(), ziel(frage, antwort)); err != nil {
			log.Printf("DHCP auf %s: Antwort nicht geschickt: %v", name, err)
		}
	}
}

// ziel: über das Relay, direkt bei einer Verlängerung, sonst an alle.
func ziel(frage, antwort *dhcpv4.DHCPv4) *net.UDPAddr {
	switch {
	case !leer(frage.GatewayIPAddr):
		return &net.UDPAddr{IP: frage.GatewayIPAddr, Port: dhcpv4.ServerPort}
	case antwort.MessageType() == dhcpv4.MessageTypeAck && !leer(frage.ClientIPAddr):
		return &net.UDPAddr{IP: frage.ClientIPAddr, Port: dhcpv4.ClientPort}
	}
	return &net.UDPAddr{IP: net.IPv4bcast, Port: dhcpv4.ClientPort}
}

func leer(ip net.IP) bool { return len(ip) == 0 || ip.IsUnspecified() }

func addr(ip net.IP) netip.Addr {
	a, _ := netip.AddrFromSlice(ip)
	a = a.Unmap()
	if !a.IsValid() || a.IsUnspecified() {
		return netip.Addr{}
	}
	return a
}

// netzZu sucht das Netz, aus dem die Anfrage kommt, und die Adresse, unter der
// der Server dort erreichbar ist.
func netzZu(e *einstellungen.Einstellungen, relay netip.Addr, s Schnittstelle) (*einstellungen.Netz, netip.Prefix, netip.Addr) {
	for i := range e.Netze {
		n := &e.Netze[i]
		p, err := netip.ParsePrefix(n.Bereich)
		if err != nil || !p.Addr().Is4() || n.DHCP == nil || !n.DHCP.An {
			continue
		}
		if relay.IsValid() {
			if p.Contains(relay) {
				return n, p.Masked(), s.Adressen[0].Addr()
			}
			continue
		}
		for _, a := range s.Adressen {
			if p.Contains(a.Addr()) {
				return n, p.Masked(), a.Addr()
			}
		}
	}
	return nil, netip.Prefix{}, netip.Addr{}
}

func (d *Dienst) antworte(f *dhcpv4.DHCPv4, s Schnittstelle) *dhcpv4.DHCPv4 {
	if f.OpCode != dhcpv4.OpcodeBootRequest || len(f.ClientHWAddr) != 6 || len(s.Adressen) == 0 {
		return nil
	}
	e := d.Einstellungen()
	n, bereich, selbst := netzZu(e, addr(f.GatewayIPAddr), s)
	if n == nil {
		return nil
	}
	mac, jetzt := f.ClientHWAddr.String(), d.Jetzt()
	key := n.ID + "|" + mac
	d.mu.Lock()
	defer d.mu.Unlock()

	wahl := belegung{d: d, e: e, n: n, bereich: bereich, selbst: selbst, mac: mac, key: key, jetzt: jetzt}
	wunsch := addr(f.RequestedIPAddress())
	switch f.MessageType() {
	case dhcpv4.MessageTypeDiscover:
		ip := wahl.finde(wunsch)
		if !ip.IsValid() {
			log.Printf("DHCP: Im Netz %s ist keine Adresse mehr frei", n.Name)
			return nil
		}
		// Kurz vormerken, damit sie nicht zweimal angeboten wird.
		if alt, da := d.vergaben[key]; !da || alt.IP != ip || !jetzt.Before(alt.Bis) {
			if len(d.vergaben) >= maxVergaben && !d.raeumeAuf(jetzt) {
				return nil
			}
			d.vergaben[key] = Vergabe{n.ID, mac, ip, name(f), jetzt.Add(angebotDauer), klasse(f)}
		}
		return d.baue(f, dhcpv4.MessageTypeOffer, n, bereich, selbst, ip)

	case dhcpv4.MessageTypeRequest:
		if a := addr(f.ServerIdentifier()); a.IsValid() && a != selbst {
			delete(d.vergaben, key) // Das Gerät hat sich für einen anderen Server entschieden.
			return nil
		}
		if !wunsch.IsValid() {
			wunsch = addr(f.ClientIPAddr)
		}
		if !wunsch.IsValid() || wahl.finde(wunsch) != wunsch {
			return d.baue(f, dhcpv4.MessageTypeNak, n, bereich, selbst, netip.Addr{})
		}
		if _, da := d.vergaben[key]; !da && len(d.vergaben) >= maxVergaben && !d.raeumeAuf(jetzt) {
			return nil
		}
		v := Vergabe{n.ID, mac, wunsch, name(f), jetzt.Add(time.Duration(n.DHCP.Stunden) * time.Hour), klasse(f)}
		if v.Name == "" {
			v.Name = d.vergaben[key].Name
		}
		d.vergaben[key] = v
		if err := d.sichere(); err != nil {
			log.Printf("DHCP: %v", err)
		}
		return d.baue(f, dhcpv4.MessageTypeAck, n, bereich, selbst, wunsch)

	case dhcpv4.MessageTypeDecline:
		// Das Gerät hat gemerkt, dass die Adresse schon benutzt wird. Nur die
		// Adresse sperren, die es wirklich von hier bekommen hat.
		if v, da := d.vergaben[key]; da && v.IP == wunsch {
			d.gesperrt[wunsch] = jetzt.Add(sperrDauer)
			delete(d.vergaben, key)
			log.Printf("DHCP: %s ist im Netz %s schon belegt und wird eine Stunde ausgelassen", wunsch, n.Name)
		}
	case dhcpv4.MessageTypeRelease:
		// Der Eintrag bleibt, damit das Gerät seine Adresse wieder bekommt.
		if v, da := d.vergaben[key]; da && v.IP == addr(f.ClientIPAddr) {
			v.Bis = jetzt
			d.vergaben[key] = v
		}
	case dhcpv4.MessageTypeInform:
		return d.baue(f, dhcpv4.MessageTypeAck, n, bereich, selbst, netip.Addr{})
	}
	return nil
}

type belegung struct {
	d               *Dienst
	e               *einstellungen.Einstellungen
	n               *einstellungen.Netz
	bereich         netip.Prefix
	selbst          netip.Addr
	mac, key        string
	jetzt           time.Time
	belegt          map[netip.Addr]bool
	abgelaufenOrdng []Vergabe
}

// finde liefert die Adresse für das Gerät: eine feste, die bisherige, die
// gewünschte, eine unbenutzte und zuletzt die am längsten abgelaufene.
func (b *belegung) finde(wunsch netip.Addr) netip.Addr {
	b.belegt = map[netip.Addr]bool{b.selbst: true}
	if g, err := netip.ParseAddr(b.n.DHCP.Gateway); err == nil {
		b.belegt[g] = true
	}
	for _, g := range b.e.Geraete {
		for _, t := range g.IPs {
			ip, err := netip.ParseAddr(t)
			if err != nil || !b.bereich.Contains(ip) {
				continue
			}
			if g.MAC == b.mac {
				return ip
			}
			// Ohne MAC-Adresse ist unklar, wem sie gehört. Hat genau dieses
			// Gerät sie schon, darf es sie behalten.
			if g.MAC != "" || b.d.vergaben[b.key].IP != ip {
				b.belegt[ip] = true
			}
		}
	}
	for ip, bis := range b.d.gesperrt {
		if b.jetzt.Before(bis) {
			b.belegt[ip] = true
		}
	}
	benutzt := map[netip.Addr]bool{}
	for k, v := range b.d.vergaben {
		if k == b.key || v.Netz != b.n.ID {
			continue
		}
		if b.jetzt.Before(v.Bis) {
			b.belegt[v.IP] = true
		} else {
			benutzt[v.IP] = true
			b.abgelaufenOrdng = append(b.abgelaufenOrdng, v)
		}
	}
	von, _ := netip.ParseAddr(b.n.DHCP.Von)
	bis, _ := netip.ParseAddr(b.n.DHCP.Bis)
	frei := func(ip netip.Addr) bool {
		return ip.IsValid() && !ip.Less(von) && !bis.Less(ip) && !b.belegt[ip]
	}
	if alt := b.d.vergaben[b.key].IP; frei(alt) {
		return alt
	}
	if frei(wunsch) {
		return wunsch
	}
	for ip := von; !bis.Less(ip); ip = ip.Next() {
		if frei(ip) && !benutzt[ip] {
			return ip
		}
	}
	slices.SortFunc(b.abgelaufenOrdng, func(x, y Vergabe) int { return cmp.Or(x.Bis.Compare(y.Bis), x.IP.Compare(y.IP)) })
	for _, v := range b.abgelaufenOrdng {
		if frei(v.IP) {
			return v.IP
		}
	}
	return netip.Addr{}
}

func (d *Dienst) baue(f *dhcpv4.DHCPv4, art dhcpv4.MessageType, n *einstellungen.Netz, p netip.Prefix, selbst, ip netip.Addr) *dhcpv4.DHCPv4 {
	server := net.IP(selbst.AsSlice())
	m := []dhcpv4.Modifier{dhcpv4.WithMessageType(art), dhcpv4.WithServerIP(server), dhcpv4.WithOption(dhcpv4.OptServerIdentifier(server))}
	if art != dhcpv4.MessageTypeNak {
		dns := []net.IP{server}
		if d.WeitereDNS != nil {
			for _, a := range d.WeitereDNS() {
				if a.Is4() && a != selbst && len(dns) < 4 {
					dns = append(dns, a.AsSlice())
				}
			}
		}
		m = append(m, dhcpv4.WithNetmask(net.CIDRMask(p.Bits(), 32)), dhcpv4.WithDNS(dns...))
		if g, err := netip.ParseAddr(n.DHCP.Gateway); err == nil {
			m = append(m, dhcpv4.WithRouter(g.AsSlice()))
		}
	}
	if ip.IsValid() {
		m = append(m, dhcpv4.WithYourIP(ip.AsSlice()), dhcpv4.WithLeaseTime(uint32(n.DHCP.Stunden*3600)))
	}
	a, err := dhcpv4.NewReplyFromRequest(f, m...)
	if err != nil {
		return nil
	}
	return a
}

// name übernimmt nur harmlose Zeichen, das Gerät schickt den Namen selbst.
func name(f *dhcpv4.DHCPv4) string   { return harmlos(f.HostName()) }
func klasse(f *dhcpv4.DHCPv4) string { return harmlos(f.ClassIdentifier()) }

func harmlos(s string) string {
	s = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			return r
		}
		return -1
	}, s)
	return s[:min(len(s), 60)]
}

// raeumeAuf entfernt abgelaufene Einträge. mu ist gehalten.
func (d *Dienst) raeumeAuf(jetzt time.Time) bool {
	n := len(d.vergaben)
	for k, v := range d.vergaben {
		if !jetzt.Before(v.Bis) {
			delete(d.vergaben, k)
		}
	}
	return len(d.vergaben) < n
}

func (d *Dienst) sichere() error {
	l := make([]Vergabe, 0, len(d.vergaben))
	for _, v := range d.vergaben {
		l = append(l, v)
	}
	roh, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err := os.WriteFile(d.datei+".neu", roh, 0o600); err != nil {
		return err
	}
	return os.Rename(d.datei+".neu", d.datei)
}

// Suche fragt in jedes angeschlossene Netz, ob dort schon ein anderer
// DHCP-Server antwortet. Zwei Server im selben Netz stören sich.
func Suche(ctx context.Context) ([]Fund, error) {
	var (
		mu     sync.Mutex
		aus    = []Fund{}
		fehler []error
		alle   sync.WaitGroup
	)
	schnittstellen, eigene := Schnittstellen(), map[string]bool{}
	for _, s := range schnittstellen {
		for _, a := range s.Adressen {
			eigene[a.Addr().String()] = true
		}
	}
	for _, s := range schnittstellen {
		alle.Go(func() {
			f, err := suche(ctx, s)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				fehler = append(fehler, fmt.Errorf("%s: %w", s.Name, err))
			}
			for _, x := range f {
				if !eigene[x.Server] && !slices.Contains(aus, x) {
					aus = append(aus, x)
				}
			}
		})
	}
	alle.Wait()
	return aus, errors.Join(fehler...)
}

// Fund ist ein fremder DHCP-Server.
type Fund struct {
	Schnittstelle string `json:"schnittstelle"`
	Server        string `json:"server"`
}

func suche(ctx context.Context, s Schnittstelle) ([]Fund, error) {
	l, err := lausche(ctx, s.Name, dhcpv4.ClientPort)
	if err != nil {
		return nil, err
	}
	defer l.Close()
	i, err := net.InterfaceByName(s.Name)
	if err != nil {
		return nil, err
	}
	f, err := dhcpv4.NewDiscovery(i.HardwareAddr, dhcpv4.WithBroadcast(true))
	if err != nil {
		return nil, err
	}
	aus := []Fund{}
	puffer := make([]byte, 1500)
	for range 2 {
		if _, err := l.WriteTo(f.ToBytes(), &net.UDPAddr{IP: net.IPv4bcast, Port: dhcpv4.ServerPort}); err != nil {
			return aus, err
		}
		_ = l.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
		for {
			n, _, err := l.ReadFrom(puffer)
			if err != nil {
				break
			}
			a, err := dhcpv4.FromBytes(puffer[:n])
			if err != nil || a.TransactionID != f.TransactionID || a.MessageType() != dhcpv4.MessageTypeOffer {
				continue
			}
			if x := (Fund{s.Name, addr(a.ServerIdentifier()).String()}); !slices.Contains(aus, x) {
				aus = append(aus, x)
			}
		}
	}
	return aus, nil
}
