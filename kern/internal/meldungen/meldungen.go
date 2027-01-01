// Package meldungen sammelt Ereignisse, die ein Mensch wissen sollte, und
// verschickt sie auf Wunsch. Es steht neben dem DNS-Weg: Wer etwas meldet,
// wartet nie auf Platte oder Netz.
package meldungen

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/meldungen/vorgaben"
	"dnsblocker/internal/regeln"
)

// Fehler ist für die Anzeige gedacht.
type Fehler string

func (f Fehler) Error() string { return string(f) }

const (
	maxEreignisse = 200
	maxJeStunde   = 10 // verschiedene Meldungen je Art und Gerät
	gleicheZeit   = 24 * time.Hour
	takt          = 10 * time.Second
)

// Ereignis ist eine Meldung. Titel und Text nennen keine besuchten Domains,
// dafür gibt es das eigene Feld.
type Ereignis struct {
	ID      string    `json:"id"`
	Art     string    `json:"art"`
	Titel   string    `json:"titel"`
	Text    string    `json:"text"`
	Zeit    time.Time `json:"zeit"` // zuletzt
	Seit    time.Time `json:"seit"` // zum ersten Mal
	Geraet  string    `json:"geraet"`
	Name    string    `json:"name"`
	Domain  string    `json:"domain,omitempty"`
	Anzahl  int       `json:"anzahl"`
	Gelesen bool      `json:"gelesen"`
}

// bremse gilt je Art und Gerät. Ereignis ist das jüngste, das noch wartet.
type bremse struct {
	Bis      time.Time `json:"bis"`
	Weitere  int       `json:"weitere,omitempty"`
	Ereignis *Ereignis `json:"ereignis,omitempty"`
}

type stand struct {
	Anfang     time.Time          `json:"anfang"`
	Ereignisse []*Ereignis        `json:"ereignisse"` // das jüngste zuletzt
	Bremsen    map[string]*bremse `json:"bremsen"`
	Ausgang    []*sendung         `json:"ausgang"`
	Gestoert   map[string]bool    `json:"gestoert"`
	Bekannt    map[string]bekannt `json:"bekannt"`
	Zeiten     map[string]string  `json:"zeiten"` // Tag der letzten Meldung je Zeitkonto
	Plan       string             `json:"plan"`
	PlanSeit   time.Time          `json:"plan_seit"`
	Bericht    time.Time          `json:"bericht"` // letzter geplanter Zeitpunkt, der erledigt ist
	// Gewarnt gilt je Empfänger, Konto und Gerät.
	Gewarnt map[string]*gewarnt `json:"gewarnt"`
}

// Dienst sammelt und verschickt. Die Felder werden vor Laufe gesetzt und
// dürfen fehlen.
type Dienst struct {
	Jetzt func() time.Time
	// Kennung liefert MAC-Adresse und Namen zu einer Adresse, soweit bekannt.
	Kennung func(netip.Addr) (mac, name string)
	// Protokolliert ist falsch, wenn zu einem Gerät keine Domains
	// festgehalten werden sollen.
	Protokolliert func(geraet string) bool
	// Bericht erstellt den Wochenbericht, falsch heißt: nichts zu berichten.
	Bericht func(jetzt time.Time) (Nachricht, bool)
	// Regeln liefert den aktuellen Zustand samt Zeitkonten. Fehlt er, entfallen
	// „Zeit aufgebraucht“ und die Vorwarnung.
	Regeln func() *regeln.Zustand

	einst    func() *vorgaben.Einstellungen
	pfad     string
	geheim   geheimnisse
	post     *postweg
	wecker   chan struct{}
	mu       sync.Mutex
	s        stand
	dreckig  bool
	wege     map[string]*wegstand
	gesehen  map[string]time.Time // zuletzt geprüfte Kennungen
	wartet   map[string]time.Time // Adressen, deren MAC noch fehlt
	umgeht   map[string]umgehung
	gesperrt map[string]int64    // Minute der letzten Prüfung je Gerät
	nutzung  map[string]nutzung  // je Konto und Schlüssel
	aktiv    map[string]anfragen // je gemeinsamem Konto und Gerät
	geprueft time.Time           // letzte Prüfung auf Vorwarnungen, nur in Laufe
}

// Oeffne liest den letzten Stand. Eine beschädigte Datei hält den DNS-Dienst
// nicht auf, dann geht es leer weiter.
func Oeffne(ordner string, e func() *vorgaben.Einstellungen) (*Dienst, error) {
	d := &Dienst{Jetzt: time.Now, einst: e, pfad: filepath.Join(ordner, "meldungen.json"), post: neuerPostweg(), wecker: make(chan struct{}, 1), wege: map[string]*wegstand{}, gesehen: map[string]time.Time{}, wartet: map[string]time.Time{}, umgeht: map[string]umgehung{}, gesperrt: map[string]int64{}, nutzung: map[string]nutzung{}, aktiv: map[string]anfragen{}}
	if err := lies(d.pfad, &d.s); err != nil {
		return nil, err
	}
	d.s.saeubere()
	return d, d.geheim.oeffne(filepath.Join(ordner, "meldungen-geheim.json"))
}

