package regeln

import (
	"slices"
	"strings"
	"time"

	"dnsblocker/internal/einstellungen"
)

// Codes nennen kurz, warum etwas blockiert ist. Sie stehen im Protokoll, auf
// der Anfrageseite und in der DNS-Antwort (RFC 8914).
const (
	CodeGesperrt   = "G1" // Internet für das Gerät gesperrt
	CodeRuhe       = "G2" // Internet-Pause, etwa beim Essen
	CodeZeit       = "Z1" // Zeit für heute aufgebraucht
	CodeUhrzeit    = "Z2" // außerhalb der erlaubten Uhrzeit
	CodeKontingent = "Z3" // Kontingent der Woche oder des Monats aufgebraucht
	CodeNurErlaubt = "K1" // nur erlaubte Seiten
	CodeLernen     = "K2" // Hausaufgabenzeit
	CodeRegel      = "R1"
	CodeListe      = "L1"
	CodeUmweg      = "L2" // Liste, über eine Weiterleitung (CNAME)
)

// Lernen ist die Kategorie, die in der Hausaufgabenzeit offen bleibt.
const Lernen = "Lernen"

// Alle ist der Schlüssel eines Kontos, das sich mehrere Geräte teilen.
const Alle = "*"

// OhneGrenze als Bonus hebt die Grenze für heute auf.
const OhneGrenze = 1440

// Zeitstand kennt die heute genutzten Minuten.
type Zeitstand interface {
	// Stand liefert auch, bis wann die erlaubte Uhrzeit nicht zählt.
	Stand(konto, schluessel string, jetzt time.Time) (genutzt, bonus int, offen time.Time)
	// Am liefert die Zahlen eines früheren Tages.
	Am(konto, schluessel string, tag time.Time) (genutzt, bonus int)
}

// Kontostand ist ein Zeitkonto aus Sicht eines Geräts. Rest und Erlaubt sind
// -1, wenn es heute keine Grenze gibt. Ohne Code ist gerade nichts gesperrt.
type Kontostand struct {
	Konto                         *einstellungen.Zeitkonto
	Schluessel                    string
	Genutzt, Erlaubt, Rest, Bonus int
	Angespart                     int // aus den Vortagen, steckt in Erlaubt
	GesamtRest                    int // im Zeitraum vor heutigem Bonus, sonst -1
	// Fenster nennt alle erlaubten Uhrzeiten von heute, Von und Bis das laufende
	// oder nächste Fenster, nach dem letzten das letzte.
	Fenster     []einstellungen.Fenster
	Von, Bis    string
	Grund, Code string
}

func schluessel(k *einstellungen.Zeitkonto, w Wer) string {
	if k.Gemeinsam {
		return Alle
	}
	return w.Schluessel()
}

// Konten listet, welche Zeitkonten für w gelten. Wie bei den Regeln geht das
// genauere vor.
func (z *Zustand) Konten(w Wer, jetzt time.Time) []Kontostand {
	var aus []Kontostand
	for i := range z.e.Kinder.Zeiten {
		k := &z.e.Kinder.Zeiten[i]
		s := stufe(k.Fuer, w)
		if !k.An || s < 0 || z.verdeckt(k, s, w) {
			continue
		}
		aus = append(aus, z.stand(k, schluessel(k, w), jetzt))
	}
	return aus
}

// verdeckt: Ein genaueres Konto regelt schon alles, was k regeln würde.
func (z *Zustand) verdeckt(k *einstellungen.Zeitkonto, s int, w Wer) bool {
	genauer := func(passt func(*einstellungen.Zeitkonto) bool) bool {
		return slices.ContainsFunc(z.e.Kinder.Zeiten, func(x einstellungen.Zeitkonto) bool {
			return x.An && x.ID != k.ID && x.Internet() == k.Internet() && stufe(x.Fuer, w) > s && passt(&x)
		})
	}
	if k.Internet() {
		return genauer(func(*einstellungen.Zeitkonto) bool { return true })
	}
	for _, y := range k.Kategorien {
		if !genauer(func(x *einstellungen.Zeitkonto) bool { return slices.Contains(x.Kategorien, y) }) {
			return false
		}
	}
	for _, y := range k.Dienste {
		if !genauer(func(x *einstellungen.Zeitkonto) bool { return slices.Contains(x.Dienste, y) }) {
			return false
		}
	}
	return true
}

// Kontostand schlägt ein einzelnes Konto nach.
func (z *Zustand) Kontostand(id, schluessel string, jetzt time.Time) (Kontostand, bool) {
	for i := range z.e.Kinder.Zeiten {
		if k := &z.e.Kinder.Zeiten[i]; k.ID == id {
			return z.stand(k, schluessel, jetzt), true
		}
	}
	return Kontostand{}, false
}

