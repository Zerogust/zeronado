// Package zeiten schätzt aus den DNS-Anfragen, wie lange ein Gerät heute etwas
// genutzt hat. Jede Minute mit passenden Anfragen zählt. Kurze Lücken zählen
// mit, weil ein laufendes Video nicht jede Minute neu nachfragt.
package zeiten

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/regeln"
)

const (
	tagForm     = "2006-01-02"
	aufheben    = 31   // Tage im Verlauf
	maxBlaetter = 2000 // Obergrenze beim Abgleich
	// Lücken bis zu so vielen Minuten zählen mit.
	lueckeDienst, lueckeInternet = 10, 5
	// Ein Gerät fragt auch unbenutzt nach. Beim ganzen Internet zählt eine
	// Minute daher erst ab so vielen Anfragen.
	abAnfragen, abNutzung = 10, 3
)

// Kategorien, deren Anfragen meist jemand am Gerät auslöst.
var nutzung = []string{"Streaming", "Social Media", "Spiele", "KI", "Einkaufen", "Nachrichten", "Foren", "Dating", "Glücksspiel", einstellungen.Pornografie}

type bonus struct {
	Minuten int       `json:"minuten"`
	Offen   time.Time `json:"offen"` // so lange zählt die erlaubte Uhrzeit nicht
}

// minuten hat ein Bit je Minute des Tages. So lassen sich die Zahlen zweier
// Server zusammenlegen, ohne etwas doppelt zu zählen.
type minuten [180]byte

func (m *minuten) MarshalJSON() ([]byte, error) { return json.Marshal(m[:]) }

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

type blatt struct {
	Minuten *minuten         `json:"minuten"`
	Bonus   map[string]bonus `json:"bonus,omitempty"`
}

type stand struct {
	Tag     string                    `json:"tag"`
	Konten  map[string]*blatt         `json:"konten"` // "<Konto>|<Schlüssel>"
	Verlauf map[string]map[string]int `json:"verlauf,omitempty"`
	Boni    map[string]map[string]int `json:"boni,omitempty"` // geschenkte Zeit früherer Tage
}

type zaehler struct{ minute, alle, nutzung int }

// Buch führt alle Zeitkonten.
type Buch struct {
	Zustand func() *regeln.Zustand

	pfad   string
	platte sync.Mutex // ordnet das Schreiben, wird vor mu genommen
	// Auf mu wartet jede DNS-Anfrage, darunter wird nie geschrieben.
	mu      sync.Mutex
	d       stand
	dreckig bool
	je      map[string]zaehler // Anfragen je Gerät in der laufenden Minute
}

func Oeffne(ordner string, z func() *regeln.Zustand) (*Buch, error) {
	b := &Buch{Zustand: z, pfad: filepath.Join(ordner, "zeiten.json"), je: map[string]zaehler{}}
	roh, err := os.ReadFile(b.pfad)
	if err == nil {
		err = json.Unmarshal(roh, &b.d)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", b.pfad, err)
	}
	b.d.saeubere()
	return b, nil
}

func (d *stand) saeubere() {
	if d.Konten == nil {
		d.Konten = map[string]*blatt{}
	}
	if d.Verlauf == nil {
		d.Verlauf = map[string]map[string]int{}
	}
	if d.Boni == nil {
		d.Boni = map[string]map[string]int{}
	}
	for k, x := range d.Konten {
		if x == nil {
			delete(d.Konten, k)
		} else if x.Minuten == nil {
			x.Minuten = new(minuten)
		}
	}
}

// wechsel legt um Mitternacht neue Blätter an und geht nie zurück: Eine
// langsame Anfrage von gestern Abend würde sonst den Verlauf von gestern
// überschreiben. mu ist gehalten.
func (b *Buch) wechsel(jetzt time.Time) {
	tag := jetzt.Format(tagForm)
	if tag <= b.d.Tag {
		return
	}
	if len(b.d.Konten) > 0 {
		v, boni := map[string]int{}, map[string]int{}
		for k, x := range b.d.Konten {
			for _, y := range x.Bonus {
				boni[k] += y.Minuten
			}
			if n := x.Minuten.summe(); n > 0 {
				v[k] = n
			}
		}
		b.d.Verlauf[b.d.Tag], b.d.Boni[b.d.Tag] = v, boni
	}
	grenze := jetzt.AddDate(0, 0, -aufheben).Format(tagForm)
	for t := range b.d.Verlauf {
		if t < grenze {
			delete(b.d.Verlauf, t)
			delete(b.d.Boni, t)
		}
	}
	b.d.Tag, b.d.Konten, b.dreckig = tag, map[string]*blatt{}, true
	clear(b.je)
}

