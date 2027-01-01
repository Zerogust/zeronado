// Package waechter lernt, womit Geräte mit festem Zweck normalerweise sprechen,
// und meldet, was davon abweicht. Er rechnet nur mit festen Regeln, lokal und
// ohne KI, und steht neben dem DNS-Weg. Auffällig heißt nicht gefährlich.
package waechter

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/waechter/vorgaben"
)

const (
	schlange    = 4096
	takt        = 10 * time.Second
	eiligNach   = time.Minute      // neue Ziele, Funde, Entscheidungen
	sonstNach   = 10 * time.Minute // reine Zähler, das schont Speicherkarten
	umfeldFrist = time.Minute
	maxDatei    = 64 << 20
)

type anfrage struct {
	id, domain    string
	ip            netip.Addr
	zeit          time.Time
	nx, blockiert bool
}

type umfeld struct {
	art     string
	erlaubt bool
	bis     time.Time
}

type stand struct {
	Geraete map[string]*geraet `json:"geraete"`
}

// Dienst beobachtet. Die Felder werden vor Laufe gesetzt und dürfen fehlen. Die
// Rückrufe kommen nacheinander aus Laufe, nie aus Nimm.
type Dienst struct {
	Jetzt func() time.Time
	// Art liefert die Geräteart als Symbolname der Oberfläche oder leer.
	Art func(geraet string, ip netip.Addr) string
	// Harmlos kennt zusätzliche Dienste, die nie als neu gelten sollen.
	Harmlos func(art, domain string) bool
	// Protokolliert ist falsch, wenn zu einem Gerät keine Domains
	// festgehalten werden sollen. Dann lernt der Wächter dort nichts.
	Protokolliert func(geraet string) bool
	// Auffaellig bekommt neue Funde und solche, deren Stufe gestiegen ist.
	Auffaellig func(Fund)

	einst     func() *vorgaben.Einstellungen
	pfad      string
	ein       chan anfrage
	verworfen atomic.Uint64
	umfelder  map[string]umfeld // nur in Laufe benutzt

	mu        sync.Mutex
	s         stand
	dreckig   bool
	eilig     bool
	gesichert time.Time
}