func lies[T any](pfad string, ziel *T) error {
	roh, err := os.ReadFile(pfad)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(roh, ziel); err != nil {
		log.Printf("%s ist unlesbar und wird neu angelegt: %v", pfad, err)
		*ziel = *new(T)
	}
	return nil
}

func schreibe(pfad string, roh []byte) error {
	if err := os.WriteFile(pfad+".neu", roh, 0o600); err != nil {
		return err
	}
	return os.Rename(pfad+".neu", pfad)
}

func (s *stand) saeubere() {
	s.Ereignisse = slices.DeleteFunc(s.Ereignisse, func(e *Ereignis) bool { return e == nil })
	s.Ausgang = slices.DeleteFunc(s.Ausgang, func(x *sendung) bool { return x == nil || x.Ereignis == nil && x.Bericht == nil && x.Warnung == nil })
	if s.Gewarnt == nil {
		s.Gewarnt = map[string]*gewarnt{}
	}
	maps.DeleteFunc(s.Gewarnt, func(_ string, g *gewarnt) bool { return g == nil })
	if s.Bremsen == nil {
		s.Bremsen = map[string]*bremse{}
	}
	maps.DeleteFunc(s.Bremsen, func(_ string, b *bremse) bool { return b == nil })
	if s.Gestoert == nil {
		s.Gestoert = map[string]bool{}
	}
	if s.Bekannt == nil {
		s.Bekannt = map[string]bekannt{}
	}
	if s.Zeiten == nil {
		s.Zeiten = map[string]string{}
	}
}

func artVon(id string) *vorgaben.Art {
	if i := slices.IndexFunc(vorgaben.Arten, func(a vorgaben.Art) bool { return a.ID == id }); i >= 0 {
		return &vorgaben.Arten[i]
	}
	return nil
}

