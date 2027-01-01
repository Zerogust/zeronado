package meldungen

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/meldungen/vorgaben"
	"dnsblocker/internal/regeln"
)

const (
	// So lange nach der letzten gezählten Minute gilt etwas noch als genutzt.
	// Die Werte passen zu den Lücken, die das Zeitkonto mitzählt.
	fristDienst, fristInternet = 10 * time.Minute, 5 * time.Minute
	// Teilen sich Geräte ein Konto, zeigt dessen Stand nicht, welches gerade
	// läuft. Einzelne Anfragen stellt auch ein Handy in der Tasche.
	abAnfragen = 3
)

// Gründe, aus denen ein Konto bald sperrt.
const (
	grundZeit    = "zeit"    // die Minuten gehen zu Ende
	grundUhrzeit = "uhrzeit" // das Zeitfenster endet
)

// warnung ist eine Vorwarnung auf dem Weg zum Kind.
type warnung struct {
	Geraet string    `json:"geraet"`
	Name   string    `json:"name"`
	Konto  string    `json:"konto"`
	Grund  string    `json:"grund"`
	Bis    time.Time `json:"bis"` // dann wird voraussichtlich gesperrt
}

// gewarnt merkt sich die Schwellen, zu denen heute schon etwas hinausging.
type gewarnt struct {
	Tag       string `json:"tag"`
	Bonus     int    `json:"bonus"`
	Schwellen []int  `json:"schwellen"`
}

type nutzung struct {
	genutzt int
	zuletzt time.Time // Nullzeit, solange nichts dazukam
}

type anfragen struct {
	minute  int64
	zahl    int
	zuletzt time.Time // letzte Minute mit genug Anfragen
}

// zaehleNutzung hält fest, welche Geräte ein gemeinsames Konto gerade nutzen.
func (d *Dienst) zaehleNutzung(e dnsdienst.Eintrag) {
	if d.Regeln == nil || !d.einst().Vorwarnung.An || e.Weg == dnsdienst.WegEigen && e.Grund != "SafeSearch" {
		return
	}
	z := d.Regeln()
	m := e.Zeit.Unix() / 60
	for _, a := range z.Anrechnen(z.WerVon(e.ID, e.IP), e.Kategorie, e.Dienst) {
		if a.Schluessel != regeln.Alle {
			continue
		}
		k := a.Konto + "|" + e.ID
		d.mu.Lock()
		if len(d.aktiv) > maxBekannt {
			clear(d.aktiv)
		}
		x := d.aktiv[k]
		if x.minute != m {
			x.minute, x.zahl = m, 0
		}
		if x.zahl++; !a.Internet || x.zahl >= abAnfragen {
			x.zuletzt = e.Zeit
		}
		d.aktiv[k] = x
		d.mu.Unlock()
	}
}

// bevorstehend ist ein Konto eines Geräts, das Empfänger hat.
type bevorstehend struct {
	regeln.Kontostand
	geraet, name string
	rest         int // Minuten bis zur Sperre, -1 heißt: nicht in Sicht
	grund        string
	empfaenger   []vorgaben.Empfaenger
}

// warne prüft alle Zeitkonten und reiht fällige Vorwarnungen ein.
func (d *Dienst) warne(jetzt time.Time) {
	v := d.einst().Vorwarnung
	if d.Regeln == nil || !v.An || len(v.Schwellen) == 0 || jetzt.Sub(d.geprueft) < takt {
		return
	}
	d.geprueft = jetzt
	l := sammle(d.Regeln(), &v, jetzt) // ohne Sperre, das ist fremder Code
	tag := jetzt.Format(time.DateOnly)
	d.mu.Lock()
	defer d.mu.Unlock()
	maps.DeleteFunc(d.s.Gewarnt, func(_ string, g *gewarnt) bool { return g.Tag != tag })
	maps.DeleteFunc(d.nutzung, func(_ string, n nutzung) bool { return jetzt.Sub(n.zuletzt) > 24*time.Hour && !n.zuletzt.IsZero() })
	for _, b := range l {
		genutzt := d.genutzt(&b, jetzt)
		for _, r := range b.empfaenger {
			if d.faellig(&b, r.ID, v.Schwellen, genutzt, tag) {
				w := &warnung{Geraet: b.geraet, Name: b.name, Konto: b.Konto.Name, Grund: b.grund, Bis: jetzt.Add(time.Duration(b.rest) * time.Minute)}
				if b.grund == grundUhrzeit {
					w.Bis = w.Bis.Truncate(time.Minute)
				}
				d.s.Ausgang = append(d.s.Ausgang, &sendung{Weg: vorgaben.Kind + r.ID, Warnung: w, Zeit: jetzt})
				d.dreckig = true
			}
		}
	}
}

