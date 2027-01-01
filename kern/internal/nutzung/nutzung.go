// Package nutzung schätzt aus den DNS-Anfragen, wie lange ein Gerät eine App
// oder Website benutzt hat. Anders als die Zeitkonten (Paket zeiten) sperrt es
// nichts, sondern zeigt nur an.
//
// Eine Minute mit Anfragen heißt Kontakt. Benutzt wurde die App, wenn drei
// Kontaktminuten in zehn Minuten liegen oder in einer Minute drei verschiedene
// Hostnamen gefragt waren. Alles andere gilt als Hintergrund.
package nutzung

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/listen"
	"dnsblocker/internal/waechter"
)

const (
	tagForm  = "2006-01-02"
	aufheben = 30 // Tage

	kontakte, fenster = 3, 10 // so viele Kontaktminuten in so vielen Minuten
	hostnamen         = 3     // verschiedene in einer Minute

	// Obergrenzen, falls ein gestörtes Gerät beliebig viele Namen erfindet.
	maxGesamt, maxApps, maxSeiten = 10000, 200, 80
)

// Technik fasst Verteilnetze, Zeitserver und Zertifikatsprüfungen zusammen.
const Technik = "t:"

// ohneZeit nennt Kategorien, die ohne Zutun ständig nachfragen. Eine Zeit wäre
// dort irreführend.
var ohneZeit = []string{"Smart Home", "Cloud-Speicher", einstellungen.KatVPN, einstellungen.KatProxy, einstellungen.KatFremde, einstellungen.KatWerbung, "Software"}

// OhneZeit meldet, ob für die Kategorie keine Nutzung geschätzt wird.
func OhneZeit(kategorie string) bool { return slices.Contains(ohneZeit, kategorie) }

// Schluessel ordnet eine Domain ihrer App ("a:YouTube") oder Website
// ("w:Nachrichten:beispiel.de") zu. Leer sind Namen aus dem Heimnetz.
func Schluessel(domain, kategorie, dienst string) string {
	if dienst != "" {
		return "a:" + dienst
	}
	if waechter.Infrastruktur(domain) || listen.Verteilnetz(domain) {
		return Technik
	}
	h := waechter.Hauptdomain(domain)
	if h == "" {
		return ""
	}
	return "w:" + kategorie + ":" + h
}

// Erfasst meldet, ob nach den Vorgaben zum Protokoll Daten zu diesem Gerät
// entstehen dürfen.
func Erfasst(l *einstellungen.Log, geraet string) bool {
	return l.Umfang != einstellungen.LogAus && l.Umfang != einstellungen.LogOhneGeraet && !slices.Contains(l.Ohne, geraet)
}

// minuten hat ein Bit je Minute des Tages.
type minuten [180]byte

func (m minuten) MarshalJSON() ([]byte, error) { return json.Marshal(m[:]) }

func (m *minuten) UnmarshalJSON(roh []byte) error {
	var b []byte
	if err := json.Unmarshal(roh, &b); err != nil {
		return err
	}
	if len(b) != len(m) {
		return errors.New("falsche Länge")
	}
	copy(m[:], b)
	return nil
}

func (m *minuten) hat(i int) bool { return m[i/8]&(1<<(i%8)) != 0 }
func (m *minuten) setze(i int)    { m[i/8] |= 1 << (i % 8) }
func (m *minuten) summe() int {
	n := 0
	for _, b := range m {
		n += bits.OnesCount8(b)
	}
	return n
}

type posten struct {
	Kontakt minuten `json:"k"`
	Dicht   minuten `json:"d"` // Minuten mit mehreren Hostnamen

	jetzt int // laufende Minute und die Namen darin
	namen [hostnamen - 1]string
}

func (p *posten) nimm(minute int, domain string) {
	if p.jetzt != minute || !p.Kontakt.hat(minute) {
		p.jetzt, p.namen = minute, [hostnamen - 1]string{}
	}
	p.Kontakt.setze(minute)
	for i, n := range p.namen {
		if n == domain {
			return
		}
		if n == "" {
			p.namen[i] = domain
			return
		}
	}
	p.Dicht.setze(minute)
}

// benutzt schätzt die Minuten, in denen jemand die App benutzt hat.
func (p *posten) benutzt() int {
	m := p.Dicht
	var letzte [kontakte - 1]int
	for n, i := 0, 0; i < 1440; i++ {
		if !p.Kontakt.hat(i) {
			continue
		}
		if erste := letzte[0]; n >= len(letzte) && i-erste < fenster {
			for x := erste; x <= i; x++ {
				m.setze(x)
			}
		}
		copy(letzte[:], letzte[1:])
		letzte[len(letzte)-1] = i
		n++
	}
	return m.summe()
}

