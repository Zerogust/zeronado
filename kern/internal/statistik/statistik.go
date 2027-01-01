// Package statistik zählt Anfragen je Stunde, Gerät und Domain und hebt die
// Tageswerte 30 Tage auf.
package statistik

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/regeln"
)

const (
	aufheben = 30
	// Ein Gerät mit einer Störung kann beliebig viele Namen erfinden. Darüber
	// hinaus wird nur noch gezählt, aber kein Name mehr gemerkt.
	maxDomains = 5000
	// Handys wechseln ihre IPv6-Adresse ständig, und auch die lässt sich
	// erfinden. Weitere unbekannte Adressen zählen zusammen unter Sonstige.
	maxGeraete = 2000
	datum      = "2006-01-02"
	// So viele Domains werden am Stück kopiert, dann kommen wartende Anfragen
	// an die Reihe.
	amStueck = 256
)

// Sonstige ist die Kennung für alle unbekannten Geräte über der Obergrenze.
const Sonstige = "sonstige"

// Reihenfolge der Wege in Zelle.W.
var wege = map[string]int{dnsdienst.WegBlockiert: 0, dnsdienst.WegSpeicher: 1, dnsdienst.WegSelbst: 2, dnsdienst.WegReserve: 3, dnsdienst.WegAnbieter: 4, dnsdienst.WegEigen: 2}

// Zelle zählt einen Zeitabschnitt eines Geräts.
type Zelle struct {
	W   [5]uint32         `json:"w"`
	Ms  float64           `json:"ms"` // Summe
	Kat map[string]uint32 `json:"k,omitempty"`
}

// Werte sind die Zahlen eines Geräts über alle Abschnitte.
type Werte struct {
	Abschnitte []Zelle              `json:"a"`
	Domains    map[string][2]uint32 `json:"d"` // Anfragen, davon blockiert
	Typen      map[string]uint32    `json:"t"`
	Gruende    map[string]uint32    `json:"g"`
}

// Auswertung enthält je Gerät die Werte und je Domain Kategorie und Dienst.
type Auswertung struct {
	Datum   string               `json:"datum"`
	Geraete map[string]*Werte    `json:"geraete"`
	Domains map[string][2]string `json:"domains"`
}

func neu(d string) *Auswertung {
	return &Auswertung{Datum: d, Geraete: map[string]*Werte{}, Domains: map[string][2]string{}}
}

func (a *Auswertung) werte(id string, n, domains int) *Werte {
	w := a.Geraete[id]
	if w == nil {
		w = &Werte{Abschnitte: make([]Zelle, n), Domains: make(map[string][2]uint32, domains), Typen: map[string]uint32{}, Gruende: map[string]uint32{}}
		a.Geraete[id] = w
	}
	return w
}

func (z *Zelle) dazu(x *Zelle) {
	for i := range z.W {
		z.W[i] += x.W[i]
	}
	z.Ms += x.Ms
	for k, n := range x.Kat {
		if z.Kat == nil {
			z.Kat = map[string]uint32{}
		}
		z.Kat[k] += n
	}
}

// dazu nimmt einen Tag auf. ziel ordnet eine Stunde dem Abschnitt zu. pause
// darf fehlen und wird immer wieder zwischendurch gerufen. Kommt in der Zeit
// etwas zu t dazu, ist es je nach Zufall schon dabei.
func (a *Auswertung) dazu(t *Auswertung, abschnitte int, ziel func(stunde int) int, pause func()) {
	n := 0
	atme := func() {
		if n++; pause != nil && n%amStueck == 0 {
			pause()
		}
	}
	for id, x := range t.Geraete {
		w := a.werte(id, abschnitte, len(x.Domains))
		for h := range x.Abschnitte {
			w.Abschnitte[ziel(h)].dazu(&x.Abschnitte[h])
		}
		for d, n := range x.Domains {
			alt := w.Domains[d]
			w.Domains[d] = [2]uint32{alt[0] + n[0], alt[1] + n[1]}
			atme()
		}
		for k, n := range x.Typen {
			w.Typen[k] += n
		}
		for k, n := range x.Gruende {
			w.Gruende[k] += n
		}
	}
	for d, k := range t.Domains {
		a.Domains[d] = k
		atme()
	}
}

func gleich(i int) int { return i }

// Statistik hat zwei Sperren. Auf mu wartet jede DNS-Anfrage, deshalb liegt
// darunter weder Lesen noch Schreiben noch JSON. platte ordnet alles, was
// Dateien anfasst. Wer beide braucht, nimmt platte zuerst.
type Statistik struct {
	ordner string
	Jetzt  func() time.Time

	mu       sync.Mutex
	heute    *Auswertung
	von, bis time.Time     // Grenzen von heute
	offen    []*Auswertung // fertige Tage, noch nicht geschrieben und ab jetzt unverändert
	wecke    chan struct{} // offen ist gefüllt

	platte   sync.Mutex
	frueh    map[int]*Auswertung // Summe der Tage vor fruehTag, je Zeitraum, ab dem Bau unverändert
	fruehTag string
}

