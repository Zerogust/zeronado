// Package regeln entscheidet, ob ein Gerät eine Domain erreichen darf.
package regeln

import (
	"net/netip"
	"slices"
	"strings"
	"time"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/listen"
)

// Wer ist der Absender einer Anfrage.
type Wer struct {
	Name   string
	Geraet string
	Gruppe string
	Netz   string
	// Automatisch heißt: Die Gruppe folgt aus Netz oder Geräteart.
	Automatisch bool
	gesperrt    bool
	pauseBis    time.Time
}

// Gesperrt meldet, ob dem Gerät das ganze Internet gesperrt ist.
func (w Wer) Gesperrt() bool { return w.gesperrt }

// Entscheidung ist das Ergebnis samt Begründung für Protokoll und Oberfläche.
type Entscheidung struct {
	Blockiert bool
	Grund     string
	Kategorie string
	Dienst    string
	Code      string // kurzer Grund, siehe CodeListe und die anderen
	// Kurz heißt: Ein Zeitkonto läuft mit. Das Gerät soll sich die Antwort nur
	// kurz merken, damit die Zeit stimmt und die Sperre bald greift.
	Kurz bool
	// Fest heißt: eine Regel, Freigabe oder Pause hat ausdrücklich erlaubt.
	// Dann werden auch Weiterleitungen (CNAME) nicht mehr geprüft.
	Fest bool
	// Probe heißt: Blocklisten melden nur, sie sperren nicht.
	Probe bool
}

type regel struct {
	einstellungen.Regel
	domain   string
	von, bis int // Minuten, von == -1 heißt immer
}

type netz struct {
	id, gruppe string
	bereich    netip.Prefix
}

// Umfeld weiß, was sich über eine Adresse im Netz herausfinden ließ.
type Umfeld interface {
	MAC(netip.Addr) string
	// Art ist leer, solange die Schätzung unsicher ist.
	Art(netip.Addr) string
}

// Probe weiß, welche Geräte gerade ohne Blocklisten laufen.
type Probe interface {
	Laeuft(schluessel string, jetzt time.Time) bool
}

// Probelauf steht vor dem Grund, wenn eine Liste sonst gesperrt hätte.
const Probelauf = "Probelauf: "

// Schluessel ist die Gerätekennung oder, falls unbekannt, die Adresse.
func (w Wer) Schluessel() string {
	if w.Geraet != "" {
		return w.Geraet
	}
	return w.Name
}

// Zustand ist nach dem Bau unveränderlich. Neue Einstellungen ergeben einen
// neuen Zustand, der den alten in einem Zug ablöst.
type Zustand struct {
	Umfeld Umfeld    // darf fehlen
	Zeiten Zeitstand // darf fehlen
	Probe  Probe     // darf fehlen
	// Betrug nennt den Grund, falls eine Domain nach Betrug aussieht, sonst "".
	// Darf fehlen.
	Betrug  func(domain string) string
	macs    map[string]*einstellungen.Geraet
	e       *einstellungen.Einstellungen
	index   *listen.Index
	kat     *listen.Kategorien
	geraete map[netip.Addr]*einstellungen.Geraet
	netze   []netz
	regeln  []regel
	frei    map[string]time.Time
	kiListe map[string]bool
	namen   namen
}

