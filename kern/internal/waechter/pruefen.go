package waechter

import (
	"hash/maphash"
	"slices"
	"strings"
	"time"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/waechter/vorgaben"
)

const (
	maxGeraete   = 300
	maxZiele     = 400  // je Gerät
	maxFunde     = 30   // offene je Gerät
	maxFundZiele = 50   // genannte Domains je Fund
	maxNamen     = 1000 // verschiedene Namen je Gerät und Stunde

	sammeln    = 5 * time.Minute // Eine neue App bringt mehrere Ziele auf einmal.
	fensterNeu = 24 * time.Hour  // So lange kommen neue Ziele in denselben Fund.
	ruheFund   = 7 * 24 * time.Hour
	altFund    = 90 * 24 * time.Hour
	vieleNeue  = 10 // ab hier eine Stufe höher
	datum      = "2006-01-02"
)

// masse gelten je Stunde. Auffällig ist ein Wert, der ab erreicht und dazu das
// Vielfache des gewohnten Höchstwerts. Beim Vierfachen und Sechzehnfachen der
// Grenze steigt die Stufe. Die Reihenfolge steht auch in der Datei
// (geraet.Ueblich), das Speziellere kommt zuerst.
var masse = [4]struct {
	art        string
	ab, faktor int
	stufe      vorgaben.Stufe
}{
	{ArtTunnel, 30, 3, vorgaben.Mittel},
	{ArtZufall, 8, 3, vorgaben.Mittel},
	{ArtNX, 30, 3, vorgaben.Mittel},
	{ArtMenge, 300, 5, vorgaben.Niedrig},
}

type ziel struct {
	Zuletzt   int64  `json:"t"`
	Anzahl    uint32 `json:"n"`
	Neu       bool   `json:"neu,omitempty"` // kam erst nach der Lernphase dazu
	Blockiert bool   `json:"b,omitempty"`   // kam noch nie durch
	OK        bool   `json:"ok,omitempty"`  // von Hand für gut befunden
}

// geraet ist der Lernstand eines Geräts.
type geraet struct {
	Art     string           `json:"art"`
	Beginn  time.Time        `json:"beginn"`
	Fertig  time.Time        `json:"fertig,omitzero"` // Ende der Lernphase
	Zuletzt time.Time        `json:"zuletzt"`
	Tag     string           `json:"tag"`
	Tage    int              `json:"tage"` // Lerntage mit Anfragen
	Ueblich [len(masse)]int  `json:"ueblich"`
	Stunden int              `json:"stunden"` // Stunden mit Anfragen in der Lernphase
	Summe   int              `json:"summe"`   // Anfragen darin
	Ziele   map[string]*ziel `json:"ziele"`
	// Vielfaeltig: Das Gerät spricht mit so vielen Zielen, dass ein neues
	// nichts aussagt.
	Vielfaeltig  bool    `json:"vielfaeltig,omitempty"`
	Funde        []*Fund `json:"funde,omitempty"`
	Meldetag     string  `json:"meldetag,omitempty"`
	Gemeldet     int     `json:"gemeldet,omitempty"`
	Verschwiegen int     `json:"verschwiegen,omitempty"`

	std stunde
}

// stunde zählt die laufende Stunde.
type stunde struct {
	nr       int64
	anfragen int
	nx       int
	zufall   int
	lang     map[string]int // verschiedene lange Namen je Hauptdomain
	namen    map[uint64]struct{}
	ziele    [len(masse)][]string
	gemeldet [len(masse)]bool
}

var saat = maphash.MakeSeed()

// merke meldet, ob der Name für diesen Zweck in dieser Stunde neu ist.
func (s *stunde) merke(zweck int, name, haupt string) bool {
	if len(s.namen) >= maxNamen {
		return false
	}
	k := maphash.String(saat, name) + uint64(zweck)
	if _, da := s.namen[k]; da {
		return false
	}
	if s.namen == nil {
		s.namen, s.lang = map[uint64]struct{}{}, map[string]int{}
	}
	s.namen[k] = struct{}{}
	if z := &s.ziele[zweck]; len(*z) < maxFundZiele && !slices.Contains(*z, haupt) {
		*z = append(*z, strings.Clone(haupt))
	}
	return true
}