type stand struct {
	Tag     string                               `json:"tag"`
	Seit    time.Time                            `json:"seit"`
	Heute   map[string]map[string]*posten        `json:"heute"` // Gerät, Schlüssel
	Verlauf map[string]map[string]map[string]int `json:"verlauf"`
}

type kontakt struct {
	zeit                              time.Time
	geraet, domain, kategorie, dienst string
}

// Buch merkt sich die Nutzung je Gerät, App und Tag.
type Buch struct {
	Einstellungen func() *einstellungen.Einstellungen

	pfad    string
	kanal   chan kontakt
	mu      sync.Mutex
	d       stand
	zahl    int // Posten von heute
	dreckig bool
}

func Oeffne(ordner string, e func() *einstellungen.Einstellungen) (*Buch, error) {
	b := &Buch{Einstellungen: e, pfad: filepath.Join(ordner, "nutzung.json"), kanal: make(chan kontakt, 4096)}
	roh, err := os.ReadFile(b.pfad)
	if err == nil {
		// Eine beschädigte Datei kostet nur Schätzwerte, der Schutz läuft weiter.
		if err := json.Unmarshal(roh, &b.d); err != nil {
			log.Printf("%s ist unlesbar, die Nutzung beginnt neu: %v", b.pfad, err)
			b.d = stand{}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", b.pfad, err)
	}
	if b.d.Heute == nil {
		b.d.Heute = map[string]map[string]*posten{}
	}
	if b.d.Verlauf == nil {
		b.d.Verlauf = map[string]map[string]map[string]int{}
	}
	for g, l := range b.d.Heute {
		for k, p := range l {
			if p == nil {
				delete(l, k)
			}
		}
		if l == nil {
			delete(b.d.Heute, g)
		}
		b.zahl += len(l)
	}
	return b, nil
}

// Nimm legt eine Anfrage nur ab. Gerechnet wird außerhalb des DNS-Wegs, und ist
// der Puffer voll, fehlt der Schätzung eben ein Wert.
func (b *Buch) Nimm(e dnsdienst.Eintrag) {
	if e.ID == "" || e.Weg == dnsdienst.WegBlockiert || e.Weg == dnsdienst.WegEigen && e.Grund != "SafeSearch" || OhneZeit(e.Kategorie) {
		return
	}
	select {
	case b.kanal <- kontakt{e.Zeit, e.ID, e.Domain, e.Kategorie, e.Dienst}:
	default:
	}
}

func (b *Buch) verbuche(k kontakt) {
	if !Erfasst(&b.Einstellungen().Log, k.geraet) {
		return
	}
	s := Schluessel(k.domain, k.kategorie, k.dienst)
	if s == "" || s == Technik {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	tag := k.zeit.Format(tagForm)
	if tag < b.d.Tag && time.Now().Format(tagForm) >= b.d.Tag {
		return // Nachzügler von gestern
	}
	b.wechsel(k.zeit)
	l := b.d.Heute[k.geraet]
	p := l[s]
	if p == nil {
		if b.zahl >= maxGesamt || !b.platz(l, s, k.zeit) {
			return
		}
		if l == nil {
			l = map[string]*posten{}
			b.d.Heute[k.geraet] = l
		}
		p = &posten{}
		l[s] = p
		b.zahl++
	}
	if b.d.Seit.IsZero() {
		b.d.Seit = k.zeit
	}
	p.nimm(k.zeit.Hour()*60+k.zeit.Minute(), k.domain)
	b.dreckig = true
}

// platz schafft Platz für einen neuen Eintrag. Bei Websites weicht dafür die mit
// den wenigsten Kontakten, sonst verdrängte der Morgen den Abend.
func (b *Buch) platz(l map[string]*posten, neu string, jetzt time.Time) bool {
	art, grenze := neu[:2], maxApps
	if art == "w:" {
		grenze = maxSeiten
	}
	if len(l) < grenze {
		return true
	}
	n, schwach, wenig := 0, "", kontakte
	m := jetzt.Hour()*60 + jetzt.Minute()
	for s, p := range l {
		if !strings.HasPrefix(s, art) {
			continue
		}
		n++
		if art == "w:" && m-p.jetzt >= fenster && p.Dicht == (minuten{}) {
			if k := p.Kontakt.summe(); k < wenig {
				schwach, wenig = s, k
			}
		}
	}
	if n < grenze {
		return true
	}
	if schwach == "" {
		return false
	}
	delete(l, schwach)
	b.zahl--
	return true
}

// wechsel schließt um Mitternacht den Tag ab. mu ist gehalten.
func (b *Buch) wechsel(jetzt time.Time) {
	tag := jetzt.Format(tagForm)
	if tag == b.d.Tag {
		return
	}
	alt := map[string]map[string]int{}
	for g, l := range b.d.Heute {
		for s, p := range l {
			if n := p.benutzt(); n > 0 {
				if alt[g] == nil {
					alt[g] = map[string]int{}
				}
				alt[g][s] = n
			}
		}
	}
	if len(alt) > 0 {
		b.d.Verlauf[b.d.Tag] = alt
	}
	grenze := jetzt.AddDate(0, 0, 1-aufheben).Format(tagForm)
	for t := range b.d.Verlauf {
		if t < grenze {
			delete(b.d.Verlauf, t)
		}
	}
	b.d.Tag, b.d.Heute, b.zahl, b.dreckig = tag, map[string]map[string]*posten{}, 0, true
}

// arbeite verbucht alles, was gerade wartet.
func (b *Buch) arbeite() {
	for {
		select {
		case k := <-b.kanal:
			b.verbuche(k)
		default:
			return
		}
	}
}

// Minuten liefert je Gerät und Schlüssel die geschätzten Minuten der letzten
// Tage, dazu den Beginn der Aufzeichnung. Fehlt eine App, lief sie höchstens im
// Hintergrund.
func (b *Buch) Minuten(tage int, jetzt time.Time) (map[string]map[string]int, time.Time) {
	b.arbeite()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.wechsel(jetzt)
	aus := map[string]map[string]int{}
	dazu := func(g, s string, n int) {
		if n == 0 {
			return
		}
		if aus[g] == nil {
			aus[g] = map[string]int{}
		}
		aus[g][s] += n
	}
	for g, l := range b.d.Heute {
		for s, p := range l {
			dazu(g, s, p.benutzt())
		}
	}
	grenze := jetzt.AddDate(0, 0, 1-tage).Format(tagForm)
	for t, v := range b.d.Verlauf {
		if t < grenze || t >= b.d.Tag {
			continue
		}
		for g, l := range v {
			for s, n := range l {
				dazu(g, s, n)
			}
		}
	}
	return aus, b.d.Seit
}

// Leere vergisst alles, auch auf der Platte.
func (b *Buch) Leere() error {
	b.arbeite()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.d, b.zahl = stand{Tag: b.d.Tag, Heute: map[string]map[string]*posten{}, Verlauf: map[string]map[string]map[string]int{}}, 0
	return b.sichere()
}

// sichere schreibt den Stand. mu ist gehalten.
func (b *Buch) sichere() error {
	roh, err := json.Marshal(b.d)
	if err != nil {
		return err
	}
	if err := os.WriteFile(b.pfad+".neu", roh, 0o600); err != nil {
		return err
	}
	b.dreckig = false
	return os.Rename(b.pfad+".neu", b.pfad)
}

// raeume entfernt Geräte, die inzwischen nicht mehr aufgezeichnet werden.
// mu ist gehalten.
func (b *Buch) raeume() {
	l := &b.Einstellungen().Log
	for g, x := range b.d.Heute {
		if !Erfasst(l, g) {
			delete(b.d.Heute, g)
			b.zahl -= len(x)
			b.dreckig = true
		}
	}
	for t, v := range b.d.Verlauf {
		for g := range v {
			if !Erfasst(l, g) {
				delete(v, g)
				b.dreckig = true
			}
		}
		if len(v) == 0 {
			delete(b.d.Verlauf, t)
		}
	}
}

func (b *Buch) pflege() {
	b.arbeite()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.wechsel(time.Now())
	b.raeume()
	if b.dreckig {
		if err := b.sichere(); err != nil {
			log.Printf("Nutzung nicht gesichert: %v", err)
		}
	}
}

// Laufe verbucht laufend und sichert alle fünf Minuten, bis ctx endet.
func (b *Buch) Laufe(ctx context.Context) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	b.pflege()
	for {
		select {
		case k := <-b.kanal:
			b.verbuche(k)
		case <-t.C:
			b.pflege()
		case <-ctx.Done():
			b.pflege()
			return
		}
	}
}
