// Package erkennung schätzt, was für ein Gerät hinter einer Adresse steckt. Sie
// wertet nur aus, was ohnehin vorbeikommt: Namen und Kennung aus DHCP, den
// Hersteller hinter der MAC-Adresse und typische Domains. Sie fragt keine
// Geräte ab.
package erkennung

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"

	"dnsblocker/internal/dhcp"
	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/listen"
)

// Ergebnis ist eine Schätzung mit Begründung.
type Ergebnis struct {
	Art        string `json:"art"` // Symbolname der Oberfläche oder leer
	Sicher     int    `json:"sicher"`
	Grund      string `json:"grund"`
	Name       string `json:"name"`
	Hersteller string `json:"hersteller"`
	MAC        string `json:"mac"`
}

// spuren sammelt, was eine Adresse gefragt hat.
type spuren struct {
	Alle    int            `json:"alle"`
	Treffer map[string]int `json:"treffer"` // Hinweis nach seiner Domain
	Zuletzt time.Time      `json:"zuletzt"`
	Name    string         `json:"name"`
}

type Dienst struct {
	Einstellungen func() *einstellungen.Einstellungen
	Vergaben      func() []dhcp.Vergabe
	Hersteller    func() (io.ReadCloser, error)
	// Gesehen darf fehlen. Es erfährt, wer gerade nachweislich im Netz ist.
	Gesehen func(ip netip.Addr, mac string, zeit time.Time)

	datei    string
	weck     chan struct{} // eine neue Adresse, deren MAC noch fehlt
	mu       sync.RWMutex
	spur     map[netip.Addr]*spuren
	macs     map[netip.Addr]string
	v6       map[netip.Addr]zuordnung
	router   map[string]bool // MAC-Adressen
	weg      netip.Addr      // der Router, über den dieser Server ins Internet geht
	klass    map[netip.Addr]dhcp.Vergabe
	klassMAC map[string]dhcp.Vergabe
	firma    map[string]string
	verlauf  map[string]*verlauf // je MAC
}

func Oeffne(ordner string, e func() *einstellungen.Einstellungen) *Dienst {
	d := &Dienst{Einstellungen: e, datei: filepath.Join(ordner, "erkennung.json"), spur: map[netip.Addr]*spuren{}, macs: map[netip.Addr]string{}, klass: map[netip.Addr]dhcp.Vergabe{}, firma: map[string]string{}, v6: map[netip.Addr]zuordnung{}, weck: make(chan struct{}, 1)}
	if roh, err := os.ReadFile(d.datei); err == nil {
		if json.Unmarshal(roh, &d.spur) != nil || d.spur == nil {
			d.spur = map[netip.Addr]*spuren{}
		}
	}
	d.verlauf = liesVerlauf(d.dateiMACs())
	return d
}

const maxSpuren = 2000

// hinweis: Wer diese Domain fragt, ist wahrscheinlich ein Gerät dieser Art.
// Bei haupt genügt das erst, wenn ein großer Teil der Anfragen dorthin geht,
// denn auch das Handy mit der passenden App fragt danach.
var hinweise = []struct {
	domain, art, text string
	haupt             bool
}{
	{"samsungcloudsolution.com", "tv", "Samsung-Fernseher", false},
	{"samsungcloudsolution.net", "tv", "Samsung-Fernseher", false},
	{"samsungqbe.com", "tv", "Samsung-Fernseher", false},
	{"lgtvsdp.com", "tv", "LG-Fernseher", false},
	{"lgtvcommon.com", "tv", "LG-Fernseher", false},
	{"firetvcaptiveportal.com", "tv", "Fire TV", false},
	{"roku.com", "tv", "Roku", true},
	{"ctest.cdn.nintendo.net", "game", "Nintendo-Konsole", false},
	{"conntest.nintendowifi.net", "game", "Nintendo-Konsole", false},
	{"playstation.net", "game", "PlayStation", true},
	{"xboxlive.com", "game", "Xbox", true},
	{"iphone-ld.apple.com", "phone", "iPhone", false},
	{"msftconnecttest.com", "laptop", "Windows", false},
	{"settings-win.data.microsoft.com", "laptop", "Windows", false},
	{"swscan.apple.com", "laptop", "Mac", false},
	{"connectivity-check.ubuntu.com", "laptop", "Linux", false},
	{"connectivitycheck.gstatic.com", "phone", "Android", true},
	{"version.home-assistant.io", "server", "Home Assistant", false},
	{"synology.com", "disk", "Synology", true},
	{"myqnapcloud.com", "disk", "QNAP", true},
	{"meethue.com", "bulb", "Philips Hue", true},
	{"philips-hue.com", "bulb", "Philips Hue", true},
	{"tuyaeu.com", "bulb", "Tuya", true},
	{"shelly.cloud", "bulb", "Shelly", true},
	{"tado.com", "temp", "tado", true},
	{"roborock.com", "robo", "Roborock", true},
	{"ecovacs.com", "robo", "Ecovacs", true},
	{"irobot.com", "robo", "iRobot", true},
	{"ring.com", "bell", "Ring", true},
}

