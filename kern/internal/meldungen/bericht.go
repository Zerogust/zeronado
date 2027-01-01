package meldungen

import (
	"bytes"
	"cmp"
	"fmt"
	"html/template"
	"log"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"dnsblocker/internal/statistik"
)

// BerichtTage ist der Zeitraum für statistik.Werte: heute, das nicht zählt,
// die sieben vollen Tage davor und die Woche davor zum Vergleich.
const BerichtTage = 15

// Zahlen einer Woche.
type Zahlen struct {
	Anfragen, Blockiert int
	Kategorien          map[string]int // ohne Blockiertes
}

// Konto ist ein Zeitkonto. Die Tage passen zu zeiten.Buch.Verlauf, einmal mit
// gestern und einmal mit dem Tag vor acht Tagen aufgerufen.
type Konto struct {
	Name            string
	Woche, Vorwoche [7]int // Minuten
}

// Person ist ein Kind oder eine Gruppe. Ohne Zahlen aus der Vorwoche entfällt
// der Vergleich.
type Person struct {
	Name            string
	Woche, Vorwoche Zahlen
	Konten          []Konto
}

// Zaehle ordnet statistik.Werte(BerichtTage) zu. ziele nennt, zu wem ein Gerät
// gehört. Reichen die Zahlen nicht über beide Wochen, bleibt die Vorwoche leer.
func Zaehle(a *statistik.Auswertung, ziele func(geraet string) []string) (woche, vorwoche map[string]Zahlen) {
	woche, vorwoche = map[string]Zahlen{}, map[string]Zahlen{}
	voll := false
	for id, w := range a.Geraete {
		if len(w.Abschnitte) != BerichtTage {
			continue
		}
		voll = voll || summe(&w.Abschnitte[0]) > 0
		for _, z := range ziele(id) {
			for i := range BerichtTage - 1 {
				m := vorwoche
				if i >= 7 {
					m = woche
				}
				x, s := m[z], &w.Abschnitte[i]
				if x.Kategorien == nil {
					x.Kategorien = map[string]int{}
				}
				x.Anfragen += summe(s)
				x.Blockiert += int(s.W[0])
				for k, n := range s.Kat {
					x.Kategorien[k] += int(n)
				}
				m[z] = x
			}
		}
	}
	if !voll {
		clear(vorwoche)
	}
	return woche, vorwoche
}

func summe(z *statistik.Zelle) int {
	n := 0
	for _, x := range z.W {
		n += int(x)
	}
	return n
}