// sauber kürzt und entfernt Steuerzeichen. Gerätenamen kommen aus dem Netz.
func sauber(s string, n int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// Melde nimmt ein Ereignis an. Nötig ist nur die Art.
func (d *Dienst) Melde(e Ereignis) {
	a := artVon(e.Art)
	if a == nil || slices.Contains(d.einst().Aus, e.Art) {
		return
	}
	if e.Titel == "" {
		e.Titel = a.Name
	}
	jetzt := d.Jetzt()
	if e.Zeit.IsZero() {
		e.Zeit = jetzt
	}
	e.Titel, e.Text, e.Name = sauber(e.Titel, 120), sauber(e.Text, 500), sauber(e.Name, 80)
	d.mu.Lock()
	d.halteFest(e)
	d.verteile(e, a.Pause, jetzt)
	d.dreckig = true
	d.mu.Unlock()
	d.wecke()
}

func (d *Dienst) wecke() {
	select {
	case d.wecker <- struct{}{}:
	default:
	}
}

// halteFest legt gleiche Ereignisse zusammen. mu ist gehalten.
func (d *Dienst) halteFest(e Ereignis) {
	l, gleich, letzte, zahl := d.s.Ereignisse, -1, -1, 0
	for i, x := range l {
		if x.Art != e.Art || x.Geraet != e.Geraet {
			continue
		}
		letzte = i
		if e.Zeit.Sub(x.Seit) < time.Hour {
			zahl++
		}
		if x.Titel == e.Titel && x.Text == e.Text && (x.Domain == e.Domain || e.Art == vorgaben.Umgehung) && e.Zeit.Sub(x.Zeit) < gleicheZeit {
			gleich = i
		}
	}
	if gleich < 0 && zahl >= maxJeStunde {
		gleich = letzte
	}
	if gleich >= 0 {
		x := l[gleich]
		x.Anzahl++
		x.Zeit, x.Domain, x.Gelesen = e.Zeit, e.Domain, false
		d.s.Ereignisse = append(slices.Delete(l, gleich, gleich+1), x)
		return
	}
	e.ID, e.Seit, e.Anzahl, e.Gelesen = einstellungen.NeueID(), e.Zeit, 1, false
	l = append(l, &e)
	d.s.Ereignisse = slices.Delete(l, 0, max(0, len(l)-maxEreignisse))
}

// verteile bremst je Art und Gerät. mu ist gehalten.
func (d *Dienst) verteile(e Ereignis, pause time.Duration, jetzt time.Time) {
	d.loese(jetzt)
	k := e.Art + "|" + e.Geraet
	if b := d.s.Bremsen[k]; b != nil {
		b.Weitere++
		b.Ereignis = &e
		return
	}
	d.s.Bremsen[k] = &bremse{Bis: jetzt.Add(pause)}
	d.reiheEin(&sendung{Ereignis: &e, Zeit: jetzt})
}

// loese gibt frei, was lange genug gewartet hat. mu ist gehalten.
func (d *Dienst) loese(jetzt time.Time) {
	for _, k := range slices.Sorted(maps.Keys(d.s.Bremsen)) {
		b := d.s.Bremsen[k]
		if jetzt.Before(b.Bis) {
			continue
		}
		d.dreckig = true
		delete(d.s.Bremsen, k)
		if e := b.Ereignis; e != nil {
			if a := artVon(e.Art); a != nil {
				d.s.Bremsen[k] = &bremse{Bis: jetzt.Add(a.Pause)}
				d.reiheEin(&sendung{Ereignis: e, Weitere: b.Weitere - 1, Zeit: jetzt})
			}
		}
	}
}

// Zustand meldet nur den Wechsel zwischen gestört und in Ordnung. Er ist für
// die Arten Aufloesung, Server und Liste gedacht und darf beliebig oft kommen.
func (d *Dienst) Zustand(art, kennung, name string, gestoert bool) {
	k := art + "|" + kennung
	d.mu.Lock()
	war := d.s.Gestoert[k]
	if war != gestoert {
		d.dreckig = true
		if gestoert {
			d.s.Gestoert[k] = true
		} else {
			delete(d.s.Gestoert, k)
		}
	}
	d.mu.Unlock()
	if war == gestoert {
		return
	}
	e := Ereignis{Art: art, Geraet: kennung, Name: name}
	switch {
	case art == vorgaben.Aufloesung && gestoert:
		e.Titel, e.Text = "Auflösung gestört", "Der Server kann Namen gerade nicht selbst auflösen. Ist ein Reserve-Anbieter eingerichtet, antwortet der."
	case art == vorgaben.Aufloesung:
		e.Titel, e.Text = "Auflösung läuft wieder", "Der Server löst Namen wieder selbst auf."
	case art == vorgaben.Server && gestoert:
		e.Titel, e.Text = "Server nicht erreichbar", name+" meldet sich nicht mehr."
	case art == vorgaben.Server:
		e.Titel, e.Text = "Server wieder erreichbar", name+" meldet sich wieder."
	case art == vorgaben.Liste && gestoert:
		e.Titel, e.Text = "Liste lässt sich nicht laden", "„"+name+"“ ließ sich nicht laden."
	case art == vorgaben.Liste:
		e.Titel, e.Text = "Liste wieder geladen", "„"+name+"“ ist wieder aktuell."
	case art == vorgaben.Sicherung && gestoert:
		e.Name, e.Titel, e.Text = "", "Sicherung klappt nicht", name
	case art == vorgaben.Sicherung:
		e.Name, e.Titel, e.Text = "", "Sicherung läuft wieder", name
	default:
		return
	}
	d.Melde(e)
}

// Letzte liefert höchstens n Ereignisse, das jüngste zuerst.
func (d *Dienst) Letzte(n int) []Ereignis {
	d.mu.Lock()
	defer d.mu.Unlock()
	aus := []Ereignis{}
	for _, e := range slices.Backward(d.s.Ereignisse) {
		if len(aus) >= n {
			break
		}
		aus = append(aus, *e)
	}
	return aus
}

// Gelesen hakt die genannten Ereignisse ab.
func (d *Dienst) Gelesen(ids ...string) {
	d.mu.Lock()
	for _, e := range d.s.Ereignisse {
		if !e.Gelesen && slices.Contains(ids, e.ID) {
			e.Gelesen, d.dreckig = true, true
		}
	}
	d.mu.Unlock()
	d.wecke()
}

// Leere vergisst alle Ereignisse und was noch nicht verschickt ist.
func (d *Dienst) Leere() {
	d.mu.Lock()
	d.s.Ereignisse, d.s.Ausgang, d.dreckig = nil, nil, true
	for _, b := range d.s.Bremsen {
		b.Ereignis, b.Weitere = nil, 0
	}
	d.mu.Unlock()
	d.wecke()
}

func (d *Dienst) sichere() error {
	d.mu.Lock()
	if !d.dreckig {
		d.mu.Unlock()
		return nil
	}
	roh, err := json.Marshal(d.s)
	d.dreckig = false
	d.mu.Unlock()
	if err == nil {
		err = schreibe(d.pfad, roh)
	}
	if err != nil {
		log.Printf("Meldungen nicht gesichert: %v", err)
		d.mu.Lock()
		d.dreckig = true
		d.mu.Unlock()
	}
	return err
}

func (d *Dienst) arbeite(ctx context.Context) {
	jetzt := d.Jetzt()
	d.mu.Lock()
	if d.s.Anfang.IsZero() {
		d.s.Anfang, d.dreckig = jetzt, true
	}
	d.loese(jetzt)
	d.mu.Unlock()
	d.raeumeAuf()
	d.plane(jetzt)
	d.warne(jetzt)
	_ = d.sichere() // vor dem Senden, damit ein Absturz nichts verliert
	d.sende(ctx)
	_ = d.sichere()
}

// Laufe sichert und verschickt, bis ctx endet.
func (d *Dienst) Laufe(ctx context.Context) {
	t := time.NewTicker(takt)
	defer t.Stop()
	for {
		d.arbeite(ctx)
		// Höchstens einmal je Sekunde, auch wenn viel auf einmal kommt.
		select {
		case <-ctx.Done():
			_ = d.sichere()
			return
		case <-time.After(time.Second):
		}
		select {
		case <-ctx.Done():
			_ = d.sichere()
			return
		case <-t.C:
		case <-d.wecker:
		}
	}
}