// Nimm wertet eine Anfrage aus.
func (d *Dienst) Nimm(e dnsdienst.Eintrag) {
	if !d.Einstellungen().Erkennung.An || !e.IP.IsValid() || e.IP.IsLoopback() {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.spur[e.IP]
	if s == nil {
		if len(d.spur) >= maxSpuren {
			return
		}
		s = &spuren{Treffer: map[string]int{}}
		d.spur[e.IP] = s
		if e.IP.Is6() {
			// Handys wechseln ihre IPv6-Adresse oft. Je eher die MAC dazu
			// bekannt ist, desto eher gelten wieder die richtigen Regeln.
			select {
			case d.weck <- struct{}{}:
			default:
			}
		}
	}
	s.Alle++
	s.Zuletzt = e.Zeit
	for _, h := range hinweise {
		if e.Domain == h.domain || strings.HasSuffix(e.Domain, "."+h.domain) {
			s.Treffer[h.domain]++
		}
	}
}

// MAC liefert die Hardware-Adresse, soweit bekannt.
func (d *Dienst) MAC(ip netip.Addr) string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.macs[ip]
}

// Art liefert die Geräteart nur, wenn die Schätzung für eine automatische
// Zuordnung gut genug ist.
func (d *Dienst) Art(ip netip.Addr) string {
	if e := d.Zu(ip); e.Sicher >= 2 {
		return e.Art
	}
	return ""
}

// namen: Teil eines Gerätenamens oder der DHCP-Kennung. Genaueres steht zuerst.
var namen = []struct{ teil, art string }{
	{"ipad", "tablet"}, {"iphone", "phone"}, {"macbook", "laptop"}, {"imac", "laptop"}, {"macmini", "laptop"}, {"mac-mini", "laptop"},
	{"appletv", "tv"}, {"apple-tv", "tv"}, {"firetv", "tv"}, {"fire-tv", "tv"}, {"aftmm", "tv"}, {"chromecast", "tv"}, {"googletv", "tv"}, {"bravia", "tv"}, {"webostv", "tv"}, {"lgwebos", "tv"}, {"samsungtv", "tv"}, {"smart-tv", "tv"}, {"smarttv", "tv"}, {"fernseher", "tv"}, {"roku", "tv"},
	{"galaxy-tab", "tablet"}, {"tablet", "tablet"}, {"galaxy", "phone"}, {"pixel", "phone"}, {"oneplus", "phone"}, {"redmi", "phone"}, {"handy", "phone"}, {"fairphone", "phone"}, {"android", "phone"},
	{"playstation", "game"}, {"ps4", "game"}, {"ps5", "game"}, {"xbox", "game"}, {"nintendo", "game"}, {"steamdeck", "game"},
	{"roborock", "robo"}, {"deebot", "robo"}, {"roomba", "robo"}, {"tado", "temp"}, {"thermostat", "temp"}, {"doorbell", "bell"}, {"reolink", "bell"},
	{"shelly", "bulb"}, {"tasmota", "bulb"}, {"wled", "bulb"}, {"philips-hue", "bulb"}, {"esphome", "bulb"},
	{"diskstation", "disk"}, {"synology", "disk"}, {"qnap", "disk"}, {"truenas", "disk"}, {"proxmox", "server"}, {"homeassistant", "server"}, {"raspberrypi", "server"},
	{"desktop-", "laptop"}, {"laptop", "laptop"}, {"notebook", "laptop"}, {"thinkpad", "laptop"}, {"surface", "laptop"}, {"msft", "laptop"},
}

// firmen: Hersteller, die praktisch nur eine Art von Gerät bauen.
var firmen = []struct {
	teil, art string
	sicher    int
}{
	{"nintendo", "game", 3}, {"sony interactive", "game", 3}, {"roku", "tv", 3}, {"synology", "disk", 3}, {"qnap", "disk", 3},
	{"philips lighting", "bulb", 3}, {"signify", "bulb", 3}, {"shelly", "bulb", 3}, {"tuya", "bulb", 2}, {"espressif", "bulb", 2},
	{"roborock", "robo", 3}, {"ecovacs", "robo", 3}, {"irobot", "robo", 3}, {"tado", "temp", 3}, {"ring llc", "bell", 3}, {"reolink", "bell", 3},
	{"proxmox", "server", 2}, {"raspberry", "server", 1}, {"intel corp", "laptop", 1}, {"hisense", "tv", 1},
}

