// Package schutzcheck zeigt, ob ein Gerät wirklich über den Blocker fragt. Es
// erkennt nur, es verhindert nichts. Es hängt von keinem anderen Paket ab,
// damit auch der DNS-Dienst es einbinden kann.
package schutzcheck

import (
	"crypto/rand"
	"fmt"
	"math/bits"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// Fehler ist für die Anzeige gedacht.
type Fehler string

func (f Fehler) Error() string { return string(f) }

// Domain steht hinter den Einmal-Namen. Die Endung internal ist für private
// Netze reserviert, außerhalb gibt es die Namen also nie.
const Domain = "schutzcheck.internal"

// Hinweis gehört neben jedes Ergebnis.
const Hinweis = "Der Schutz-Check erkennt nur, ob ein Gerät den Blocker fragt. Er verhindert nicht, dass es ihn umgeht."

const (
	namenJeTest = 4 // Mit zwei DNS-Servern landet oft nur ein Teil hier.
	wartezeit   = 10 * time.Second
	ablauf      = 2 * time.Minute
	testGilt    = 7 * 24 * time.Hour
	maxTests    = 200
	maxJeIP     = 5
	maxAdressen = 8

	frisch     = 24 * time.Hour // So lange nichts gefragt heißt „lange nichts“.
	eben       = 2 * time.Hour
	stundenDa  = 4 // verschiedene Stunden, in denen das Gerät da war
	merken     = 30 * 24 * time.Hour
	maxGefragt = 5000
	maxDa      = 2000
)

type test struct {
	ip           netip.Addr
	seit         time.Time
	da           uint8 // ein Bit je Name
	adressen     []netip.Addr
	ueberAnderes bool
}

type letzter struct {
	urteil Urteil
	mac    string
}

type frage struct {
	id   string
	zeit time.Time
}

// anwesend merkt sich die letzten 24 Stunden, das unterste Bit ist die Stunde
// von zuletzt.
type anwesend struct {
	zuletzt time.Time
	stunden uint32
}

// Dienst sammelt Hinweise. Die Rückrufe werden vor dem ersten Aufruf gesetzt
// und dürfen fehlen.
type Dienst struct {
	Jetzt func() time.Time
	// MAC liefert die Hardware-Adresse, soweit bekannt.
	MAC func(netip.Addr) string
	// Router meldet, ob die Adresse zum Router gehört.
	Router func(netip.Addr) bool

	mu      sync.Mutex
	beginn  time.Time
	tests   map[string]*test
	letzte  map[netip.Addr]letzter
	gefragt map[netip.Addr]frage
	frueher map[string]time.Time // letzte Frage je Kennung und je MAC
	da      map[string]anwesend  // je MAC
}

func Neu() *Dienst {
	return &Dienst{
		Jetzt: time.Now, MAC: func(netip.Addr) string { return "" }, Router: func(netip.Addr) bool { return false },
		tests: map[string]*test{}, letzte: map[netip.Addr]letzter{}, gefragt: map[netip.Addr]frage{}, frueher: map[string]time.Time{}, da: map[string]anwesend{},
	}
}

func rein(ip netip.Addr) netip.Addr { return ip.Unmap().WithZone("") }

// Test nennt die Namen, die der Browser jetzt abrufen soll. Jeder Name kommt
// nur einmal vor, deshalb kann ihn kein Zwischenspeicher beantworten.
type Test struct {
	Token string   `json:"token"`
	Namen []string `json:"namen"`
	// Wartezeit in Sekunden, danach steht das Ergebnis fest.
	Wartezeit int `json:"wartezeit"`
}

// Beginne startet einen Test für das Gerät, das die Seite offen hat.
func (d *Dienst) Beginne(ip netip.Addr) (Test, error) {
	ip = rein(ip)
	jetzt := d.Jetzt()
	d.mu.Lock()
	defer d.mu.Unlock()
	aeltester, eigene := "", 0
	for k, t := range d.tests {
		if alter := jetzt.Sub(t.seit); alter > ablauf || alter < 0 {
			delete(d.tests, k)
		} else if t.ip == ip {
			eigene++
			if aeltester == "" || t.seit.Before(d.tests[aeltester].seit) {
				aeltester = k
			}
		}
	}
	if eigene >= maxJeIP {
		delete(d.tests, aeltester)
	}
	if len(d.tests) >= maxTests {
		return Test{}, Fehler("Gerade laufen zu viele Tests. Versuche es in zwei Minuten noch einmal.")
	}
	aus := Test{Token: strings.ToLower(rand.Text()), Wartezeit: int(wartezeit / time.Second)}
	d.tests[aus.Token] = &test{ip: ip, seit: jetzt}
	for i := range namenJeTest {
		aus.Namen = append(aus.Namen, fmt.Sprintf("%s-%d.%s", aus.Token, i, Domain))
	}
	return aus, nil
}

// Nimm bekommt jeden angefragten Namen. Wahr heißt: Der Name gehört zum
// Schutz-Check. Er ist dann sofort mit NXDOMAIN zu beantworten und gehört weder
// ins Protokoll noch zu einem Anbieter. Manche Geräte hängen noch die Domain des
// Heimnetzes an.
func (d *Dienst) Nimm(name string, ip netip.Addr) bool {
	i := strings.Index(name, "."+Domain)
	if i < 0 {
		return name == Domain
	}
	if rest := name[i+1+len(Domain):]; rest != "" && rest[0] != '.' {
		return false
	}
	token, nr, ok := strings.Cut(name[:i], "-")
	if !ok || len(nr) != 1 || nr[0] < '0' || nr[0] >= '0'+namenJeTest {
		return true
	}
	ip = rein(ip)
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.tests[token]
	if t == nil || d.Jetzt().Sub(t.seit) > ablauf {
		return true
	}
	t.da |= 1 << (nr[0] - '0')
	if !slices.Contains(t.adressen, ip) && len(t.adressen) < maxAdressen {
		t.adressen = append(t.adressen, ip)
	}
	return true
}

// Ergebnis eines Tests.
type Ergebnis struct {
	Laeuft     bool `json:"laeuft"` // noch einmal nachfragen
	Angekommen int  `json:"angekommen"`
	Von        int  `json:"von"`
	// Adressen, von denen die DNS-Fragen kamen. Sie dürfen von der Adresse
	// abweichen, mit der die Seite geladen wurde, etwa IPv6 statt IPv4.
	Adressen []string `json:"adressen"`
	// UeberAnderes: Gefragt hat ein anderes Gerät, meist der Router.
	UeberAnderes bool   `json:"ueber_anderes"`
	Urteil       Urteil `json:"urteil"`
}

// Ergebnis wertet einen Test aus. abgerufen meldet die Seite, sobald sie die
// Namen wirklich abgerufen hat, egal mit welchem Ausgang. Falsch heißt: Token
// unbekannt oder abgelaufen.
func (d *Dienst) Ergebnis(token string, abgerufen bool) (Ergebnis, bool) {
	jetzt := d.Jetzt()
	d.mu.Lock()
	t := d.tests[token]
	if t == nil || jetzt.Sub(t.seit) > ablauf {
		d.mu.Unlock()
		return Ergebnis{}, false
	}
	k := *t
	k.adressen = slices.Clone(t.adressen)
	d.mu.Unlock()

	n := bits.OnesCount8(k.da)
	aus := Ergebnis{Angekommen: n, Von: namenJeTest, Adressen: []string{}}
	mac := d.MAC(k.ip) // ohne Sperre, das ist fremder Code
	for _, ip := range k.adressen {
		aus.Adressen = append(aus.Adressen, ip.String())
		if m := d.MAC(ip); ip != k.ip && !ip.IsLoopback() && (d.Router(ip) || m != "" && mac != "" && m != mac) {
			aus.UeberAnderes = true
		}
	}
	if n < namenJeTest && jetzt.Sub(k.seit) < wartezeit {
		aus.Laeuft = true
		aus.Urteil = Urteil{Zustand: Unbekannt, Satz: "Der Test läuft noch.", Rat: []string{}, Zeit: k.seit, Test: true}
		return aus, true
	}
	aus.Urteil = ausTest(n, abgerufen, aus.UeberAnderes)
	aus.Urteil.Zeit, aus.Urteil.Test = k.seit, true
	if aus.Urteil.Zustand != Unbekannt && !k.ip.IsLoopback() {
		d.mu.Lock()
		if _, da := d.letzte[k.ip]; da || len(d.letzte) < maxDa {
			d.letzte[k.ip] = letzter{aus.Urteil, mac}
		}
		d.mu.Unlock()
	}
	return aus, true
}

// Gefragt hält fest, dass ein Gerät den Blocker gefragt hat. id ist die Kennung
// aus dem Protokoll. Der Aufruf kostet meist nur einen Blick in eine Tabelle.
func (d *Dienst) Gefragt(id string, ip netip.Addr, zeit time.Time) {
	ip = rein(ip)
	if ip.IsLoopback() {
		return
	}
	d.mu.Lock()
	alt, da := d.gefragt[ip]
	d.mu.Unlock()
	if da && alt.id == id {
		if w := zeit.Sub(alt.zeit); w >= 0 && w < time.Minute {
			return
		}
	}
	mac := d.MAC(ip)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.beginne(zeit)
	if !da && len(d.gefragt) >= maxGefragt {
		raeume(d.gefragt, func(f frage) time.Time { return f.zeit }, zeit.Add(-frisch))
	}
	d.gefragt[ip] = frage{id, zeit}
	if len(d.frueher) >= maxGefragt {
		raeume(d.frueher, func(t time.Time) time.Time { return t }, zeit.Add(-merken))
	}
	if id != "" {
		d.frueher[id] = zeit
	}
	if mac != "" {
		d.frueher[mac] = zeit
	}
}

// Gesehen hält fest, dass ein Gerät nachweislich gerade im Netz ist. Ein bloßer
// Eintrag in einer Tabelle genügt nicht, das Gerät könnte längst schlafen.
func (d *Dienst) Gesehen(_ netip.Addr, mac string, zeit time.Time) {
	if mac == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.beginne(zeit)
	a, da := d.da[mac]
	if !da && len(d.da) >= maxDa {
		raeume(d.da, func(a anwesend) time.Time { return a.zuletzt }, zeit.Add(-frisch))
	}
	if w := zeit.Unix()/3600 - a.zuletzt.Unix()/3600; w < 0 || w >= 24 {
		a.stunden = 0
	} else {
		a.stunden = a.stunden << w & (1<<24 - 1)
	}
	a.stunden |= 1
	a.zuletzt = zeit
	d.da[mac] = a
}

// beginne: Erst ab der ersten Beobachtung lässt sich sagen, dass etwas fehlt.
func (d *Dienst) beginne(zeit time.Time) {
	if d.beginn.IsZero() || zeit.Before(d.beginn) {
		d.beginn = zeit
	}
}

// raeume entfernt alles vor grenze. Reicht das nicht, beginnt die Tabelle neu.
func raeume[K comparable, V any](m map[K]V, zeit func(V) time.Time, grenze time.Time) {
	n := len(m)
	for k, v := range m {
		if zeit(v).Before(grenze) {
			delete(m, k)
		}
	}
	if len(m) > n*9/10 {
		clear(m)
	}
}