func zahl(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

func dauer(min int) string {
	switch {
	case min < 60:
		return fmt.Sprintf("%d Min.", min)
	case min%60 == 0:
		return fmt.Sprintf("%s Std.", zahl(min/60))
	}
	return fmt.Sprintf("%s Std. %d Min.", zahl(min/60), min%60)
}

// vergleich ist leer, wenn es nichts zu vergleichen gibt.
func vergleich(jetzt, vorher int, form func(int) string) string {
	switch {
	case vorher == 0:
		return ""
	case jetzt == vorher:
		return "wie in der Vorwoche"
	case jetzt > vorher:
		return form(jetzt-vorher) + " mehr als in der Vorwoche"
	}
	return form(vorher-jetzt) + " weniger als in der Vorwoche"
}

type zeile struct{ Name, Wert, Dazu string }

type berichtTeil struct {
	Name   string
	Zeilen []zeile
}

func (p *Person) zeilen() []zeile {
	w := p.Woche
	l := []zeile{{"Anfragen", zahl(w.Anfragen), vergleich(w.Anfragen, p.Vorwoche.Anfragen, zahl)}}
	anteil := ""
	if w.Anfragen > 0 {
		anteil = fmt.Sprintf("%d %% der Anfragen", (w.Blockiert*100+w.Anfragen/2)/w.Anfragen)
	}
	l = append(l, zeile{"Blockiert", zahl(w.Blockiert), anteil})
	for _, k := range p.Konten {
		jetzt, vorher := 0, 0
		for i := range k.Woche {
			jetzt, vorher = jetzt+k.Woche[i], vorher+k.Vorwoche[i]
		}
		l = append(l, zeile{"Zeit für " + k.Name, dauer(jetzt), vergleich(jetzt, vorher, dauer)})
	}
	kat := slices.SortedFunc(maps.Keys(w.Kategorien), func(a, b string) int {
		return cmp.Or(w.Kategorien[b]-w.Kategorien[a], strings.Compare(a, b))
	})
	if kat = kat[:min(len(kat), 3)]; len(kat) > 0 {
		l = append(l, zeile{"Am häufigsten", strings.Join(kat, ", "), ""})
	}
	return l
}

var berichtSeite = template.Must(template.New("").Parse(`<!DOCTYPE html>
<html lang="de"><head><meta charset="utf-8"><title>{{.Titel}}</title></head>
<body style="font-family:sans-serif;line-height:1.5;max-width:40em">
<h1 style="font-size:1.3em">{{.Titel}}</h1>
{{range .Teile}}<h2 style="font-size:1.1em;margin-bottom:.3em">{{.Name}}</h2>
<table style="border-collapse:collapse">
{{range .Zeilen}}<tr><td style="padding:.15em 1.2em .15em 0">{{.Name}}</td><td style="padding:.15em 1.2em .15em 0"><strong>{{.Wert}}</strong></td><td>{{.Dazu}}</td></tr>
{{end}}</table>
{{end}}<p>{{.Hinweis}}</p>
</body></html>
`))

const berichtHinweis = "Zeiten sind aus den Anfragen der Geräte geschätzt."

// Wochenbericht fasst die sieben Tage vor heute zusammen, ohne Domains.
func Wochenbericht(heute time.Time, l []Person) (Nachricht, error) {
	n := Nachricht{Titel: "Wochenbericht " + heute.AddDate(0, 0, -7).Format("02.01.") + " bis " + heute.AddDate(0, 0, -1).Format("02.01.2006")}
	teile := []berichtTeil{}
	var b strings.Builder
	for _, p := range l {
		t := berichtTeil{sauber(p.Name, 80), p.zeilen()}
		teile = append(teile, t)
		b.WriteString(t.Name + "\n")
		for _, z := range t.Zeilen {
			b.WriteString(z.Name + ": " + z.Wert)
			if z.Dazu != "" {
				b.WriteString(" (" + z.Dazu + ")")
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	n.Text = b.String() + berichtHinweis
	var h bytes.Buffer
	err := berichtSeite.Execute(&h, map[string]any{"Titel": n.Titel, "Teile": teile, "Hinweis": berichtHinweis})
	n.HTML = h.String()
	return n, err
}

// plane stößt den Wochenbericht an, höchstens einmal je Woche. Erledigt wird
// er vor dem Senden vermerkt, damit ein Neustart ihn nicht wiederholt.
func (d *Dienst) plane(jetzt time.Time) {
	p := d.einst().Bericht
	soll := p.Letzter(jetzt)
	plan := ""
	if p.An && d.Bericht != nil {
		plan = strconv.Itoa(p.Tag) + " " + p.Uhrzeit
	}
	d.mu.Lock()
	s := &d.s
	if s.Plan != plan {
		// Ein eben erst eingeschalteter Plan holt nichts nach.
		s.Plan, s.PlanSeit, d.dreckig = plan, jetzt, true
	}
	faellig := plan != "" && soll.After(s.PlanSeit) && jetzt.Sub(soll) < verfaellt &&
		(s.Bericht.IsZero() || soll.Sub(s.Bericht) >= 7*24*time.Hour-2*time.Hour) // Sommerzeit
	if faellig {
		s.Bericht, d.dreckig = soll, true
	}
	d.mu.Unlock()
	if !faellig {
		return
	}
	if err := d.sichere(); err != nil {
		log.Print("Wochenbericht entfällt, weil sich der Versand nicht vermerken lässt")
		return
	}
	if n, ok := d.Bericht(jetzt); ok {
		d.mu.Lock()
		d.reiheEin(&sendung{Bericht: &n, Zeit: jetzt})
		d.mu.Unlock()
	}
}