// wechsle schließt eine Stunde ab: In der Lernphase gilt ihr Höchstwert als
// üblich. Danach wächst er bei unauffälligen Stunden langsam mit.
func (g *geraet) wechsle(zeit time.Time, lerntage int) {
	nr := zeit.Unix()/3600 + 1 // 0 heißt: noch keine Stunde
	if s := &g.std; s.nr == nr || s.nr == nr+1 {
		return // Ein später Eintrag aus der Stunde davor zählt zur laufenden.
	} else if s.nr != 0 {
		lang := 0
		for _, n := range s.lang {
			lang = max(lang, n)
		}
		for i, n := range [len(masse)]int{lang, s.zufall, s.nx, s.anfragen} {
			if u := &g.Ueblich[i]; n <= *u {
				continue
			} else if g.Fertig.IsZero() {
				*u = n
			} else if !s.gemeldet[i] {
				*u += (n - *u + 9) / 10
			}
		}
		if g.Fertig.IsZero() && s.anfragen > 0 {
			g.Stunden++
			g.Summe += s.anfragen
		}
	}
	g.std = stunde{nr: nr}
	if !g.Fertig.IsZero() {
		return
	}
	if zeit.Before(g.Beginn) {
		g.Beginn = zeit // Die Uhr ging vor.
	}
	// Die Zeit allein genügt nicht: Das Gerät könnte aus gewesen sein oder die
	// Uhr nach dem Start um Jahre gesprungen.
	if zeit.Sub(g.Beginn) >= time.Duration(lerntage)*24*time.Hour && g.Tage >= noetig(lerntage) {
		g.Fertig = zeit
		return
	}
	if t := zeit.Format(datum); t != g.Tag {
		g.Tag = t
		g.Tage++
	}
}

// noetig: An so vielen der Lerntage muss das Gerät gefragt haben.
func noetig(lerntage int) int { return (lerntage + 3) / 4 }

// werte ordnet eine Anfrage ein.
func (d *Dienst) werte(a anfrage) {
	e := d.einst()
	haupt := Hauptdomain(a.domain)
	if !e.An || haupt == "" {
		return
	}
	u := d.umfeldZu(a)
	d.mu.Lock()
	g := d.s.Geraete[a.id]
	art := u.art
	if art == "" && g != nil {
		art = g.Art // nach einem Neustart fehlt die Schätzung kurz
	}
	bekannt := g != nil && g.Ziele[haupt] != nil
	d.mu.Unlock()
	if !u.erlaubt || !e.Gilt(a.id, art) {
		return
	}
	harmlos := !bekannt && (Infrastruktur(a.domain) || d.Harmlos != nil && d.Harmlos(art, a.domain)) // ohne Sperre, das ist fremder Code

	d.mu.Lock()
	defer d.mu.Unlock()
	g = d.hole(a.id, a.zeit)
	g.Art, g.Zuletzt, d.dreckig = art, a.zeit, true
	lernte := g.Fertig.IsZero()
	g.wechsle(a.zeit, e.Lerntage)
	d.eilig = d.eilig || lernte && !g.Fertig.IsZero()

	s, z := &g.std, g.Ziele[haupt]
	if !a.blockiert {
		s.anfragen++
		if !harmlos && (z == nil || !z.OK) {
			if langerName(a.domain, haupt) && s.merke(0, a.domain, haupt) {
				s.lang[strings.Clone(haupt)]++
			}
			if (z == nil || z.Neu) && zufaellig(haupt) && s.merke(1, haupt, haupt) {
				s.zufall++
			}
			if a.nx && s.merke(2, a.domain, haupt) {
				s.nx++
			}
		}
	}
	if !a.nx && !harmlos {
		d.zaehleZiel(g, a, haupt)
	}
	if !g.Fertig.IsZero() && !a.blockiert {
		d.pruefe(g, a, haupt)
	}
}

func (d *Dienst) zaehleZiel(g *geraet, a anfrage, haupt string) {
	z, lernt, melden := g.Ziele[haupt], g.Fertig.IsZero(), false
	if z == nil {
		if g.Vielfaeltig {
			return
		}
		if lernt && len(g.Ziele) >= maxZiele {
			g.Vielfaeltig = true
			return
		}
		if !g.platz(false) {
			return
		}
		haupt = strings.Clone(haupt)
		z = &ziel{Neu: !lernt, Blockiert: a.blockiert}
		g.Ziele[haupt] = z
		d.eilig, melden = true, !lernt
	}
	z.Anzahl++
	z.Zuletzt = a.zeit.Unix()
	if z.Blockiert && !a.blockiert {
		z.Blockiert = false
		if z.Neu {
			g.streiche(haupt)
			melden = true
		}
	}
	if melden {
		d.neuesZiel(g, a, haupt)
	}
}

// platz sorgt für Raum für ein weiteres Ziel. Gelerntes weicht nur, wenn auch
// das erlaubt ist, von Hand Erlaubtes nie.
func (g *geraet) platz(auchGelerntes bool) bool {
	if len(g.Ziele) < maxZiele {
		return true
	}
	weg := ""
	var w *ziel
	for k, z := range g.Ziele {
		if z.OK || !z.Neu && !auchGelerntes {
			continue
		}
		if w == nil || z.Neu && !w.Neu || z.Neu == w.Neu && z.Zuletzt < w.Zuletzt {
			weg, w = k, z
		}
	}
	delete(g.Ziele, weg)
	return w != nil
}

func (g *geraet) gewohnt() (n int) {
	for _, z := range g.Ziele {
		if !z.Neu {
			n++
		}
	}
	return n
}