// stelle hilft, wenn die Uhr vorging. Sonst zählte bis zu dem falschen Tag kein
// Konto mehr. mu ist gehalten.
func (b *Buch) stelle(jetzt time.Time) {
	tag := jetzt.Format(tagForm)
	if tag >= b.d.Tag {
		return
	}
	b.d.Tag, b.dreckig = tag, true
	for _, m := range []map[string]map[string]int{b.d.Verlauf, b.d.Boni} {
		maps.DeleteFunc(m, func(t string, _ map[string]int) bool { return t >= tag })
	}
}

func (b *Buch) blatt(k string) *blatt {
	x := b.d.Konten[k]
	if x == nil {
		x = &blatt{Minuten: new(minuten)}
		b.d.Konten[k] = x
	}
	return x
}

// Nimm rechnet eine Anfrage an.
func (b *Buch) Nimm(e dnsdienst.Eintrag) {
	if e.Weg == dnsdienst.WegBlockiert || e.Weg == dnsdienst.WegEigen && e.Grund != "SafeSearch" {
		return
	}
	z := b.Zustand()
	l := z.Anrechnen(z.WerVon(e.ID, e.IP), e.Kategorie, e.Dienst)
	if len(l) == 0 {
		return
	}
	m := e.Zeit.Hour()*60 + e.Zeit.Minute()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.wechsel(e.Zeit)
	if e.Zeit.Format(tagForm) != b.d.Tag {
		return // Erst nach Mitternacht beantwortet, der Tag ist abgeschlossen.
	}
	j := b.je[e.ID]
	if j.minute != m {
		j = zaehler{minute: m}
	}
	j.alle++
	if slices.Contains(nutzung, e.Kategorie) {
		j.nutzung++
	}
	b.je[e.ID] = j
	for _, a := range l {
		luecke := lueckeDienst
		if a.Internet {
			if luecke = lueckeInternet; j.alle < abAnfragen && j.nutzung < abNutzung {
				continue
			}
		}
		x := b.blatt(a.Konto + "|" + a.Schluessel).Minuten
		if x.hat(m) {
			continue
		}
		b.dreckig = true
		x.setze(m)
		for i := 1; i <= luecke && i <= m; i++ {
			if x.hat(m - i) {
				for i--; i > 0; i-- {
					x.setze(m - i)
				}
				break
			}
		}
	}
}

// Stand liefert die Zahlen von heute.
func (b *Buch) Stand(konto, schluessel string, jetzt time.Time) (genutzt, bon int, offen time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	x := b.d.Konten[konto+"|"+schluessel]
	if x == nil || b.d.Tag != jetzt.Format(tagForm) {
		return 0, 0, time.Time{}
	}
	for _, y := range x.Bonus {
		bon += y.Minuten
		if y.Offen.After(offen) {
			offen = y.Offen
		}
	}
	if bon <= 0 {
		offen = time.Time{}
	}
	return x.Minuten.summe(), bon, offen
}

// Am liefert die Zahlen eines früheren Tages.
func (b *Buch) Am(konto, schluessel string, tag time.Time) (genutzt, bon int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t, k := tag.Format(tagForm), konto+"|"+schluessel
	if t != b.d.Tag {
		return b.d.Verlauf[t][k], b.d.Boni[t][k]
	}
	// Nach Mitternacht kann das letzte Blatt noch offen sein.
	x := b.d.Konten[k]
	if x == nil {
		return 0, 0
	}
	for _, y := range x.Bonus {
		bon += y.Minuten
	}
	return x.Minuten.summe(), bon
}

// Gib schenkt für heute Zeit oder nimmt sie mit einer negativen Zahl zurück.
func (b *Buch) Gib(konto, schluessel string, min int, offen, jetzt time.Time) error {
	b.mu.Lock()
	b.wechsel(jetzt)
	x := b.blatt(konto + "|" + schluessel)
	if x.Bonus == nil {
		x.Bonus = map[string]bonus{}
	}
	x.Bonus[einstellungen.NeueID()] = bonus{min, offen}
	b.dreckig = true
	b.mu.Unlock()
	return b.sichere()
}