func artName(s string) (string, string) {
	s = strings.ToLower(s)
	for _, n := range namen {
		if strings.Contains(s, n.teil) {
			return n.art, n.teil
		}
	}
	return "", ""
}

// Zu fasst alles zusammen, was über eine Adresse bekannt ist.
func (d *Dienst) Zu(ip netip.Addr) Ergebnis {
	if !d.Einstellungen().Erkennung.An {
		return Ergebnis{}
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	v, da := d.klass[ip]
	s, m := d.spur[ip], d.macs[ip]
	if !da && m != "" {
		v = d.klassMAC[m] // dasselbe Gerät, hier mit seiner IPv6-Adresse
	}
	aus := Ergebnis{MAC: m, Name: v.Name}
	if aus.Name == "" && s != nil {
		aus.Name = s.Name
	}
	if x := d.verlauf[m]; aus.Name == "" && x != nil {
		aus.Name = x.Name
	}
	aus.Hersteller = d.herstellerZu(aus.MAC)
	setze := func(art string, sicher int, grund string) {
		if art != "" && sicher > aus.Sicher {
			aus.Art, aus.Sicher, aus.Grund = art, sicher, grund
		}
	}
	art, _ := artName(aus.Name)
	setze(art, 3, "Der Gerätename lautet „"+aus.Name+"“")
	f := strings.ToLower(aus.Hersteller)
	for _, x := range firmen {
		if f != "" && strings.Contains(f, x.teil) {
			setze(x.art, x.sicher, "Hersteller "+aus.Hersteller)
		}
	}
	if s != nil {
		beste := 0
		for _, h := range hinweise {
			n := s.Treffer[h.domain]
			if n == 0 || n <= beste || h.haupt && (s.Alle < 20 || n*2 < s.Alle) {
				continue
			}
			sicher := 2
			if h.haupt && h.art == "phone" {
				sicher = 1 // Auch Fernseher mit Android prüfen so die Verbindung.
			}
			if sicher >= aus.Sicher && aus.Sicher < 3 {
				aus.Art, aus.Sicher, aus.Grund, beste = h.art, sicher, "Fragt typische Adressen ab: "+h.text, n
			}
		}
	}
	art, _ = artName(v.Klasse)
	setze(art, 2, "Meldet sich als „"+v.Klasse+"“")
	return aus
}

// HerstellerZu nennt den Hersteller einer Hardware-Adresse, soweit bekannt.
func (d *Dienst) HerstellerZu(mac string) string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.herstellerZu(mac)
}

func (d *Dienst) herstellerZu(mac string) string {
	if len(mac) != 17 {
		return ""
	}
	h := strings.ReplaceAll(mac, ":", "")
	if zufaellig(mac) {
		return "Zufällige Adresse, typisch für Handys und Tablets"
	}
	for _, n := range []int{9, 7, 6} {
		if f := d.firma[h[:n]]; f != "" {
			return f
		}
	}
	return ""
}

// liesARP liest, welche Hardware-Adressen der Kern des Systems kennt.
func liesARP(r io.Reader) map[netip.Addr]string {
	aus := map[netip.Addr]string{}
	s := bufio.NewScanner(r)
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) < 6 || f[2] == "0x0" {
			continue
		}
		ip, err := netip.ParseAddr(f[0])
		if m := einstellungen.MAC(f[3]); err == nil && m != "" && m != "00:00:00:00:00:00" {
			aus[ip] = m
		}
	}
	return aus
}