// Oeffne liest den letzten Stand. Eine beschädigte Datei hält den DNS-Dienst
// nicht auf, sie wird beiseitegelegt und das Lernen beginnt neu.
func Oeffne(ordner string, e func() *vorgaben.Einstellungen) (*Dienst, error) {
	d := &Dienst{Jetzt: time.Now, einst: e, pfad: filepath.Join(ordner, "waechter.json"), ein: make(chan anfrage, schlange), umfelder: map[string]umfeld{}}
	i, err := os.Stat(d.pfad)
	if err == nil {
		var roh []byte
		if i.Size() > maxDatei {
			err = errors.New("die Datei ist zu groß")
		} else if roh, err = os.ReadFile(d.pfad); err != nil {
			return nil, err
		} else {
			err = json.Unmarshal(roh, &d.s)
		}
		if err != nil {
			log.Printf("%s ist unlesbar, der Wächter lernt neu: %v", d.pfad, err)
			d.s = stand{}
			_ = os.Rename(d.pfad, d.pfad+".defekt")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	d.s.saeubere()
	return d, nil
}

func (s *stand) saeubere() {
	if s.Geraete == nil {
		s.Geraete = map[string]*geraet{}
	}
	for id, g := range s.Geraete {
		if g == nil || id == "" {
			delete(s.Geraete, id)
			continue
		}
		if g.Ziele == nil {
			g.Ziele = map[string]*ziel{}
		}
		for k, z := range g.Ziele {
			if z == nil {
				delete(g.Ziele, k)
			}
		}
		g.kuerze()
		g.Funde = slices.DeleteFunc(g.Funde, func(f *Fund) bool { return f == nil || titel[f.Art] == "" || f.Stufe.Rang() < 0 })
		g.begrenze()
	}
	for len(s.Geraete) > maxGeraete {
		s.entferneAeltestes()
	}
}

func (g *geraet) kuerze() {
	for len(g.Ziele) > maxZiele && g.platz(true) {
	}
}

func (s *stand) entferneAeltestes() {
	weg := ""
	for id, g := range s.Geraete {
		if weg == "" || g.Zuletzt.Before(s.Geraete[weg].Zuletzt) {
			weg = id
		}
	}
	delete(s.Geraete, weg)
}

// Nimm reicht einen Protokolleintrag weiter und wartet nie. Kommt der Wächter
// nicht nach, fällt der Eintrag weg.
func (d *Dienst) Nimm(e dnsdienst.Eintrag) {
	// Ohne Antwort hat das Gerät niemanden erreicht. Fällt das Internet aus,
	// fragen alle ständig neu, das ist nicht auffällig.
	nx := e.Ergebnis == "NXDOMAIN"
	if !nx && e.Ergebnis != "NOERROR" || e.Weg == dnsdienst.WegEigen || e.ID == "" || e.IP.IsLoopback() {
		return
	}
	// Unbenannte IPv6-Adressen wechseln ständig, dazu lässt sich nichts lernen.
	if strings.Contains(e.ID, ":") {
		return
	}
	select {
	case d.ein <- anfrage{e.ID, e.Domain, e.IP, e.Zeit, nx, e.Weg == dnsdienst.WegBlockiert}:
	default:
		d.verworfen.Add(1)
	}
}

// Laufe wertet aus, meldet und sichert, bis ctx endet.
func (d *Dienst) Laufe(ctx context.Context) {
	t := time.NewTicker(takt)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			d.arbeite()
			d.sichere(true)
			return
		case a := <-d.ein:
			d.werte(a)
		case <-t.C:
			d.melde()
			d.sichere(false)
			if n := d.verworfen.Swap(0); n > 0 {
				log.Printf("Wächter: %d Anfragen übersprungen, es kamen zu viele auf einmal", n)
			}
		}
	}
}

// arbeite leert die Schlange.
func (d *Dienst) arbeite() {
	for {
		select {
		case a := <-d.ein:
			d.werte(a)
		default:
			return
		}
	}
}

func (d *Dienst) umfeldZu(a anfrage) umfeld {
	jetzt := d.Jetzt()
	u, da := d.umfelder[a.id]
	if da && jetzt.Before(u.bis) && u.bis.Sub(jetzt) <= umfeldFrist {
		return u
	}
	if len(d.umfelder) >= 5000 {
		clear(d.umfelder)
	}
	u = umfeld{erlaubt: d.Protokolliert == nil || d.Protokolliert(a.id), bis: jetzt.Add(umfeldFrist)}
	if d.Art != nil {
		u.art = d.Art(a.id, a.ip)
	}
	d.umfelder[strings.Clone(a.id)] = u
	return u
}

// hole liefert den Lernstand und legt ihn bei Bedarf an. mu ist gehalten.
func (d *Dienst) hole(id string, zeit time.Time) *geraet {
	g := d.s.Geraete[id]
	if g == nil {
		if len(d.s.Geraete) >= maxGeraete {
			d.s.entferneAeltestes()
		}
		g = &geraet{Beginn: zeit, Ziele: map[string]*ziel{}}
		d.s.Geraete[strings.Clone(id)] = g
	}
	return g
}