// Neu erwartet geprüfte Einstellungen.
func Neu(e *einstellungen.Einstellungen, index *listen.Index, kat *listen.Kategorien) *Zustand {
	z := &Zustand{e: e, index: index, kat: kat, namen: neueNamen(&e.DNS), geraete: map[netip.Addr]*einstellungen.Geraet{}, frei: map[string]time.Time{}, macs: map[string]*einstellungen.Geraet{}}
	for i := range e.Geraete {
		for _, m := range e.Geraete[i].AlleMACs() {
			z.macs[m] = &e.Geraete[i]
		}
		for _, s := range e.Geraete[i].IPs {
			if ip, err := netip.ParseAddr(s); err == nil {
				z.geraete[ip.Unmap()] = &e.Geraete[i]
			}
		}
	}
	for _, n := range e.Netze {
		if p, err := netip.ParsePrefix(n.Bereich); err == nil {
			z.netze = append(z.netze, netz{n.ID, n.Gruppe, p.Masked()})
		}
	}
	// Das kleinste passende Netz soll zuerst gefunden werden.
	slices.SortStableFunc(z.netze, func(a, b netz) int { return b.bereich.Bits() - a.bereich.Bits() })
	for _, r := range e.Regeln {
		if !r.An {
			continue
		}
		x := regel{Regel: r, domain: einstellungen.Domain(r.Domain), von: -1}
		if r.Von != "" {
			x.von, _ = einstellungen.Minuten(r.Von)
			x.bis, _ = einstellungen.Minuten(r.Bis)
		}
		z.regeln = append(z.regeln, x)
	}
	z.kiListe = make(map[string]bool, len(e.Pflege.Eintraege))
	for _, x := range e.Pflege.Eintraege {
		z.kiListe[einstellungen.Domain(x.Domain)] = true
	}
	for _, d := range e.Frei {
		z.frei[einstellungen.Domain(d.Domain)] = d.Bis
	}
	return z
}

// Einstellungen liefert die Einstellungen hinter diesem Zustand.
func (z *Zustand) Einstellungen() *einstellungen.Einstellungen { return z.e }

// Wer ordnet eine Adresse Gerät, Gruppe und Netz zu.
func (z *Zustand) Wer(ip netip.Addr) Wer {
	ip = ip.Unmap().WithZone("")
	w := Wer{Name: ip.String()}
	if g := z.geraet(ip); g != nil {
		w = Wer{Name: g.Name, Geraet: g.ID, Gruppe: g.Gruppe, gesperrt: g.Gesperrt, pauseBis: g.PauseBis}
	}
	gruppe := ""
	for _, n := range z.netze {
		if n.bereich.Contains(ip) {
			w.Netz, gruppe = n.id, n.gruppe
			break
		}
	}
	switch w.Gruppe {
	case einstellungen.OhneGruppe:
		w.Gruppe = ""
	case "":
		if gruppe == "" && z.Umfeld != nil && len(z.e.Erkennung.Gruppen) > 0 {
			gruppe = z.e.Erkennung.Gruppen[z.Umfeld.Art(ip)]
		}
		w.Gruppe, w.Automatisch = gruppe, gruppe != ""
	}
	return w
}

// geraet findet ein Gerät über seine Adresse oder, wenn die gewechselt hat,
// über seine MAC-Adresse.
func (z *Zustand) geraet(ip netip.Addr) *einstellungen.Geraet {
	if g := z.geraete[ip]; g != nil {
		return g
	}
	if z.Umfeld != nil && len(z.macs) > 0 {
		if m := z.Umfeld.MAC(ip); m != "" {
			return z.macs[m]
		}
	}
	return nil
}

// WerID sucht ein Gerät über seine Kennung oder eine Adresse.
func (z *Zustand) WerID(id string) (Wer, bool) {
	if ip, err := netip.ParseAddr(id); err == nil {
		return z.Wer(ip), true
	}
	for i := range z.e.Geraete {
		g := &z.e.Geraete[i]
		if g.ID != id {
			continue
		}
		if len(g.IPs) > 0 {
			ip, _ := netip.ParseAddr(g.IPs[0])
			return z.Wer(ip), true
		}
		return Wer{Name: g.Name, Geraet: g.ID, Gruppe: strings.TrimPrefix(g.Gruppe, einstellungen.OhneGruppe), gesperrt: g.Gesperrt, pauseBis: g.PauseBis}, true
	}
	return Wer{}, false
}