// Laufe frischt die Angaben auf, bis ctx endet.
func (d *Dienst) Laufe(ctx context.Context) {
	takt := time.NewTicker(20 * time.Second)
	defer takt.Stop()
	defer d.sichere()
	letzteSicherung, naechsteNamen := time.Now(), time.Time{}
	for {
		if d.Einstellungen().Erkennung.An {
			d.frische()
			if time.Now().After(naechsteNamen) {
				d.holeNamen(ctx)
				naechsteNamen = time.Now().Add(10 * time.Minute)
			}
		}
		if time.Since(letzteSicherung) > 10*time.Minute {
			d.sichere()
			letzteSicherung = time.Now()
		}
		select {
		case <-ctx.Done():
			return
		case <-takt.C:
		case <-d.weck:
			// Der Kernel lernt die MAC erst mit der Antwort.
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}
}

func (d *Dienst) frische() {
	arp := map[netip.Addr]string{}
	if f, err := os.Open("/proc/net/arp"); err == nil {
		arp = liesARP(f)
		_ = f.Close()
	}
	jetzt := time.Now()
	nachbarn, err := liesNachbarn()
	if err != nil {
		log.Printf("Geräteerkennung: Nachbarn nicht lesbar: %v", err)
	}
	klass, klassMAC := map[netip.Addr]dhcp.Vergabe{}, map[string]dhcp.Vergabe{}
	vergaben := d.Vergaben()
	d.mu.RLock()
	fehlt, alt := len(d.firma) == 0, d.klass
	d.mu.RUnlock()
	var da []nachbar
	router := map[string]bool{}
	for _, n := range nachbarn {
		if _, gibt := arp[n.ip]; n.da || !gibt {
			arp[n.ip] = n.mac
		}
		if n.router {
			router[n.mac] = true
		}
		if n.da {
			da = append(da, n)
		}
	}
	for _, v := range vergaben {
		klass[v.IP], klassMAC[v.MAC] = v, v
		arp[v.IP] = v.MAC
		if a, gibt := alt[v.IP]; gibt && a.MAC == v.MAC && v.Bis.After(a.Bis) {
			da = append(da, nachbar{ip: v.IP, mac: v.MAC}) // hat gerade verlängert
		}
	}
	weg := standardweg()
	if m := arp[weg]; m != "" {
		router[m] = true
	}
	if d.Gesehen != nil {
		for _, n := range da {
			d.Gesehen(n.ip, n.mac, jetzt)
		}
	}
	firma := map[string]string{}
	if fehlt {
		if r, err := d.Hersteller(); err == nil {
			gleich := map[string]string{} // spart Speicher, viele Einträge nennen dieselbe Firma
			listen.LiesHersteller(r, func(p, n string) {
				if _, da := gleich[n]; !da {
					gleich[n] = strings.Clone(n)
				}
				firma[strings.Clone(p)] = gleich[n]
			})
			_ = r.Close()
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.behalteV6(arp, jetzt)
	d.macs, d.klass, d.klassMAC, d.router = arp, klass, klassMAC, router
	d.weg = weg
	if fehlt {
		d.firma = firma
	}
	aktiv := map[string]bool{}
	for _, n := range da {
		aktiv[n.mac] = true
	}
	for ip, s := range d.spur {
		frist := 30 * 24 * time.Hour
		if ip.Is6() {
			frist = 2 * 24 * time.Hour // danach ist die Adresse längst abgelöst
		}
		alter := jetzt.Sub(s.Zuletzt)
		if alter > frist {
			delete(d.spur, ip)
		} else if m := arp[ip]; m != "" && alter < 30*time.Second {
			aktiv[m] = true
		}
	}
	d.fuehre(jetzt, aktiv)
}

// holeNamen fragt den Router, wie die Geräte heißen.
func (d *Dienst) holeNamen(ctx context.Context) {
	server := d.Einstellungen().Erkennung.Namensserver
	if server == "" {
		return
	}
	d.mu.RLock()
	ips := []netip.Addr{}
	for ip := range d.spur {
		if ip.IsPrivate() {
			ips = append(ips, ip)
		}
	}
	d.mu.RUnlock()
	c := dns.Client{Net: "udp", Timeout: time.Second}
	aussetzer := 0
	for _, ip := range ips {
		if ctx.Err() != nil || aussetzer >= 3 {
			return
		}
		r, err := dns.ReverseAddr(ip.String())
		if err != nil {
			continue
		}
		m := new(dns.Msg)
		m.SetQuestion(r, dns.TypePTR)
		a, _, err := c.ExchangeContext(ctx, m, server)
		if err != nil {
			aussetzer++
			continue
		}
		aussetzer = 0
		i := slices.IndexFunc(a.Answer, func(x dns.RR) bool { _, ok := x.(*dns.PTR); return ok })
		if i < 0 {
			continue
		}
		// Der erste Teil genügt, dahinter steht die Domain des Routers.
		n, _, _ := strings.Cut(a.Answer[i].(*dns.PTR).Ptr, ".")
		if einstellungen.LokalerName(n) == "" || net.ParseIP(n) != nil {
			continue
		}
		d.mu.Lock()
		if s := d.spur[ip]; s != nil {
			s.Name = n
		}
		d.mu.Unlock()
	}
}

func (d *Dienst) sichere() {
	d.mu.RLock()
	spur, err1 := json.Marshal(d.spur)
	macs, err2 := json.Marshal(d.verlauf)
	d.mu.RUnlock()
	if err1 == nil {
		err1 = schreibe(d.datei, spur)
	}
	if err2 == nil {
		err2 = schreibe(d.dateiMACs(), macs)
	}
	if err := errors.Join(err1, err2); err != nil {
		log.Printf("Geräteerkennung: %v", err)
	}
}

func schreibe(pfad string, roh []byte) error {
	if err := os.WriteFile(pfad+".neu", roh, 0o600); err != nil {
		return err
	}
	return os.Rename(pfad+".neu", pfad)
}