// melde gibt fällige Funde weiter, die wichtigsten zuerst.
func (d *Dienst) melde() {
	e, jetzt := d.einst(), d.Jetzt()
	tag := jetzt.Format(datum)
	raus := []Fund{}
	d.mu.Lock()
	for id, g := range d.s.Geraete {
		if !e.Gilt(id, g.Art) {
			continue
		}
		g.Funde = slices.DeleteFunc(g.Funde, func(f *Fund) bool { return jetzt.Sub(f.Zuletzt) > altFund })
		var faellig []*Fund
		for _, f := range g.Funde {
			w := jetzt.Sub(f.Seit)
			if !f.Still && (f.Art != ArtNeu || w < 0 || w >= sammeln) {
				faellig = append(faellig, f)
			}
		}
		slices.SortStableFunc(faellig, func(a, b *Fund) int { return b.Stufe.Rang() - a.Stufe.Rang() })
		for _, f := range faellig {
			f.Still, d.eilig = true, true
			if f.Stufe.Rang() < e.MeldenAb.Rang() {
				continue
			}
			if g.Meldetag != tag {
				g.Meldetag, g.Gemeldet, g.Verschwiegen = tag, 0, 0
			}
			grenze := e.JeTag
			if f.Stufe == vorgaben.Hoch {
				grenze *= 2
			}
			if g.Gemeldet >= grenze {
				g.Verschwiegen++
				continue
			}
			g.Gemeldet++
			raus = append(raus, f.kopie())
		}
	}
	d.mu.Unlock()
	if d.Auffaellig != nil {
		for _, f := range raus {
			d.Auffaellig(f)
		}
	}
}

func (d *Dienst) sichere(sofort bool) {
	jetzt := time.Now()
	d.mu.Lock()
	seit := jetzt.Sub(d.gesichert)
	if !d.eilig && !d.dreckig || !sofort && seit < sonstNach && (!d.eilig || seit < eiligNach) {
		d.mu.Unlock()
		return
	}
	roh, err := json.Marshal(&d.s)
	eilig, dreckig := d.eilig, d.dreckig
	d.eilig, d.dreckig, d.gesichert = false, false, jetzt
	d.mu.Unlock()
	if err == nil {
		err = os.WriteFile(d.pfad+".neu", roh, 0o600)
	}
	if err == nil {
		err = os.Rename(d.pfad+".neu", d.pfad)
	}
	if err != nil {
		log.Printf("Wächter nicht gesichert: %v", err)
		d.mu.Lock()
		d.eilig, d.dreckig = d.eilig || eilig, d.dreckig || dreckig
		d.mu.Unlock()
	}
}

// Ziel ist eine Hauptdomain, mit der ein Gerät spricht.
type Ziel struct {
	Domain    string    `json:"domain"`
	Anzahl    int       `json:"anzahl"`
	Zuletzt   time.Time `json:"zuletzt"`
	Neu       bool      `json:"neu"`       // kam nach der Lernphase dazu
	Erlaubt   bool      `json:"erlaubt"`   // „Ist in Ordnung“
	Blockiert bool      `json:"blockiert"` // kam noch nie durch
}

// Stand beschreibt ein Gerät für die Oberfläche.
type Stand struct {
	Geraet     string `json:"geraet"`
	Ueberwacht bool   `json:"ueberwacht"`
	// Lernt, bis Lerntage vergangen sind und das Gerät an mindestens Noetig
	// Tagen etwas gefragt hat. Bisher zählt diese Tage.
	Lernt    bool      `json:"lernt"`
	Seit     time.Time `json:"seit"`
	Fertig   time.Time `json:"fertig,omitzero"`
	Lerntage int       `json:"lerntage"`
	Noetig   int       `json:"noetig"`
	Bisher   int       `json:"bisher"`
	// Anfragen je Stunde: Höchstwert und Schnitt der Stunden mit Anfragen.
	Hoechstens int `json:"hoechstens"`
	Schnitt    int `json:"schnitt"`
	// Vielfaeltig: spricht mit zu vielen Zielen, neue werden nicht gemeldet.
	Vielfaeltig bool `json:"vielfaeltig"`
	// Verschwiegen: heute wegen der Höchstzahl nicht gemeldet.
	Verschwiegen int    `json:"verschwiegen"`
	Ziele        []Ziel `json:"ziele"` // das häufigste zuerst
	Offen        []Fund `json:"offen"` // das jüngste zuerst
}