// WerVon ordnet einen Eintrag aus dem Protokoll zu. Fragt ein Gerät von
// unterwegs und hat keine feste Adresse, bleibt nur seine Kennung.
func (z *Zustand) WerVon(id string, ip netip.Addr) Wer {
	if !ip.IsValid() {
		if w, da := z.WerID(id); da {
			return w
		}
	}
	return z.Wer(ip)
}

// Adresse liefert die erste eingetragene Adresse eines Geräts.
func (z *Zustand) Adresse(geraet string) netip.Addr {
	for i := range z.e.Geraete {
		if g := &z.e.Geraete[i]; g.ID == geraet && len(g.IPs) > 0 {
			ip, _ := netip.ParseAddr(g.IPs[0])
			return ip.Unmap()
		}
	}
	return netip.Addr{}
}

// GeraetZu liefert die Kennung des Geräts mit dieser Adresse.
func (z *Zustand) GeraetZu(ip netip.Addr) string {
	if g := z.geraet(ip.Unmap().WithZone("")); g != nil {
		return g.ID
	}
	return ""
}

// Betrifft meldet, ob eine Auswahl für w gilt.
func Betrifft(fuer []string, w Wer) bool { return stufe(fuer, w) >= 0 }

// stufe: Gerät 3, Gruppe 2, Netz 1, alle 0, trifft nicht zu -1.
func stufe(fuer []string, w Wer) int {
	s := -1
	for _, f := range fuer {
		art, id, _ := strings.Cut(f, ":")
		switch {
		case f == "alle":
			s = max(s, 0)
		case art == "n" && id != "" && id == w.Netz:
			s = max(s, 1)
		case art == "g" && id != "" && id == w.Gruppe:
			s = max(s, 2)
		case art == "d" && id != "" && id == w.Geraet:
			return 3
		}
	}
	return s
}

// gilt prüft Wochentag und Uhrzeit. Was über Mitternacht läuft, gehört zu dem
// Tag, an dem es beginnt.
func (r *regel) gilt(jetzt time.Time) bool {
	tag, m := wochentag(jetzt), jetzt.Hour()*60+jetzt.Minute()
	switch {
	case r.von < 0:
	case r.von < r.bis:
		if m < r.von || m >= r.bis {
			return false
		}
	case m < r.bis:
		tag = (tag + 6) % 7
	case m < r.von:
		return false
	}
	return len(r.Tage) == 0 || slices.Contains(r.Tage, tag)
}

func (r *regel) nennt(kat, dienst string) bool {
	return nennt(r.Kategorien, r.Dienste, kat, dienst)
}

func nennt(kategorien, dienste []string, kat, dienst string) bool {
	return kat != "" && slices.Contains(kategorien, kat) || dienst != "" && slices.Contains(dienste, dienst)
}

func unter(name, domain string) bool {
	return name == domain || len(name) > len(domain) && strings.HasSuffix(name, domain) && name[len(name)-len(domain)-1] == '.'
}

var ebene = [...]string{"gilt für alle", "gilt für das Netz", "gilt für die Gruppe", "gilt direkt für das Gerät"}