// Oeffne liest den angefangenen Tag wieder ein.
func Oeffne(ordner string, jetzt func() time.Time) (*Statistik, error) {
	if err := os.MkdirAll(ordner, 0o700); err != nil {
		return nil, err
	}
	s := &Statistik{ordner: ordner, Jetzt: jetzt, frueh: map[int]*Auswertung{}, wecke: make(chan struct{}, 1)}
	s.heute = s.beginne(jetzt().Format(datum))
	return s, nil
}

// beginne liefert, was von einem Tag schon da ist, sonst einen leeren.
func (s *Statistik) beginne(d string) *Auswertung {
	for _, t := range slices.Backward(s.offen) {
		if t.Datum == d {
			a := neu(d)
			a.dazu(t, 24, gleich, nil)
			return a
		}
	}
	if a := s.lies(d); a != nil {
		return a
	}
	return neu(d)
}

func (s *Statistik) lies(d string) *Auswertung {
	roh, err := os.ReadFile(filepath.Join(s.ordner, d+".json"))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("Statistik %s: %v", d, err)
		}
		return nil
	}
	a := neu(d)
	if err := json.Unmarshal(roh, a); err != nil {
		log.Printf("Statistik %s ist unlesbar: %v", d, err)
		return nil
	}
	for id, w := range a.Geraete {
		if w == nil || len(w.Abschnitte) != 24 || w.Domains == nil || w.Typen == nil || w.Gruende == nil {
			delete(a.Geraete, id)
			continue
		}
		for i := range w.Abschnitte {
			einstellungen.HeutigeZahlen(w.Abschnitte[i].Kat)
		}
	}
	for d, k := range a.Domains {
		a.Domains[d] = [2]string{einstellungen.HeutigeKategorie(k[0]), k[1]}
	}
	return a
}

func (s *Statistik) schreibe(d string, roh []byte) {
	pfad := filepath.Join(s.ordner, d+".json")
	err := os.WriteFile(pfad+".neu", roh, 0o600)
	if err == nil {
		err = os.Rename(pfad+".neu", pfad)
	}
	if err != nil {
		log.Printf("Statistik nicht gesichert: %v", err)
	}
}

// wechsel beginnt um Mitternacht einen neuen Tag. mu ist gehalten. Es zählt
// die Uhr und nicht der Beginn einer Anfrage: Der liegt bei einer langsamen
// Antwort noch am Vortag, und der ist abgeschlossen. Nur wenn die Uhr selbst
// zurückgestellt wurde, geht es bei einem früheren Tag weiter.
func (s *Statistik) wechsel(jetzt time.Time) {
	if !jetzt.Before(s.von) && jetzt.Before(s.bis) {
		return
	}
	j, m, t := jetzt.Date()
	s.von, s.bis = time.Date(j, m, t, 0, 0, 0, 0, jetzt.Location()), time.Date(j, m, t+1, 0, 0, 0, 0, jetzt.Location())
	d := jetzt.Format(datum)
	if d == s.heute.Datum {
		return
	}
	alt := s.heute
	s.heute = s.beginne(d)
	s.offen = append(s.offen, alt)
	select {
	case s.wecke <- struct{}{}:
	default:
	}
}

// schliesse schreibt fertige Tage und löscht zu alte. platte ist gehalten.
func (s *Statistik) schliesse() {
	s.mu.Lock()
	l := slices.Clone(s.offen)
	s.mu.Unlock()
	if len(l) == 0 {
		return
	}
	for _, a := range l {
		if roh, err := json.Marshal(a); err == nil {
			s.schreibe(a.Datum, roh)
		}
	}
	clear(s.frueh)
	s.mu.Lock()
	s.offen = slices.Delete(s.offen, 0, len(l))
	s.mu.Unlock()
	grenze := s.Jetzt().AddDate(0, 0, -aufheben).Format(datum)
	alle, _ := os.ReadDir(s.ordner)
	for _, f := range alle {
		tag, ok := strings.CutSuffix(f.Name(), ".json")
		if _, err := time.Parse(datum, tag); ok && err == nil && tag < grenze {
			_ = os.Remove(filepath.Join(s.ordner, f.Name()))
		}
	}
}

// Nimm zählt einen Protokolleintrag.
func (s *Statistik) Nimm(e dnsdienst.Eintrag) {
	s.mu.Lock()
	defer s.mu.Unlock()
	jetzt := s.Jetzt()
	s.wechsel(jetzt)
	stunde := e.Zeit.Hour()
	if e.Zeit.Before(s.von) {
		stunde = jetzt.Hour()
	}
	id := e.ID
	if s.heute.Geraete[id] == nil && len(s.heute.Geraete) >= maxGeraete {
		if _, err := netip.ParseAddr(id); err == nil {
			id = Sonstige
		}
	}
	w := s.heute.werte(id, 24, 0)
	z := &w.Abschnitte[stunde]
	weg := wege[e.Weg]
	z.W[weg]++
	z.Ms += float64(e.Dauer.Microseconds()) / 1000
	w.Typen[e.Typ]++
	b := uint32(0)
	if weg == 0 {
		b = 1
		w.Gruende[kurz(e.Grund)]++
	} else if e.Kategorie != "" {
		if z.Kat == nil {
			z.Kat = map[string]uint32{}
		}
		z.Kat[e.Kategorie]++
	}
	alt, da := w.Domains[e.Domain]
	if da || len(w.Domains) < maxDomains {
		w.Domains[e.Domain] = [2]uint32{alt[0] + 1, alt[1] + b}
		if e.Kategorie != "" {
			s.heute.Domains[e.Domain] = [2]string{e.Kategorie, e.Dienst}
		}
	}
}