// Stand liefert, was über ein Gerät bekannt ist. Falsch heißt: noch nichts.
func (d *Dienst) Stand(id string) (Stand, bool) {
	e, tag := d.einst(), d.Jetzt().Format(datum)
	d.mu.Lock()
	defer d.mu.Unlock()
	g := d.s.Geraete[id]
	if g == nil {
		return Stand{}, false
	}
	s := Stand{
		Geraet: id, Ueberwacht: e.Gilt(id, g.Art), Lernt: g.Fertig.IsZero(), Seit: g.Beginn, Fertig: g.Fertig, Lerntage: e.Lerntage,
		Noetig: noetig(e.Lerntage), Bisher: g.Tage, Hoechstens: g.Ueblich[len(masse)-1], Vielfaeltig: g.Vielfaeltig, Ziele: []Ziel{}, Offen: g.offen(),
	}
	if g.Stunden > 0 {
		s.Schnitt = g.Summe / g.Stunden
	}
	if g.Meldetag == tag {
		s.Verschwiegen = g.Verschwiegen
	}
	for k, z := range g.Ziele {
		s.Ziele = append(s.Ziele, Ziel{k, int(z.Anzahl), time.Unix(z.Zuletzt, 0), z.Neu, z.OK, z.Blockiert})
	}
	slices.SortFunc(s.Ziele, func(a, b Ziel) int { return cmp.Or(b.Anzahl-a.Anzahl, cmp.Compare(a.Domain, b.Domain)) })
	return s, true
}

func (g *geraet) offen() []Fund {
	aus := []Fund{}
	for _, f := range g.Funde {
		aus = append(aus, f.kopie())
	}
	juengsteZuerst(aus)
	return aus
}

func juengsteZuerst(l []Fund) {
	slices.SortFunc(l, func(a, b Fund) int { return cmp.Or(b.Zuletzt.Compare(a.Zuletzt), cmp.Compare(a.ID, b.ID)) })
}

// Offene liefert die offenen Auffälligkeiten aller Geräte.
func (d *Dienst) Offene() []Fund {
	d.mu.Lock()
	defer d.mu.Unlock()
	aus := []Fund{}
	for _, g := range d.s.Geraete {
		aus = append(aus, g.offen()...)
	}
	juengsteZuerst(aus)
	return aus
}

// aendere führt f mit dem Lernstand eines bekannten Geräts aus.
func (d *Dienst) aendere(id string, f func(*geraet) bool) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	g := d.s.Geraete[id]
	if g == nil || !f(g) {
		return false
	}
	d.eilig = true
	return true
}

// InOrdnung schließt einen Fund. Seine Ziele gelten dauerhaft als erlaubt, die
// Menge künftig als üblich.
func (d *Dienst) InOrdnung(id, fund string) bool {
	return d.aendere(id, func(g *geraet) bool {
		i := slices.IndexFunc(g.Funde, func(f *Fund) bool { return f.ID == fund })
		if i < 0 {
			return false
		}
		f := g.Funde[i]
		g.Funde = slices.Delete(g.Funde, i, i+1)
		for j, m := range masse {
			if m.art == f.Art {
				g.Ueblich[j] = max(g.Ueblich[j], f.Anzahl)
			}
		}
		for _, z := range f.Ziele {
			g.erlaube(z)
		}
		return true
	})
}

// Erlaube merkt sich eine einzelne Domain dauerhaft als in Ordnung.
func (d *Dienst) Erlaube(id, domain string) bool {
	h := Hauptdomain(domain)
	return h != "" && d.aendere(id, func(g *geraet) bool { return g.erlaube(h) })
}

func (g *geraet) erlaube(haupt string) bool {
	z := g.Ziele[haupt]
	if z == nil {
		if !g.platz(true) {
			return false
		}
		z = new(ziel)
		g.Ziele[strings.Clone(haupt)] = z
	}
	z.OK, z.Neu = true, false
	g.streiche(haupt)
	return true
}

