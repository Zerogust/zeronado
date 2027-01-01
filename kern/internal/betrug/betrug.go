// Package betrug erkennt Domains, die bekannten Marken zum Verwechseln ähnlich
// sehen, und solche, die erst seit kurzem registriert sind.
package betrug

import (
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// Stufen eines Befunds und die Punkte, ab denen sie gelten.
const (
	StufeHinweis    = "hinweis"
	StufeBlockieren = "blockieren"

	HinweisAb    = 40
	BlockierenAb = 70
)

// Merkmale, an denen eine Domain auffällt.
const (
	MerkmalZeichen    = "zeichen"    // ähnlich aussehende Zeichen
	MerkmalTippfehler = "tippfehler" // ein Buchstabe weicht ab
	MerkmalReizwort   = "reizwort"   // Markenname und Wort wie „login“
	MerkmalVorne      = "vorne"      // echte Domain steht nur vorn
	MerkmalEndung     = "endung"     // bei Betrug häufige Endung
	MerkmalHoster     = "hoster"     // Unterdomain eines Hosters
	MerkmalNeu        = "neu"        // erst seit kurzem registriert
)

// Befund begründet, warum eine Domain auffällt.
type Befund struct {
	Marke    string   `json:"marke,omitempty"`
	Echt     string   `json:"echt,omitempty"` // echte Domain der Marke
	Punkte   int      `json:"punkte"`
	Stufe    string   `json:"stufe"`
	Merkmale []string `json:"merkmale"`
	Text     string   `json:"text"` // ein ganzer Satz
}

type wort struct {
	text, schein string
	m            *marke
	// Vorkommende Zeichen als Bits. Damit fallen fast alle Vergleiche weg.
	tm, sm uint64
}

func maske(s string) (m uint64) {
	for i := range len(s) {
		m |= 1 << (s[i] & 63)
	}
	return m
}

type reiz struct{ punkte, art int }

var (
	woerter  []wort
	bekannt  = map[string]*marke{} // echte Domains, nil für Betreiber
	riskant  = map[string]bool{}   // Endungen
	reizwort = map[string][]reiz{} // nach Schein
	nachText = map[string]*wort{}
	gewohnt  = map[string]bool{} // keinTipp
)

func init() {
	for i := range marken {
		m := &marken[i]
		e := strings.Fields(m.echt)
		for _, d := range e {
			bekannt[d] = m
		}
		if m.worte == "" {
			m.worte, _, _ = strings.Cut(e[0], ".")
		}
		m.echt = e[0]
		for _, w := range strings.Fields(m.worte) {
			woerter = append(woerter, wort{w, schein(w), m, maske(w), maske(schein(w))})
		}
	}
	// Lange Wörter zuerst, damit „volksbanken“ vor „volksbank“ greift.
	slices.SortStableFunc(woerter, func(a, b wort) int { return len(b.text) - len(a.text) })
	for i := range woerter {
		nachText[woerter[i].text] = &woerter[i]
	}
	for _, d := range strings.Fields(keinTipp) {
		gewohnt[d] = true
	}
	for _, d := range strings.Fields(betreiber) {
		if bekannt[d] == nil {
			bekannt[d] = nil
		}
	}
	for _, d := range strings.Fields(nebendomains) {
		bekannt[d] = nil
	}
	for _, d := range strings.Fields(endungen) {
		riskant[d] = true
	}
	for _, r := range reizworte {
		for _, w := range strings.Fields(r.worte) {
			s := schein(w)
			reizwort[s] = append(reizwort[s], reiz{r.punkte, r.art})
		}
	}
}

// zerlegt ist eine Domain in ihren Teilen.
type zerlegt struct {
	ganz   string
	davor  string // Unterdomains samt Punkt am Ende
	kern   string // registrierter Name ohne Endung
	endung string
	hoster bool // Endung gehört einem Hoster, etwa pages.dev
}

func zerlege(domain string) (z zerlegt, ok bool) {
	domain = strings.ToLower(strings.TrimSuffix(domain, "."))
	if len(domain) > 253 {
		return z, false
	}
	endung, amtlich := publicsuffix.PublicSuffix(domain)
	// Namen aus dem Heimnetz haben keine öffentliche Endung.
	if !amtlich && !strings.Contains(endung, ".") || len(domain) < len(endung)+2 {
		return z, false
	}
	rest := domain[:len(domain)-len(endung)-1]
	i := strings.LastIndexByte(rest, '.') + 1
	return zerlegt{domain, rest[:i], rest[i:], endung, !amtlich}, rest[i:] != ""
}

// echt meldet Domains von Marken und Betreibern.
func (z *zerlegt) echt() bool {
	for d := z.ganz[len(z.davor):]; ; {
		if _, da := bekannt[d]; da {
			return true
		}
		i := strings.IndexByte(d, '.')
		if i < 0 {
			return false
		}
		d = d[i+1:]
	}
}

// Pruefe vergleicht eine Domain mit der Markenliste. Ohne Netz, ohne Sperren
// und ohne gemeinsamen veränderlichen Zustand.
func Pruefe(domain string) (Befund, bool) {
	z, ok := zerlege(domain)
	if !ok || z.echt() {
		return Befund{}, false
	}
	f := z.finde()
	if f.punkte < HinweisAb {
		return Befund{}, false
	}
	return f.befund(&z), true
}

// fund sammelt Punkte, bevor ein Befund daraus wird.
type fund struct {
	m       *marke
	punkte  int
	art     string // MerkmalZeichen, MerkmalTippfehler, MerkmalReizwort oder MerkmalVorne
	reizTxt string
	riskant bool
}

func (z *zerlegt) finde() fund {
	kern := z.kern
	if strings.HasPrefix(z.ganz, "xn--") || strings.Contains(z.ganz, ".xn--") {
		kern = lesbar(kern)
	}
	f := z.vorne()
	// Unter Endungen in fremder Schrift ist ein Name in dieser Schrift normal.
	if g := imNamen(kern); g.punkte > f.punkte && !strings.HasPrefix(z.endung, "xn--") {
		f = g
	}
	letzte := z.endung[strings.LastIndexByte(z.endung, '.')+1:]
	heikel := riskant[letzte] || z.hoster
	if f.m == nil && heikel && z.davor != "" {
		f = z.davorMarke(kern)
	}
	if f.m == nil {
		return f
	}
	if z.hoster && f.art == MerkmalReizwort && f.reizTxt == "" {
		return fund{} // etwa google.github.io, das Konto der Marke selbst
	}
	if heikel {
		f.punkte += 25
		f.riskant = true
	} else if f.m.regional && f.art == MerkmalReizwort {
		f.punkte = min(f.punkte, BlockierenAb-1)
	}
	f.punkte = min(f.punkte, 100)
	return f
}

// vorne sucht eine echte Domain am Anfang einer fremden, etwa
// dhl.de.beispiel.top oder paypal.com-login.example.
func (z *zerlegt) vorne() (f fund) {
	if z.davor == "" {
		return f
	}
	ende := len(z.davor) + len(z.kern)
	for i := 0; i < len(z.davor); {
		p := strings.IndexByte(z.ganz[i:], '.') + i + 1 // hinter dem ersten Punkt
		for j, punkte := p, 0; j < ende && punkte < 2; j++ {
			c := z.ganz[j]
			if c != '.' && c != '-' {
				continue
			}
			if m := bekannt[z.ganz[i:j]]; m != nil {
				// Ein angehängtes „com-login“ kommt bei echten Diensten nicht vor.
				f = fund{m: m, punkte: 50, art: MerkmalVorne}
				if c == '-' && j > len(z.davor) {
					f.punkte = 60
				}
				p, t := reize(schein(z.kern), m.art)
				f.punkte, f.reizTxt = f.punkte+p, t
				return f
			}
			if c == '-' {
				break
			}
			punkte++
		}
		i = p
	}
	// Dasselbe mit der Endung eines anderen Landes: gls-group.pl-b6w.example.
	letzte := z.davor[strings.LastIndexByte(z.davor[:len(z.davor)-1], '.')+1 : len(z.davor)-1]
	letzte, _, _ = strings.Cut(letzte, "-")
	land, _, strich := strings.Cut(z.kern, "-")
	if w := nachText[letzte]; w != nil && strich && strings.Contains(" de com net org info at ch pl nl fr it es cz ", " "+land+" ") {
		p, t := reize(schein(z.kern[len(land):]), w.m.art)
		return fund{m: w.m, punkte: 60 + p, art: MerkmalVorne, reizTxt: t}
	}
	return f
}

// imNamen sucht eine Marke im registrierten Namen.
func imNamen(kern string) (best fund) {
	sch := schein(kern)
	art := ersatz(kern, sch)
	km, sm := maske(kern), maske(sch)
	nimm := func(f fund) {
		if f.punkte > best.punkte {
			best = f
		}
	}
	for i := range woerter {
		w := &woerter[i]
		fehlt := w.tm &^ km
		if fehlt != 0 && w.sm&^sm != 0 && fehlt&(fehlt-1) != 0 {
			continue // weder enthalten noch um nur ein Zeichen anders
		}
		if kern == w.text {
			// Der bloße Name unter einer anderen Endung gehört oft der Marke
			// selbst oder einem Namensvetter.
			f := fund{m: w.m, punkte: 20, art: MerkmalReizwort}
			if w.m.mehrdeutig || w.m.regional {
				f.punkte = 0
			}
			return f
		}
		if j := strings.Index(kern, w.text); j >= 0 {
			nimm(w.imText(kern, j, len(w.text), 0))
		} else if j := strings.Index(sch, w.schein); j >= 0 && len(w.text) >= 5 && (art > 1 || len(w.text) > 5) {
			nimm(w.imText(sch, j, len(w.schein), art))
		} else if len(w.text) >= 6 && !w.m.mehrdeutig && !w.m.ohneTipp {
			nimm(w.tippfehler(kern))
		}
	}
	return best
}

// imText bewertet ein gefundenes Markenwort samt dem, was darum herum steht.
// ersatz ist 0, wenn das Wort buchstäblich dasteht.
func (w *wort) imText(s string, i, n, ersatz int) (f fund) {
	links, rechts := s[:i], s[i+n:]
	if ersatz == 0 {
		links, rechts = schein(links), schein(rechts)
	}
	// Ohne Trennstrich muss der Rest aus bekannten Wörtern bestehen, sonst
	// steckt die Marke nur zufällig in einem anderen Wort.
	l := links[strings.LastIndexByte(links, '-')+1:]
	r, _, _ := strings.Cut(rechts, "-")
	if !w.anhang(l) || !w.anhang(r) || l != "" && n < 5 {
		return f
	}
	p1, t1 := reize(links, w.m.art)
	p2, t2 := reize(rechts, w.m.art)
	if p2 > p1 {
		t1 = t2
	}
	p := min(p1+p2, 60)
	if p > 30 {
		p = 30 + (p-30)/2 // das zweite Wort zählt halb
	}
	f = fund{m: w.m, punkte: 20, art: MerkmalReizwort, reizTxt: t1}
	switch {
	case ersatz == ersatzSchrift:
		f.art, f.punkte = MerkmalZeichen, 90
	case ersatz == ersatzZiffer && !w.m.ohneTipp && !w.m.mehrdeutig:
		f.art, f.punkte = MerkmalZeichen, 75
	case ersatz != 0 && (n == len(s) || p >= 30):
		f.art, f.punkte = MerkmalZeichen, 50
	case ersatz != 0:
		return fund{}
	case w.m.mehrdeutig:
		f.punkte = 15
		if p < 30 {
			f.punkte = 5
		}
	case p == 0:
		f.punkte = 15
	}
	f.punkte += p
	return f
}

// anhang prüft, ob ein ohne Trennstrich angefügter Teil nur aus bekannten
// Wörtern besteht.
func (w *wort) anhang(s string) bool {
	if s == "" {
		return true
	}
	p, t := reizeTeil(s, w.m.art)
	return p > 0 && (!w.m.mehrdeutig || reizpunkte(t, w.m.art) >= 30)
}

// Arten, auf die ein Name eine Marke nachahmen kann.
const (
	ersatzBuchstabe = iota + 1 // l statt i
	ersatzZiffer               // 0 statt o, rn statt m, Akzente
	ersatzSchrift              // Zeichen aus fremden Schriften
)

func ersatz(kern, sch string) int {
	art := ersatzBuchstabe
	if len(kern) != len(sch) || strings.ContainsAny(kern, "01345") {
		art = ersatzZiffer
	}
	for _, r := range kern {
		if r >= 0x370 && zwillinge[r] != 0 {
			return ersatzSchrift
		}
	}
	return art
}

// reize sucht Reizwörter in einem Namen mit Trennstrichen.
func reize(s string, art int) (punkte int, text string) {
	beste := 0
	for t := range strings.SplitSeq(s, "-") {
		if p, w := reizeTeil(t, art); p > 0 {
			punkte += p
			if p > beste {
				beste, text = p, w
			}
		}
	}
	return min(punkte, 60), text
}

// reizeTeil zerlegt einen Teil vollständig in bekannte Wörter und Ziffern.
func reizeTeil(s string, art int) (punkte int, text string) {
	if s == "" || len(s) > 40 {
		return 0, ""
	}
	if p := reizpunkte(s, art); p > 0 {
		return p, s
	}
	for i := len(s) - 1; i > 1; i-- {
		if p := reizpunkte(s[:i], art); p > 0 {
			if q, w := reizeTeil(s[i:], art); q > 0 {
				if q > p {
					return p + q, w
				}
				return p + q, s[:i]
			}
		}
	}
	return 0, ""
}

func reizpunkte(s string, art int) (p int) {
	for _, r := range reizwort[s] {
		if r.art&art != 0 {
			p = max(p, r.punkte)
		}
	}
	return p
}

// tippfehler sucht das Markenwort mit genau einem Fehler, als ganzer Name
// oder neben einem Reizwort.
func (w *wort) tippfehler(kern string) (f fund) {
	if len(kern) < len(w.text)-1 || gewohnt[kern] {
		return f
	}
	if einFehler(kern, w.text) {
		return fund{m: w.m, punkte: 40, art: MerkmalTippfehler}
	}
	for t := range strings.SplitSeq(kern, "-") {
		if len(t) == len(kern) || gewohnt[t] || nachText[t] != nil || !einFehler(t, w.text) {
			continue
		}
		if p, txt := reize(schein(kern), w.m.art); p >= 30 {
			return fund{m: w.m, punkte: 30 + min(p, 45), art: MerkmalTippfehler, reizTxt: txt}
		}
	}
	return f
}

// davorMarke bewertet eine Marke in den Unterdomains. Das ist für sich üblich
// und zählt nur unter heiklen Endungen.
func (z *zerlegt) davorMarke(kern string) (f fund) {
	p, txt := 0, ""
	sammle := func(s string, m *marke) {
		q, t := reize(schein(s), m.art)
		if p += q; q > 0 && txt == "" {
			txt = t
		}
	}
	for t := range strings.FieldsFuncSeq(z.davor, func(r rune) bool { return r == '.' || r == '-' }) {
		w := nachText[t]
		if w == nil {
			continue
		}
		sammle(kern, w.m)
		for u := range strings.SplitSeq(strings.TrimSuffix(z.davor, "."), ".") {
			if u != t && u != "www" {
				sammle(u, w.m)
			}
		}
		if p < 30 {
			// Allein ganz vorn, etwa vinted.58274.sbs, reicht es für einen Hinweis.
			if !z.hoster && strings.TrimPrefix(z.davor, "www.") == t+"." {
				return fund{m: w.m, punkte: 15 + p, art: MerkmalReizwort, reizTxt: txt}
			}
			return f
		}
		return fund{m: w.m, punkte: 10 + min(p, 45), art: MerkmalReizwort, reizTxt: txt}
	}
	return f
}

func (f *fund) befund(z *zerlegt) Befund {
	b := Befund{Marke: f.m.name, Echt: f.m.echt, Punkte: f.punkte, Stufe: StufeHinweis, Merkmale: []string{f.art}}
	if f.punkte >= BlockierenAb {
		b.Stufe = StufeBlockieren
	}
	var t strings.Builder
	t.WriteString("Die Domain ähnelt " + f.m.name + " (" + f.m.echt + "), weil sie ")
	switch f.art {
	case MerkmalZeichen:
		t.WriteString("den Namen mit ähnlich aussehenden Zeichen nachahmt")
	case MerkmalTippfehler:
		t.WriteString("nur um einen Buchstaben vom Namen abweicht")
	case MerkmalVorne:
		t.WriteString("die echte Adresse nur voranstellt und in Wahrheit zu " + z.ganz[len(z.davor):] + " gehört")
	default:
		t.WriteString("den Namen verwendet, aber keine bekannte Adresse der Marke ist")
	}
	if f.reizTxt != "" {
		if f.art != MerkmalReizwort {
			b.Merkmale = append(b.Merkmale, MerkmalReizwort)
		}
		t.WriteString(", dazu das Reizwort „" + klar[f.reizTxt] + "“")
	}
	if f.riskant && z.hoster {
		b.Merkmale = append(b.Merkmale, MerkmalHoster)
		t.WriteString(", und nur eine Unterdomain des Hosters " + z.endung + " ist")
	} else if f.riskant {
		b.Merkmale = append(b.Merkmale, MerkmalEndung)
		t.WriteString(" und die bei Betrug häufige Endung ." + z.endung + " trägt")
	}
	t.WriteString(".")
	b.Text = t.String()
	return b
}