// kurz fasst Gründe zusammen: der Listenname, sonst Regel oder Sperre.
func kurz(grund string) string {
	if l, ok := strings.CutPrefix(grund, "Liste: "); ok {
		name, _, _ := strings.Cut(l, ", über die Weiterleitung")
		return name
	}
	if strings.HasPrefix(grund, "Regel: ") {
		return "Eigene Regeln"
	}
	if strings.HasPrefix(grund, regeln.Betrug) {
		return "Betrugsschutz"
	}
	if strings.HasPrefix(grund, regeln.Heimweg) {
		return "Heimnetz-Schutz"
	}
	if strings.HasPrefix(grund, "Zeit: ") {
		return "Zeitkonten"
	}
	if !strings.HasPrefix(grund, "Internet ") {
		return "Kinderschutz"
	}
	return "Gesperrte Geräte"
}

// Werte fasst die letzten Tage zusammen. Bei einem Tag ist ein Abschnitt eine
// Stunde, sonst ein Tag. Das Ergebnis gehört dem Aufrufer.
func (s *Statistik) Werte(tage int) *Auswertung {
	tage = min(max(tage, 1), aufheben)
	s.mu.Lock()
	jetzt := s.Jetzt()
	s.wechsel(jetzt)
	// Auch wenn gleich ein neuer Tag beginnt, bleibt es bei diesem.
	heute, offen := s.heute, len(s.offen) > 0
	s.mu.Unlock()
	a := neu(heute.Datum)
	if tage == 1 {
		if offen {
			s.schreibeFertige()
		}
		s.kopiere(a, heute, 24, gleich)
		return a
	}
	a.dazu(s.fruehere(tage, jetzt, heute.Datum), tage, gleich, nil)
	s.kopiere(a, heute, tage, func(int) int { return tage - 1 })
	return a
}

// kopiere nimmt den laufenden Tag in a auf und lässt dabei immer wieder
// Anfragen vor.
func (s *Statistik) kopiere(a, heute *Auswertung, abschnitte int, ziel func(int) int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a.dazu(heute, abschnitte, ziel, func() {
		s.mu.Unlock()
		runtime.Gosched()
		s.mu.Lock()
	})
}

// fruehere fasst die Tage vor heute zusammen. Nur das erste Mal am Tag liest
// Dateien. Am Ergebnis darf niemand etwas ändern.
func (s *Statistik) fruehere(tage int, jetzt time.Time, heute string) *Auswertung {
	s.platte.Lock()
	defer s.platte.Unlock()
	s.schliesse()
	if s.fruehTag != heute {
		clear(s.frueh)
		s.fruehTag = heute
	}
	f := s.frueh[tage]
	if f == nil {
		f = neu(heute)
		for i := range tage - 1 {
			if t := s.lies(jetzt.AddDate(0, 0, i+1-tage).Format(datum)); t != nil {
				f.dazu(t, tage, func(int) int { return i }, nil)
			}
		}
		s.frueh[tage] = f
	}
	return f
}

// Summe zählt die Anfragen eines Geräts.
type Summe struct{ Alle, Blockiert uint32 }

// Heute nennt nur die Summen des laufenden Tages, je Gerät. Das ist viel
// billiger als Werte.
func (s *Statistik) Heute() map[string]Summe {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wechsel(s.Jetzt())
	aus := make(map[string]Summe, len(s.heute.Geraete))
	for id, w := range s.heute.Geraete {
		var x Summe
		for i := range w.Abschnitte {
			z := &w.Abschnitte[i].W
			x.Blockiert += z[0]
			x.Alle += z[0] + z[1] + z[2] + z[3] + z[4]
		}
		aus[id] = x
	}
	return aus
}

func (s *Statistik) schreibeFertige() {
	s.platte.Lock()
	defer s.platte.Unlock()
	s.schliesse()
}

// Sichere schreibt den laufenden Tag.
func (s *Statistik) Sichere() {
	s.platte.Lock()
	defer s.platte.Unlock()
	s.schliesse()
	s.mu.Lock()
	heute := s.heute
	s.mu.Unlock()
	a := neu(heute.Datum)
	s.kopiere(a, heute, 24, gleich)
	if roh, err := json.Marshal(a); err == nil {
		s.schreibe(a.Datum, roh)
	}
}

// Laufe sichert alle fünf Minuten und beim Beenden.
func (s *Statistik) Laufe(ctx context.Context) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			s.Sichere()
			return
		case <-s.wecke:
			s.schreibeFertige()
		case <-t.C:
			s.Sichere()
		}
	}
}