// Verlauf nennt die Minuten der letzten sieben Tage, heute zuletzt.
func (b *Buch) Verlauf(konto, schluessel string, jetzt time.Time) [7]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	var aus [7]int
	k := konto + "|" + schluessel
	for i := range aus {
		tag := jetzt.AddDate(0, 0, i-6).Format(tagForm)
		if tag == b.d.Tag {
			if x := b.d.Konten[k]; x != nil {
				aus[i] = x.Minuten.summe()
			}
		} else {
			aus[i] = b.d.Verlauf[tag][k]
		}
	}
	return aus
}

// Teile gibt den Stand für andere Server heraus.
func (b *Buch) Teile() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return json.Marshal(b.d)
}

// Mische legt den Stand eines anderen Servers dazu.
func (b *Buch) Mische(roh []byte) error {
	var x stand
	if err := json.Unmarshal(roh, &x); err != nil {
		return err
	}
	x.saeubere()
	b.mu.Lock()
	defer b.mu.Unlock()
	if x.Tag == "" || x.Tag != time.Now().Format(tagForm) {
		return nil
	}
	b.wechsel(time.Now())
	grenze := time.Now().AddDate(0, 0, -aufheben).Format(tagForm)
	b.dazu(b.d.Verlauf, x.Verlauf, grenze)
	b.dazu(b.d.Boni, x.Boni, grenze)
	for k, y := range x.Konten {
		if b.d.Konten[k] == nil && len(b.d.Konten) >= maxBlaetter {
			continue
		}
		z := b.blatt(k)
		for i := range z.Minuten {
			if n := z.Minuten[i] | y.Minuten[i]; n != z.Minuten[i] {
				z.Minuten[i], b.dreckig = n, true
			}
		}
		for id, g := range y.Bonus {
			if _, da := z.Bonus[id]; !da {
				if z.Bonus == nil {
					z.Bonus = map[string]bonus{}
				}
				z.Bonus[id], b.dreckig = g, true
			}
		}
	}
	return nil
}

// dazu übernimmt frühere Tage. Weicht etwas ab, gilt der höhere Wert.
func (b *Buch) dazu(ziel, quelle map[string]map[string]int, grenze string) {
	for tag, werte := range quelle {
		if tag < grenze || tag >= b.d.Tag || len(tag) != len(tagForm) || len(werte) > maxBlaetter {
			continue
		}
		if ziel[tag] == nil {
			ziel[tag] = map[string]int{}
		}
		for k, n := range werte {
			if alt, da := ziel[tag][k]; !da || n > alt {
				ziel[tag][k], b.dreckig = n, true
			}
		}
	}
}

// sichere schreibt den Stand, falls sich etwas geändert hat.
func (b *Buch) sichere() error {
	b.platte.Lock()
	defer b.platte.Unlock()
	b.mu.Lock()
	if !b.dreckig {
		b.mu.Unlock()
		return nil // Ein anderer war schneller.
	}
	roh, err := json.Marshal(b.d)
	b.dreckig = err != nil
	b.mu.Unlock()
	if err == nil {
		err = os.WriteFile(b.pfad+".neu", roh, 0o600)
	}
	if err == nil {
		err = os.Rename(b.pfad+".neu", b.pfad)
	}
	if err != nil {
		b.mu.Lock()
		b.dreckig = true // Beim nächsten Mal noch einmal versuchen.
		b.mu.Unlock()
	}
	return err
}

func (b *Buch) pflege() {
	da := map[string]bool{}
	for _, k := range b.Zustand().Einstellungen().Kinder.Zeiten {
		da[k.ID] = true
	}
	b.mu.Lock()
	jetzt := time.Now() // unter mu, damit kein Eintrag neuer sein kann
	b.stelle(jetzt)
	b.wechsel(jetzt)
	for k := range b.d.Konten {
		if id, _, _ := strings.Cut(k, "|"); !da[id] {
			delete(b.d.Konten, k)
			b.dreckig = true
		}
	}
	b.mu.Unlock()
	if err := b.sichere(); err != nil {
		log.Printf("Zeitkonten: %v", err)
	}
}

// Laufe sichert jede Minute, bis ctx endet.
func (b *Buch) Laufe(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		b.pflege()
		select {
		case <-ctx.Done():
			b.pflege()
			return
		case <-t.C:
		}
	}
}
