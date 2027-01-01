// Package kern hält Einstellungen, Listen und Regeln zusammen und übernimmt
// Änderungen im laufenden Betrieb.
package kern

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/listen"
	"dnsblocker/internal/regeln"
)

// Eingabefehler zeigt an, dass die gewünschte Änderung ungültig ist.
type Eingabefehler struct{ Err error }

func (e Eingabefehler) Error() string { return e.Err.Error() }
func (e Eingabefehler) Unwrap() error { return e.Err }

// ListenStand beschreibt, was von einer Liste gerade geladen ist.
type ListenStand struct {
	Domains int
	Geladen time.Time
	Fehler  string
}

type Kern struct {
	datei   string
	lager   *listen.Lager
	zustand atomic.Pointer[regeln.Zustand]
	umfeld  regeln.Umfeld
	zeiten  regeln.Zeitstand
	// Sperre darf eine Änderung ablehnen, etwa weil dieser Server einem
	// anderen folgt. Sie darf fehlen und wird vor dem Start gesetzt.
	Sperre func(alt, neu *einstellungen.Einstellungen) error

	verlauf string // Ordner mit früheren Ständen
	probe   regeln.Probe
	betrug  func(string) string

	sofort atomic.Bool // Listen beim nächsten Durchgang neu laden

	mu       sync.Mutex  // schützt alles darunter und jede Änderung
	stempel  os.FileInfo // nil, wenn die Datei fehlt
	signatur string
	index    *listen.Index
	kat      *listen.Kategorien
	fehler   map[string]string
	versucht map[string]time.Time
}

// Oeffne liest Einstellungen und bereits geladene Listen.
func Oeffne(ordner string) (*Kern, error) {
	l := filepath.Join(ordner, "listen")
	if err := os.MkdirAll(l, 0o700); err != nil {
		return nil, err
	}
	k := &Kern{datei: filepath.Join(ordner, "einstellungen.json"), verlauf: filepath.Join(ordner, "verlauf"), lager: &listen.Lager{Ordner: l}, fehler: map[string]string{}, versucht: map[string]time.Time{}}
	e, err := einstellungen.Lade(k.datei)
	if err != nil {
		return nil, fmt.Errorf("Einstellungen: %w", err)
	}
	k.stempel = k.liesStempel()
	k.uebernimm(e, true)
	return k, nil
}

// Zustand ist der Zeiger, den der DNS-Dienst bei jeder Anfrage liest.
func (k *Kern) Zustand() *atomic.Pointer[regeln.Zustand] { return &k.zustand }

// Jetzt liefert den gültigen Zustand.
func (k *Kern) Jetzt() *regeln.Zustand { return k.zustand.Load() }

// Einstellungen dürfen nur gelesen werden.
func (k *Kern) Einstellungen() *einstellungen.Einstellungen { return k.Jetzt().Einstellungen() }

// Kategorien listet die bekannten Kategorien.
func (k *Kern) Kategorien() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.kat.Namen()
}

// Dienste listet die bekannten Dienste.
func (k *Kern) Dienste() []listen.Dienst {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.kat.Dienste()
}

// DienstBild liefert das Zeichen eines Dienstes als SVG.
func (k *Kern) DienstBild(name string) []byte {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.kat.Bild(name)
}

// Aendere prüft, sichert und übernimmt eine Änderung. Bei einem Fehler bleibt
// alles beim Alten.
func (k *Kern) Aendere(f func(*einstellungen.Einstellungen) error) error {
	return k.aendere(f, k.Sperre, nil)
}

// Uebernimm ist wie Aendere, aber für den Stand des Hauptservers.
func (k *Kern) Uebernimm(f func(*einstellungen.Einstellungen) error) error {
	return k.aendere(f, nil, nil)
}

func (k *Kern) aendere(f func(*einstellungen.Einstellungen) error, sperre func(alt, neu *einstellungen.Einstellungen) error, merke func(alt *einstellungen.Einstellungen)) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	e := k.Einstellungen().Kopie()
	if err := f(e); err != nil {
		return err
	}
	// Ein älterer Hauptserver oder ein Skript nennt noch frühere Namen.
	e.BenenneKategorienUm()
	if err := e.Pruefe(); err != nil {
		return Eingabefehler{err}
	}
	if sperre != nil {
		if err := sperre(k.Einstellungen(), e); err != nil {
			return Eingabefehler{err}
		}
	}
	alt := k.Einstellungen()
	if err := einstellungen.Sichere(k.datei, e); err != nil {
		return err
	}
	if merke != nil {
		merke(alt)
	}
	k.stempel = k.liesStempel()
	k.uebernimm(e, false)
	return nil
}