func (z *Zustand) stand(k *einstellungen.Zeitkonto, schl string, jetzt time.Time) Kontostand {
	t := k.Tage[wochentag(jetzt)]
	s := Kontostand{Konto: k, Schluessel: schl, Erlaubt: t.Minuten, Rest: -1, GesamtRest: -1, Fenster: t.Fenster()}
	uhrzeit := s.fenster(jetzt)
	var offen time.Time
	if z.Zeiten != nil {
		s.Genutzt, s.Bonus, offen = z.Zeiten.Stand(k.ID, schl, jetzt)
	}
	if s.Erlaubt > 0 {
		s.Angespart = z.angespart(k, schl, jetzt)
		s.Erlaubt += s.Angespart
	}
	knapp := false // das Kontingent begrenzt stärker als der Tag
	if k.Zeitraum != "" {
		s.GesamtRest = max(0, k.Gesamt-z.imZeitraum(k, schl, jetzt))
		if s.Erlaubt < 0 || s.GesamtRest < s.Erlaubt {
			s.Erlaubt, knapp = s.GesamtRest, true
		}
	}
	if s.Bonus >= OhneGrenze {
		s.Erlaubt = -1
	}
	if s.Erlaubt >= 0 {
		s.Erlaubt = max(0, s.Erlaubt+s.Bonus)
		s.Rest = max(0, s.Erlaubt-s.Genutzt)
	}
	if k.Zeitraum != "" {
		s.GesamtRest = max(0, s.GesamtRest-max(0, s.Genutzt-max(0, s.Bonus)))
	}
	switch {
	case s.Rest == 0 && knapp:
		s.Code, s.Grund = CodeKontingent, "Zeit: "+k.Name+", "+map[string]string{einstellungen.Woche: "Wochenkontingent", einstellungen.Monat: "Monatskontingent"}[k.Zeitraum]+" aufgebraucht"
	case s.Erlaubt == 0:
		s.Code, s.Grund = CodeZeit, "Zeit: "+k.Name+", heute gesperrt"
	case s.Rest == 0:
		s.Code, s.Grund = CodeZeit, "Zeit: "+k.Name+", für heute aufgebraucht"
	case jetzt.Before(offen):
	case uhrzeit != "":
		s.Code, s.Grund = CodeUhrzeit, "Zeit: "+k.Name+", "+uhrzeit
	}
	return s
}

// fenster setzt Von und Bis und sagt, warum gerade keines offen ist.
func (s *Kontostand) fenster(jetzt time.Time) string {
	m := jetzt.Hour()*60 + jetzt.Minute()
	for i, f := range s.Fenster {
		von, bis, _ := f.Minuten()
		s.Von, s.Bis = f.Von, f.Bis
		switch {
		case m >= bis:
		case m >= von:
			return ""
		case i > 0:
			return "erst wieder ab " + f.Von + " Uhr"
		default:
			return "erst ab " + f.Von + " Uhr"
		}
	}
	if len(s.Fenster) == 0 {
		return ""
	}
	return "nur bis " + s.Bis + " Uhr"
}

// angerechnet lässt geschenkte Zeit außen vor.
func (z *Zustand) angerechnet(k *einstellungen.Zeitkonto, schl string, tag time.Time) int {
	if z.Zeiten == nil {
		return 0
	}
	n, bonus := z.Zeiten.Am(k.ID, schl, tag)
	return max(0, n-max(0, bonus))
}

// vortage nennt so viele Tage bis gestern, aber keine vor dem Beginn des Kontos.
func vortage(k *einstellungen.Zeitkonto, zurueck int, jetzt time.Time) []time.Time {
	var aus []time.Time
	for ; zurueck > 0; zurueck-- {
		if t := jetzt.AddDate(0, 0, -zurueck); t.Format(time.DateOnly) >= k.Seit {
			aus = append(aus, t)
		}
	}
	return aus
}

func wochentag(t time.Time) int { return (int(t.Weekday()) + 6) % 7 }

func (z *Zustand) angespart(k *einstellungen.Zeitkonto, schl string, jetzt time.Time) int {
	if k.Mitnehmen == 0 {
		return 0
	}
	rest := 0
	for _, t := range vortage(k, wochentag(jetzt), jetzt) {
		if m := k.Tage[wochentag(t)].Minuten; m > 0 {
			rest = min(k.Mitnehmen, max(0, rest+m-z.angerechnet(k, schl, t)))
		}
	}
	return rest
}

// imZeitraum zählt, was vor heute schon vom Kontingent weg ist.
func (z *Zustand) imZeitraum(k *einstellungen.Zeitkonto, schl string, jetzt time.Time) int {
	zurueck := wochentag(jetzt)
	if k.Zeitraum == einstellungen.Monat {
		zurueck = jetzt.Day() - 1
	}
	n := 0
	for _, t := range vortage(k, zurueck, jetzt) {
		n += z.angerechnet(k, schl, t)
	}
	return n
}