func sammle(z *regeln.Zustand, v *vorgaben.Vorwarnung, jetzt time.Time) []bevorstehend {
	var aus []bevorstehend
	e := z.Einstellungen()
	if jetzt.Before(e.PauseBis) {
		return nil // dann sperrt auch kein Zeitkonto
	}
	for i := range e.Geraete {
		g := &e.Geraete[i]
		w, _ := z.WerID(g.ID)
		r := v.Zu(g.ID, w.Gruppe)
		if len(r) == 0 || w.Gesperrt() || jetzt.Before(g.PauseBis) || !z.RuheBis(w, jetzt).IsZero() {
			continue
		}
		for _, k := range z.Konten(w, jetzt) {
			b := bevorstehend{Kontostand: k, geraet: g.ID, name: g.Name, rest: k.Rest, grund: grundZeit, empfaenger: r}
			if k.Code != "" {
				b.rest = -1 // schon zu, beim nächsten Zeitfenster gilt alles neu
				aus = append(aus, b)
				continue
			}
			// Wann ein Zeitfenster endet, sagt am sichersten ein Blick voraus.
			for m := 1; m <= slices.Max(v.Schwellen) && (b.rest < 0 || m < b.rest); m++ {
				if s, _ := z.Kontostand(k.Konto.ID, k.Schluessel, jetzt.Add(time.Duration(m)*time.Minute)); s.Code != "" {
					b.rest, b.grund = m, grundUhrzeit
				}
			}
			aus = append(aus, b)
		}
	}
	return aus
}

// genutzt meldet, ob auf dem Konto gerade Zeit vergeht und dieses Gerät daran
// beteiligt ist. Beim eigenen Konto genügt der Stand, der auch Anfragen an
// andere Server enthält. mu ist gehalten.
func (d *Dienst) genutzt(b *bevorstehend, jetzt time.Time) bool {
	k := b.Konto.ID + "|" + b.Schluessel
	n, da := d.nutzung[k]
	if da && b.Genutzt > n.genutzt {
		n.zuletzt = jetzt
	}
	n.genutzt = b.Genutzt
	d.nutzung[k] = n
	frist := fristDienst
	if b.Konto.Internet() {
		frist = fristInternet
	}
	if jetzt.Sub(n.zuletzt) > frist {
		return false
	}
	return b.Schluessel != regeln.Alle || jetzt.Sub(d.aktiv[b.Konto.ID+"|"+b.geraet].zuletzt) <= frist
}

// faellig hakt die erreichten Schwellen ab und meldet, ob eine neu ist. Kommt
// Zeit dazu, gelten sie wieder. Auf einem gemeinsamen Konto bekommt derselbe
// Empfänger die Warnung nur einmal, nicht für jedes Gerät. mu ist gehalten.
func (d *Dienst) faellig(b *bevorstehend, empfaenger string, schwellen []int, genutzt bool, tag string) bool {
	k := empfaenger + "|" + b.Konto.ID + "|" + b.Schluessel
	g := d.s.Gewarnt[k]
	if g != nil {
		n := len(g.Schwellen)
		g.Schwellen = slices.DeleteFunc(g.Schwellen, func(s int) bool { return g.Bonus != b.Bonus || b.rest < 0 || b.rest > s })
		d.dreckig = d.dreckig || len(g.Schwellen) != n
		g.Bonus = b.Bonus
	}
	erreicht := slices.DeleteFunc(slices.Clone(schwellen), func(s int) bool { return b.rest < 0 || b.rest > s })
	if len(erreicht) == 0 || !genutzt || g != nil && slices.Contains(g.Schwellen, slices.Min(erreicht)) {
		return false
	}
	d.s.Gewarnt[k] = &gewarnt{Tag: tag, Bonus: b.Bonus, Schwellen: erreicht}
	return true
}

// kindInhalt ist das JSON für den Webhook eines Kindes. Art ist "vorwarnung"
// oder "test", Grund "zeit" oder "uhrzeit".
type kindInhalt struct {
	Art     string    `json:"art"`
	Titel   string    `json:"titel"`
	Text    string    `json:"text"`
	Zeit    time.Time `json:"zeit"`
	Geraet  string    `json:"geraet"`
	Name    string    `json:"name"`
	Konto   string    `json:"konto"`
	Minuten int       `json:"minuten"`
	Grund   string    `json:"grund"`
}

// anKind schickt eine Vorwarnung oder einen Test. Anderes lässt es nicht durch.
func (d *Dienst) anKind(ctx context.Context, r vorgaben.Empfaenger, s *sendung, jetzt time.Time) error {
	x := kindInhalt{Art: "test", Titel: "Testnachricht", Text: "So kommen die Vorwarnungen an.", Zeit: jetzt}
	if w := s.Warnung; w != nil {
		// Nach einer Störung sind es schon weniger Minuten.
		x.Minuten = max(1, int((w.Bis.Sub(jetzt)+time.Minute-1)/time.Minute))
		x.Art, x.Titel = "vorwarnung", fmt.Sprintf("Noch %d Minuten", x.Minuten)
		if x.Minuten == 1 {
			x.Titel = "Noch 1 Minute"
		}
		x.Text = "Dann ist die Zeit für „" + w.Konto + "“ aufgebraucht."
		if w.Grund == grundUhrzeit {
			x.Text = "„" + w.Konto + "“ geht nur bis " + w.Bis.Format("15:04") + " Uhr."
		}
		x.Geraet, x.Name, x.Konto, x.Grund = w.Geraet, w.Name, w.Konto, w.Grund
	}
	weg := vorgaben.Kind + r.ID
	if r.Weg == vorgaben.Webhook {
		return d.poste(ctx, weg, r.Adresse, x)
	}
	return d.ntfy(ctx, weg, r.Adresse, r.Thema, 4, Nachricht{Titel: x.Titel, Text: x.Text})
}