// Listen liefert den Stand in der Reihenfolge der Einstellungen.
func (k *Kern) Listen() []ListenStand {
	k.mu.Lock()
	defer k.mu.Unlock()
	e := k.Einstellungen()
	aus := make([]ListenStand, len(e.Listen))
	for i, l := range e.Listen {
		aus[i].Domains = k.index.Anzahl[i]
		for _, a := range l.Adressen {
			if alter, da := k.lager.Alter(a); da {
				if t := time.Now().Add(-alter); aus[i].Geladen.IsZero() || t.Before(aus[i].Geladen) {
					aus[i].Geladen = t
				}
			}
			if f := k.fehler[a]; f != "" {
				aus[i].Fehler = f
			}
		}
	}
	return aus
}

func signatur(e *einstellungen.Einstellungen) string {
	var b strings.Builder
	for _, l := range e.Listen {
		fmt.Fprintln(&b, l.An, l.Adressen)
	}
	return b.String() + e.Kategorien
}

// uebernimm löst den alten Zustand ab. Die Listen werden nur neu gelesen,
// wenn sich an ihnen etwas geändert hat. mu ist gehalten.
func (k *Kern) uebernimm(e *einstellungen.Einstellungen, listenNeu bool) {
	if s := signatur(e); listenNeu || s != k.signatur {
		k.signatur = s
		k.liesListen(e)
	}
	z := regeln.Neu(e, k.index, k.kat)
	z.Umfeld, z.Zeiten, z.Probe, z.Betrug = k.umfeld, k.zeiten, k.probe, k.betrug
	k.zustand.Store(z)
}

// SetzeUmfeld bindet die Geräteerkennung ein.
func (k *Kern) SetzeUmfeld(u regeln.Umfeld) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.umfeld = u
	k.uebernimm(k.Einstellungen(), false)
}

// SetzeZeiten bindet die Zeitkonten ein.
func (k *Kern) SetzeZeiten(z regeln.Zeitstand) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.zeiten = z
	k.uebernimm(k.Einstellungen(), false)
}

// SetzeBetrug bindet den Betrugsschutz ein, siehe regeln.Zustand.
func (k *Kern) SetzeBetrug(f func(domain string) string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.betrug = f
	k.uebernimm(k.Einstellungen(), false)
}

// SetzeProbe bindet die Probeläufe ein.
func (k *Kern) SetzeProbe(p regeln.Probe) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.probe = p
	k.uebernimm(k.Einstellungen(), false)
}

// Hersteller öffnet die Liste, die MAC-Adressen Herstellern zuordnet.
func (k *Kern) Hersteller() (io.ReadCloser, error) {
	return k.lager.Oeffne(einstellungen.HerstellerListe)
}

func (k *Kern) liesListen(e *einstellungen.Einstellungen) {
	x := listen.NeuerIndex(len(e.Listen))
	lies := func(adresse, name string, f func(io.Reader) error) {
		d, err := k.lager.Oeffne(adresse)
		if err != nil {
			return // noch nicht geladen, Pflege holt sie
		}
		defer d.Close()
		if err := f(d); err != nil {
			log.Printf("%s: %v", name, err)
		}
	}
	for i, l := range e.Listen {
		if !l.An {
			continue
		}
		for _, a := range l.Adressen {
			lies(a, l.Name, func(r io.Reader) error { return x.Lies(i, r) })
		}
		log.Printf("Liste %s: %d Domains, %d Zeilen ausgelassen", l.Name, x.Anzahl[i], x.Ausgel[i])
	}
	kat := listen.NeueKategorien(nil)
	if e.Kategorien != "" {
		lies(e.Kategorien, "Kategorien", func(r io.Reader) error {
			n, err := listen.LiesKategorien(r)
			if err == nil {
				kat = n
			}
			return err
		})
		lies(einstellungen.ZusatzKatalog, "Zusatzkatalog", func(r io.Reader) error { return kat.LiesZusatz(r) })
		for _, l := range einstellungen.KategorieListen {
			lies(l.Adresse, "Kategorie "+l.Name, func(r io.Reader) error { return kat.LiesListe(l.Name, r) })
		}
	}
	k.index, k.kat = x, kat
}