// treffend liefert die Konten, auf die eine Anfrage angerechnet wird.
func (z *Zustand) treffend(w Wer, kat, dienst string) []*einstellungen.Zeitkonto {
	var aus []*einstellungen.Zeitkonto
	beste := map[bool]int{true: -1, false: -1}
	for i := range z.e.Kinder.Zeiten {
		k := &z.e.Kinder.Zeiten[i]
		if !k.An || !k.Internet() && !nennt(k.Kategorien, k.Dienste, kat, dienst) {
			continue
		}
		if s := stufe(k.Fuer, w); s >= 0 {
			beste[k.Internet()] = max(beste[k.Internet()], s)
			aus = append(aus, k)
		}
	}
	return slices.DeleteFunc(aus, func(k *einstellungen.Zeitkonto) bool {
		return stufe(k.Fuer, w) < beste[k.Internet()] || k.Internet() && nennt(k.Ausnahmen, k.AusnahmeDienste, kat, dienst)
	})
}

// Anrechnung sagt, auf welches Konto eine Anfrage zählt.
type Anrechnung struct {
	Konto, Schluessel string
	Internet          bool
}

func (z *Zustand) Anrechnen(w Wer, kat, dienst string) []Anrechnung {
	if len(z.e.Kinder.Zeiten) == 0 {
		return nil
	}
	var aus []Anrechnung
	for _, k := range z.treffend(w, kat, dienst) {
		aus = append(aus, Anrechnung{k.ID, schluessel(k, w), k.Internet()})
	}
	return aus
}

// LernenBis liefert das Ende der Hausaufgabenzeit oder die Nullzeit.
func (z *Zustand) LernenBis(w Wer, jetzt time.Time) time.Time {
	return laengstes(z.e.Kinder.Lernen, w, jetzt)
}

// LernWahl liefert, was in der Hausaufgabenzeit für w geht. Die genauere
// Festlegung gewinnt. Ohne eine ist sie nil, dann sind nur Lernseiten offen.
func (z *Zustand) LernWahl(w Wer) *einstellungen.Lernwahl {
	var beste *einstellungen.Lernwahl
	hoch := -1
	for i := range z.e.Kinder.LernWahl {
		l := &z.e.Kinder.LernWahl[i]
		if s := stufe([]string{l.Ziel}, w); s > hoch {
			beste, hoch = l, s
		}
	}
	return beste
}

// lernSperre nennt den Grund, falls die Hausaufgabenzeit etwas sperrt. r ist
// die Regel, die sonst entscheiden würde, oder nil.
func (z *Zustand) lernSperre(w Wer, kat, dienst string, r *regel) string {
	l := z.LernWahl(w)
	erlaubt := r != nil && r.Erlauben
	if l == nil || !l.Sperren {
		if erlaubt || kat == Lernen || l != nil && nennt(l.Offen.Kategorien, l.Offen.Dienste, kat, dienst) {
			return ""
		}
		return "Hausaufgabenzeit: Nur Lernseiten sind offen"
	}
	// Hier ist ausdrücklich gewählt, was zu ist. Eine erlaubte Kategorie ändert
	// daran nichts, ein einzeln erlaubter Dienst aus einer gesperrten schon.
	switch {
	case nennt(nil, l.Zu.Dienste, "", dienst):
		return "Hausaufgabenzeit: " + dienst + " hat Pause"
	case nennt(l.Zu.Kategorien, nil, kat, "") && !(erlaubt && nennt(nil, r.Dienste, "", dienst)):
		return "Hausaufgabenzeit: " + kat + " hat Pause"
	}
	return ""
}

// RuheBis liefert das Ende der Internet-Pause oder die Nullzeit.
func (z *Zustand) RuheBis(w Wer, jetzt time.Time) time.Time {
	return laengstes(z.e.Kinder.Ruhe, w, jetzt)
}

func laengstes(liste []einstellungen.Lernzeit, w Wer, jetzt time.Time) time.Time {
	var bis time.Time
	for _, l := range liste {
		if jetzt.Before(l.Bis) && l.Bis.After(bis) && stufe([]string{l.Ziel}, w) >= 0 {
			bis = l.Bis
		}
	}
	return bis
}

// freigegeben meldet eine Freigabe für alle Geräte.
func (z *Zustand) freigegeben(name string, jetzt time.Time) bool {
	for rest := name; len(z.frei) > 0; {
		if bis, da := z.frei[rest]; da && (bis.IsZero() || jetzt.Before(bis)) {
			return true
		}
		i := strings.IndexByte(rest, '.')
		if i < 0 {
			break
		}
		rest = rest[i+1:]
	}
	return false
}