// neuesZiel sammelt neue Ziele eines Tages in einem Fund.
func (d *Dienst) neuesZiel(g *geraet, a anfrage, haupt string) {
	i := slices.IndexFunc(g.Funde, func(f *Fund) bool {
		return f.Art == ArtNeu && f.Blockiert == a.blockiert && a.zeit.Sub(f.Seit) < fensterNeu
	})
	var f *Fund
	if i >= 0 {
		f = g.Funde[i]
	} else {
		eng := vorgaben.Eng(g.Art)
		f = &Fund{Art: ArtNeu, Stufe: vorgaben.Niedrig, Ueblich: g.gewohnt(), Blockiert: a.blockiert}
		if eng && !a.blockiert {
			f.Stufe = vorgaben.Mittel
		}
		// Fernseher fragen ständig neue Werbeadressen an. Ist die blockiert,
		// lohnt keine Meldung.
		f.Still = a.blockiert && !eng
		d.dazu(g, a, f)
	}
	f.Anzahl++
	f.Zuletzt = a.zeit
	if len(f.Ziele) < maxFundZiele {
		f.Ziele = append(f.Ziele, haupt)
	}
	if f.Anzahl == vieleNeue && !a.blockiert {
		f.Stufe, f.Still = hoeher(f.Stufe, 1), false
	}
	d.eilig = true
}

func hoeher(s vorgaben.Stufe, um int) vorgaben.Stufe {
	return vorgaben.Stufen[min(s.Rang()+um, len(vorgaben.Stufen)-1)]
}

// dazu legt einen Fund ab. Ist kein Platz, weicht der unwichtigste.
func (d *Dienst) dazu(g *geraet, a anfrage, f *Fund) {
	f.ID, f.Geraet, f.Seit, f.Zuletzt = einstellungen.NeueID(), a.id, a.zeit, a.zeit
	f.Lerntage = max(1, int(g.Fertig.Sub(g.Beginn)/(24*time.Hour)))
	g.Funde = append(g.Funde, f)
	g.begrenze()
}

func (g *geraet) begrenze() {
	for len(g.Funde) > maxFunde {
		weg := 0
		for i, f := range g.Funde {
			w := g.Funde[weg]
			if r := f.Stufe.Rang() - w.Stufe.Rang(); r < 0 || r == 0 && f.Zuletzt.Before(w.Zuletzt) {
				weg = i
			}
		}
		g.Funde = slices.Delete(g.Funde, weg, weg+1)
	}
}

// pruefe vergleicht die laufende Stunde mit dem Üblichen.
func (d *Dienst) pruefe(g *geraet, a anfrage, haupt string) {
	s := &g.std
	for i, n := range [len(masse)]int{s.lang[haupt], s.zufall, s.nx, s.anfragen} {
		m := &masse[i]
		grenze := max(m.ab, m.faktor*g.Ueblich[i])
		// Zufallsnamen und Tunnel erklären auch die Menge, eine Meldung genügt.
		if n < grenze || i >= 2 && slices.Contains(s.gemeldet[:i], true) {
			continue
		}
		s.gemeldet[i] = true
		stufe := m.stufe
		if n >= 16*grenze {
			stufe = hoeher(stufe, 2)
		} else if n >= 4*grenze {
			stufe = hoeher(stufe, 1)
		}
		ziele := s.ziele[i]
		if i == 0 {
			ziele = []string{haupt}
		}
		d.halteFest(g, a, i, n, stufe, ziele)
	}
}

// halteFest erneuert den offenen Fund derselben Art oder legt einen an. Wieder
// gemeldet wird er nur bei höherer Stufe oder nach langer Ruhe.
func (d *Dienst) halteFest(g *geraet, a anfrage, i, n int, stufe vorgaben.Stufe, ziele []string) {
	art := masse[i].art
	j := slices.IndexFunc(g.Funde, func(f *Fund) bool {
		return f.Art == art && (art != ArtTunnel || slices.Equal(f.Ziele, ziele))
	})
	if j < 0 {
		d.dazu(g, a, &Fund{Art: art, Stufe: stufe, Anzahl: n, Ueblich: g.Ueblich[i], Ziele: slices.Clone(ziele)})
		d.eilig = true
		return
	}
	f := g.Funde[j]
	if stufe.Rang() > f.Stufe.Rang() || a.zeit.Sub(f.Zuletzt) > ruheFund {
		f.Stufe, f.Still, d.eilig = stufe, false, true
	}
	if n >= f.Anzahl {
		f.Anzahl, f.Ueblich = n, g.Ueblich[i]
	}
	for _, z := range ziele {
		if len(f.Ziele) < maxFundZiele && !slices.Contains(f.Ziele, z) {
			f.Ziele = append(f.Ziele, z)
		}
	}
	f.Zuletzt = a.zeit
}

// streiche nimmt ein Ziel aus allen Funden und entfernt leere.
func (g *geraet) streiche(haupt string) {
	g.Funde = slices.DeleteFunc(g.Funde, func(f *Fund) bool {
		i := slices.Index(f.Ziele, haupt)
		if i < 0 {
			return false
		}
		f.Ziele = slices.Delete(f.Ziele, i, i+1)
		if f.Art == ArtNeu {
			f.Anzahl--
		}
		return len(f.Ziele) == 0
	})
}