// Vergiss nimmt ein Ziel zurück. Fragt das Gerät es wieder an, gilt es als neu.
func (d *Dienst) Vergiss(id, domain string) bool {
	h := Hauptdomain(domain)
	return d.aendere(id, func(g *geraet) bool {
		_, da := g.Ziele[h]
		delete(g.Ziele, h)
		return da
	})
}

// Verwirf schließt einen Fund, ohne etwas zu erlauben.
func (d *Dienst) Verwirf(id, fund string) bool {
	return d.aendere(id, func(g *geraet) bool {
		n := len(g.Funde)
		g.Funde = slices.DeleteFunc(g.Funde, func(f *Fund) bool { return f.ID == fund })
		return len(g.Funde) < n
	})
}

// LerneNeu beginnt die Lernphase von vorn. Von Hand Erlaubtes bleibt.
func (d *Dienst) LerneNeu(id string) bool {
	jetzt := d.Jetzt()
	return d.aendere(id, func(g *geraet) bool {
		ziele := map[string]*ziel{}
		for k, z := range g.Ziele {
			if z.OK {
				ziele[k] = z
			}
		}
		*g = geraet{Art: g.Art, Beginn: jetzt, Zuletzt: g.Zuletzt, Ziele: ziele}
		return true
	})
}

// Loesche vergisst alles über ein Gerät.
func (d *Dienst) Loesche(id string) {
	d.aendere(id, func(*geraet) bool {
		delete(d.s.Geraete, id)
		return true
	})
}

// HaengeUm gibt den Lernstand an eine neue Kennung weiter, etwa wenn ein Gerät
// einen Namen bekommt. Gibt es dort schon einen, werden beide vereint.
func (d *Dienst) HaengeUm(alt, neu string) {
	if alt == neu || neu == "" {
		return
	}
	d.aendere(alt, func(a *geraet) bool {
		n := d.s.Geraete[neu]
		if n == nil {
			n = a
		} else {
			n.vereine(a)
		}
		for _, f := range n.Funde {
			f.Geraet = neu
		}
		delete(d.s.Geraete, alt)
		d.s.Geraete[neu] = n
		return true
	})
}

func (g *geraet) vereine(a *geraet) {
	if a.Beginn.Before(g.Beginn) {
		g.Beginn = a.Beginn
	}
	if g.Fertig.IsZero() || !a.Fertig.IsZero() && a.Fertig.Before(g.Fertig) {
		g.Fertig = a.Fertig
	}
	if a.Zuletzt.After(g.Zuletzt) {
		g.Zuletzt = a.Zuletzt
	}
	if g.Art == "" {
		g.Art = a.Art
	}
	g.Tage, g.Stunden, g.Summe = max(g.Tage, a.Tage), g.Stunden+a.Stunden, g.Summe+a.Summe
	g.Vielfaeltig = g.Vielfaeltig || a.Vielfaeltig
	for i, n := range a.Ueblich {
		g.Ueblich[i] = max(g.Ueblich[i], n)
	}
	for k, x := range a.Ziele {
		z := g.Ziele[k]
		if z == nil {
			g.Ziele[k] = x
			continue
		}
		z.Anzahl, z.Zuletzt = z.Anzahl+x.Anzahl, max(z.Zuletzt, x.Zuletzt)
		z.Neu, z.Blockiert, z.OK = z.Neu && x.Neu, z.Blockiert && x.Blockiert, z.OK || x.OK
	}
	g.Funde = append(g.Funde, a.Funde...)
	for k, z := range g.Ziele {
		if z.OK {
			g.streiche(k)
		}
	}
	g.kuerze()
	g.begrenze()
	if a.Meldetag >= g.Meldetag {
		if a.Meldetag > g.Meldetag {
			g.Gemeldet, g.Verschwiegen = 0, 0
		}
		g.Meldetag, g.Gemeldet, g.Verschwiegen = a.Meldetag, g.Gemeldet+a.Gemeldet, g.Verschwiegen+a.Verschwiegen
	}
}