func (k *Kern) liesStempel() os.FileInfo {
	i, err := os.Stat(k.datei)
	if err != nil {
		return nil
	}
	return i
}

// gleicherStand vergleicht nicht nur die Zeit. Linux stempelt auf wenige
// Millisekunden genau, zwei Änderungen kurz nacheinander sähen gleich aus.
func gleicherStand(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.ModTime().Equal(b.ModTime()) && a.Size() == b.Size() && os.SameFile(a, b)
}

// LadeNeu holt alle Listen in den nächsten Sekunden neu.
func (k *Kern) LadeNeu() { k.sofort.Store(true) }

// Pflege hält Listen frisch und übernimmt Änderungen an der Datei von Hand.
func (k *Kern) Pflege(ctx context.Context, clients ...*http.Client) {
	k.lager.Clients = clients
	takt := time.NewTicker(2 * time.Second)
	defer takt.Stop()
	for {
		if k.holeFaellige(ctx) {
			k.mu.Lock()
			k.uebernimm(k.Einstellungen(), true)
			k.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-takt.C:
		}
		k.pruefeDatei()
	}
}

func (k *Kern) pruefeDatei() {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.liesStempel()
	if gleicherStand(s, k.stempel) {
		return
	}
	k.stempel = s
	e, err := einstellungen.Lade(k.datei)
	if err != nil {
		log.Printf("Neue Einstellungen sind fehlerhaft, die alten gelten weiter: %v", err)
		return
	}
	k.uebernimm(e, false)
	log.Print("Neue Einstellungen übernommen")
}

func (k *Kern) holeFaellige(ctx context.Context) (neu bool) {
	stunde, sofort := k.Einstellungen().Stunde, k.sofort.Swap(false)
	hole := func(name, adresse string, pruefe func(io.Reader) error) {
		alter, da := k.lager.Alter(adresse)
		if adresse == einstellungen.HerstellerListe && da && alter < 8*24*time.Hour {
			return // ändert sich nur wöchentlich, der Betreiber bittet um Zurückhaltung
		}
		// Einmal am Tag zur gewählten Stunde, sofort nur wenn die Liste fehlt oder
		// die Nacht verpasst wurde. Nach Fehlern erst in zehn Minuten wieder.
		faellig := !da || alter > 30*time.Hour || alter > 12*time.Hour && time.Now().Hour() == stunde
		pause := 10 * time.Minute
		if sofort { // auf Wunsch, aber ohne die Quellen zu bedrängen
			faellig, pause = true, time.Minute
		}
		if !faellig || time.Since(k.versucht[adresse]) < pause || ctx.Err() != nil {
			return
		}
		k.versucht[adresse] = time.Now()
		err := k.lager.Hole(ctx, adresse, pruefe)
		k.mu.Lock()
		defer k.mu.Unlock()
		if err != nil {
			k.fehler[adresse] = err.Error()
			log.Printf("%s nicht geladen, die letzte Fassung gilt weiter: %v", name, err)
			return
		}
		delete(k.fehler, adresse)
		log.Printf("%s geladen", name)
		neu = true
	}
	e := k.Einstellungen()
	for _, l := range e.Listen {
		if l.An {
			for _, a := range l.Adressen {
				hole(l.Name, a, listen.PruefeListe)
			}
		}
	}
	if e.Kategorien != "" {
		hole("Kategorien", e.Kategorien, listen.PruefeKategorien)
		hole("Zusatzkatalog", einstellungen.ZusatzKatalog, listen.PruefeZusatz)
		for _, l := range einstellungen.KategorieListen {
			hole("Kategorie "+l.Name, l.Adresse, listen.PruefeListe)
		}
	}
	if e.Erkennung.An {
		hole("Hersteller", einstellungen.HerstellerListe, listen.PruefeHersteller)
	}
	return neu
}