// Entscheide prüft in dieser Reihenfolge: Gerätesperre, Pause, erlaubte
// Domains, Hausaufgabenzeit, nur erlaubte Seiten, Zeitkonten, eigene Regeln,
// Freigaben, Blocklisten. Bei mehreren Regeln gewinnt die genauere, danach
// Domain vor Dienst vor Kategorie und Erlauben vor Blockieren.
func (z *Zustand) Entscheide(w Wer, name string, jetzt time.Time) Entscheidung {
	kat, dienst := z.kat.Von(name)
	kurz := false
	aus := func(code string, fest bool, grund string) Entscheidung {
		return Entscheidung{Blockiert: code != "", Code: code, Fest: fest, Grund: grund, Kategorie: kat, Dienst: dienst, Kurz: kurz}
	}
	if w.gesperrt {
		return aus(CodeGesperrt, false, "Internet für dieses Gerät gesperrt")
	}
	if bis := z.RuheBis(w, jetzt); !bis.IsZero() {
		return aus(CodeRuhe, false, "Internet-Pause bis "+bis.Format("15:04")+" Uhr")
	}
	if jetzt.Before(z.e.PauseBis) || jetzt.Before(w.pauseBis) {
		return aus("", true, "Schutz pausiert")
	}

	var beste *regel
	punkte, bs := -1, 0
	for i := range z.regeln {
		r := &z.regeln[i]
		if r.domain != "" && !unter(name, r.domain) || r.domain == "" && !r.nennt(kat, dienst) {
			continue
		}
		s := stufe(r.Fuer, w)
		if s < 0 || !r.gilt(jetzt) {
			continue
		}
		p := s * 8
		if r.domain != "" {
			p += 4
		} else if slices.Contains(r.Dienste, dienst) {
			p += 2
		}
		if r.Erlauben {
			p++
		}
		if p > punkte {
			beste, punkte, bs = r, p, s
		}
	}
	if beste != nil && beste.Erlauben && beste.domain != "" {
		return aus("", true, "Regel: "+beste.domain+" erlaubt, "+ebene[bs])
	}
	erlaubt, frei := beste != nil && beste.Erlauben, z.freigegeben(name, jetzt)
	if !frei && !z.LernenBis(w, jetzt).IsZero() {
		if g := z.lernSperre(w, kat, dienst, beste); g != "" {
			return aus(CodeLernen, false, g)
		}
	}
	if !erlaubt && !frei && stufe(z.e.Kinder.NurErlaubt, w) >= 0 {
		return aus(CodeNurErlaubt, false, "Nur erlaubte Seiten sind offen")
	}
	for _, k := range z.treffend(w, kat, dienst) {
		kurz = true
		if s := z.stand(k, schluessel(k, w), jetzt); s.Code != "" {
			return aus(s.Code, false, s.Grund)
		}
	}
	if beste != nil && !beste.Erlauben {
		was := beste.domain
		if was == "" && slices.Contains(beste.Dienste, dienst) {
			was = dienst
		} else if was == "" {
			was = kat
		}
		return aus(CodeRegel, false, "Regel: "+was+" blockiert, "+ebene[bs])
	}
	// Eine erlaubte Kategorie hebt andere Kategorie-Regeln auf, aber nicht die
	// Blocklisten. Sonst käme Werbung über erlaubte Dienste herein.
	if frei {
		return aus("", true, "Für alle freigegeben")
	}
	if z.Betrug != nil {
		if g := z.Betrug(name); g != "" {
			return aus(CodeBetrug, false, Betrug+g)
		}
	}
	probe := z.Probe != nil && z.Probe.Laeuft(w.Schluessel(), jetzt)
	kurz = kurz || probe
	e := aus("", false, "")
	if l := z.Liste(w, name); l != "" && probe {
		e.Grund = Probelauf + "Liste: " + l
	} else if l != "" {
		return aus(CodeListe, false, "Liste: "+l)
	}
	e.Probe = probe
	return e
}

// Liste nennt die erste für w geltende Liste, auf der name steht.
func (z *Zustand) Liste(w Wer, name string) string {
	if l := z.blockliste(w, name); l != "" {
		return l
	}
	if len(z.kiListe) > 0 {
		for rest, weiter := name, true; weiter; _, rest, weiter = strings.Cut(rest, ".") {
			if z.kiListe[rest] {
				return KIListe
			}
		}
	}
	return ""
}

// KIListe ist der Name der Sperrliste aus der Listenpflege.
const KIListe = "KI-Liste"

func (z *Zustand) blockliste(w Wer, name string) string {
	t := z.index.Treffer(name)
	if t == 0 {
		return ""
	}
	for i := range z.e.Listen {
		l := &z.e.Listen[i]
		if t&(1<<i) != 0 && l.An && stufe(l.Fuer, w) >= 0 {
			return l.Name
		}
	}
	return ""
}
