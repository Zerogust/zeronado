// Package sicherung legt die Einstellungen einmal am Tag in einem Ordner oder
// über WebDAV ab, auf Wunsch verschlüsselt.
package sicherung

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"dnsblocker/internal/sicherung/vorgaben"
)

// Fehler ist für die Anzeige gedacht.
type Fehler string

func (f Fehler) Error() string { return string(f) }

const (
	// Größeres nimmt das Zurückspielen nicht an.
	maxInhalt = 8 << 20
	maxDatei  = maxInhalt + 1<<10

	endungOffen = ".json"
	endungZu    = ".dnssicherung"
	endungTeil  = ".teil"

	minKennwort = 10
)

// warten liegt zwischen den Versuchen. Danach geht es am nächsten Tag weiter.
var warten = []time.Duration{10 * time.Minute, time.Hour, 3 * time.Hour}

// geheimnis gilt nur für die Adresse, für die es eingetragen wurde. Das
// Kennwort verlässt den Server nie und hat deshalb kein Ziel.
type geheimnis struct {
	Wert string `json:"wert"`
	Ziel string `json:"ziel,omitempty"`
}

// stand liegt auf der Platte.
type stand struct {
	// Kennung steht in jedem Dateinamen. So dürfen mehrere Server in denselben
	// Ordner sichern, ohne einander Stände zu löschen.
	Kennung string `json:"kennung"`

	Ziel   string `json:"ziel"`   // wohin und wie zuletzt gesichert wurde
	Inhalt string `json:"inhalt"` // Prüfsumme der Einstellungen
	Datei  string `json:"datei"`
	Summe  string `json:"summe"` // Prüfsumme der Datei

	Geschrieben time.Time `json:"geschrieben,omitzero"`
	Erfolg      time.Time `json:"erfolg,omitzero"`
	// Eingehaengt ist der Ordner, der schon einmal auf einer anderen Platte
	// lag. Liegt er plötzlich auf der eigenen, fehlt das Netzlaufwerk.
	Eingehaengt string `json:"eingehaengt,omitempty"`

	Plan     string    `json:"plan"`
	Erledigt time.Time `json:"erledigt,omitzero"` // geplanter Zeitpunkt
}

// Dienst sichert. Die Felder werden vor Laufe gesetzt und dürfen fehlen.
type Dienst struct {
	Uhr func() time.Time
	// Zustand erfährt nach jedem Lauf, ob es klappt, nicht nur beim Wechsel.
	Zustand func(gestoert bool, text string)

	einst  func() *vorgaben.Einstellungen
	inhalt func() ([]byte, error)
	daten  string
	belegt chan struct{}
	grenze time.Duration // für einen ganzen Lauf

	// Nur Tests ändern diese beiden.
	wurzeln *x509.CertPool
	platte  func(a, b os.FileInfo) bool

	mu         sync.Mutex
	s          stand
	geheim     map[string]geheimnis
	fehler     string
	fehlerZeit time.Time
	versuche   int
	sperre     time.Time // vorher kein neuer Versuch
	hinweise   []string  // vom letzten Zugriff
	hinweisZu  string    // Ziel dazu
}

// Oeffne liest den letzten Stand aus dem Datenordner. inhalt liefert dasselbe
// wie die Sicherung von Hand.
func Oeffne(daten string, e func() *vorgaben.Einstellungen, inhalt func() ([]byte, error)) (*Dienst, error) {
	d := &Dienst{Uhr: time.Now, einst: e, inhalt: inhalt, daten: daten, belegt: make(chan struct{}, 1), grenze: 2 * time.Minute, platte: gleichePlatte, geheim: map[string]geheimnis{}}
	if err := errors.Join(lies(d.pfad("sicherung.json"), &d.s), lies(d.pfad("sicherung-geheim.json"), &d.geheim)); err != nil {
		return nil, err
	}
	if d.geheim == nil {
		d.geheim = map[string]geheimnis{}
	}
	// Ohne gültige Kennung wäre nicht klar, welche Dateien die eigenen sind.
	if !kennung.MatchString(d.s.Kennung) {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		d.s = stand{Kennung: hex.EncodeToString(b)}
		return d, d.halte()
	}
	return d, nil
}

func (d *Dienst) pfad(name string) string { return filepath.Join(d.daten, name) }

// lies lässt sich von einer beschädigten Datei nicht aufhalten.
func lies[T any](pfad string, ziel *T) error {
	roh, err := os.ReadFile(pfad)
	if errors.Is(err, fs.ErrNotExist) {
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

func schreibe(pfad string, inhalt any) error {
	roh, err := json.Marshal(inhalt)
	if err == nil {
		err = os.WriteFile(pfad+".neu", roh, 0o600)
	}
	if err != nil {
		return err
	}
	return os.Rename(pfad+".neu", pfad)
}

// halte schreibt den Stand fest. mu ist gehalten.
func (d *Dienst) halte() error { return schreibe(d.pfad("sicherung.json"), d.s) }

// Geheimnisse

func herkunft(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"https": "443", "http": "80"}[u.Scheme]
	}
	return u.Scheme + "://" + strings.ToLower(net.JoinHostPort(u.Hostname(), port))
}

// SetzeGeheimnis hinterlegt das Passwort für die eingestellte WebDAV-Adresse
// (vorgaben.WebDAV) oder das Kennwort der Verschlüsselung (vorgaben.Kennwort),
// leer entfernt es. Zurückgegeben wird es nie.
func (d *Dienst) SetzeGeheimnis(art, wert string) error {
	if len(wert) > 1000 || !utf8.ValidString(wert) || strings.ContainsFunc(wert, func(r rune) bool { return r < ' ' || r == 127 }) {
		return Fehler("Das Passwort ist ungültig.")
	}
	neu := geheimnis{Wert: wert}
	switch art {
	case vorgaben.WebDAV:
		if u, err := d.einst().WebDAV.Zerlege(); err == nil {
			neu.Ziel = herkunft(u)
		} else if wert != "" {
			return Fehler("Trage zuerst die WebDAV-Adresse ein und sichere sie.")
		}
	case vorgaben.Kennwort:
		if n := utf8.RuneCountInString(wert); n > 0 && n < minKennwort {
			return Fehler("Das Kennwort braucht mindestens 10 Zeichen.")
		}
	default:
		return Fehler("Dieses Geheimnis gibt es nicht.")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	alt, war := d.geheim[art]
	d.geheim[art] = neu
	if wert == "" {
		delete(d.geheim, art)
	}
	if err := schreibe(d.pfad("sicherung-geheim.json"), d.geheim); err != nil {
		delete(d.geheim, art)
		if war {
			d.geheim[art] = alt
		}
		return err
	}
	if art == vorgaben.Kennwort && alt != neu {
		d.s.Inhalt = "" // beim nächsten Mal mit dem neuen Kennwort schreiben
		return d.halte()
	}
	return nil
}

// Namen

var kennung = regexp.MustCompile(`^[0-9a-f]{8}$`)

const zeitform = "20060102-150405"

var standName = regexp.MustCompile(`^\d{8}-\d{6}(\.json|\.dnssicherung)$`)

func (d *Dienst) vorn() string { return "dnsblocker-" + d.s.Kennung + "-" }

// istStand erkennt nur, was dieser Server abgelegt hat.
func (d *Dienst) istStand(name string) bool {
	rest, ok := strings.CutPrefix(name, d.vorn())
	return ok && standName.MatchString(rest)
}

// istRest erkennt, was ein abgebrochener Lauf liegen ließ.
func (d *Dienst) istRest(name string) bool {
	ohne, teil := strings.CutSuffix(name, endungTeil)
	return ohne == d.vorn()+"test" || teil && d.istStand(ohne)
}

// Ablauf

func (d *Dienst) oeffneZiel(e *vorgaben.Einstellungen) (ziel, error) {
	if err := e.Vollstaendig(); err != nil {
		return nil, Fehler(err.Error() + ".")
	}
	var hinweise []string
	defer func() {
		d.mu.Lock()
		d.hinweise, d.hinweisZu = hinweise, zielName(e)
		d.mu.Unlock()
	}()
	if e.Ziel == vorgaben.WebDAV {
		u, err := e.WebDAV.Zerlege()
		if err != nil {
			return nil, Fehler("Die WebDAV-Adresse ist ungültig.")
		}
		d.mu.Lock()
		g := d.geheim[vorgaben.WebDAV]
		d.mu.Unlock()
		if e.WebDAV.Benutzer != "" {
			if g.Wert == "" {
				return nil, Fehler("Es ist noch kein WebDAV-Passwort hinterlegt.")
			}
			if g.Ziel != herkunft(u) {
				return nil, Fehler("Die WebDAV-Adresse hat sich geändert. Trage das Passwort dafür neu ein.")
			}
		}
		return neuesWebDAV(u, e.WebDAV.Benutzer, g.Wert, d.wurzeln), nil
	}
	o, err := oeffneOrdner(e.Ordner)
	if err != nil {
		return nil, err
	}
	da, err1 := o.wurzel.Stat(".")
	hier, err2 := os.Stat(d.daten)
	if err := errors.Join(err1, err2); err != nil {
		o.schliesse()
		return nil, ordnerFehler(err)
	}
	pfad := filepath.Clean(e.Ordner)
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.platte(da, hier) {
		d.s.Eingehaengt = pfad
	} else if d.s.Eingehaengt == pfad {
		o.schliesse()
		return nil, Fehler("Das Laufwerk ist nicht eingehängt, der Ordner liegt gerade auf der Platte des Servers.")
	} else {
		hinweise = append(hinweise, "Der Ordner liegt auf derselben Platte wie der Server. Fällt sie aus, sind auch die Sicherungen weg.")
	}
	return o, nil
}

func zielName(e *vorgaben.Einstellungen) string {
	if e.Ziel == vorgaben.WebDAV {
		return "webdav|" + e.WebDAV.Adresse + "|" + e.WebDAV.Benutzer
	}
	return "ordner|" + filepath.Clean(e.Ordner)
}

func summe(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// mitFrist lässt immer nur einen Zugriff zu. Ein hängendes Netzlaufwerk lässt
// sich nicht abbrechen, hält so aber auch niemanden auf.
func (d *Dienst) mitFrist(ctx context.Context, f func(context.Context) error) error {
	select {
	case d.belegt <- struct{}{}:
	default:
		return Fehler("Der vorige Zugriff auf das Ziel läuft noch.")
	}
	ctx, stopp := context.WithTimeout(ctx, d.grenze)
	defer stopp()
	fertig := make(chan error, 1)
	go func() {
		err := f(ctx)
		<-d.belegt
		fertig <- err
	}()
	select {
	case err := <-fertig:
		return err
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return Fehler("Das Ziel reagiert nicht.")
		}
		return ctx.Err()
	}
}

// lege schreibt eine Datei und liest sie zur Kontrolle zurück.
func lege(ctx context.Context, z ziel, name string, roh []byte) error {
	if err := z.schreibe(ctx, name, roh); err != nil {
		return err
	}
	zurueck, err := z.lies(ctx, name)
	if err == nil && !bytes.Equal(zurueck, roh) {
		err = Fehler("Die Datei kam am Ziel nicht unverändert an.")
	}
	if err != nil {
		// Auch nach Ablauf der Frist nichts Halbes liegen lassen.
		c, stopp := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer stopp()
		_ = z.loesche(c, name)
	}
	return err
}

func (d *Dienst) kennwort(e *vorgaben.Einstellungen) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	k := d.geheim[vorgaben.Kennwort].Wert
	if e.Verschluesselt && k == "" {
		return "", Fehler("Es ist noch kein Kennwort für die Verschlüsselung hinterlegt.")
	}
	return k, nil
}

// Teste legt am eingestellten Ziel eine Testdatei ab, liest sie und löscht sie
// wieder. Das geht auch, wenn die Sicherung noch ausgeschaltet ist.
func (d *Dienst) Teste(ctx context.Context) error {
	e := *d.einst()
	return d.mitFrist(ctx, func(ctx context.Context) error {
		if _, err := d.kennwort(&e); err != nil {
			return err
		}
		z, err := d.oeffneZiel(&e)
		if err != nil {
			return err
		}
		defer z.schliesse()
		if _, err := z.liste(ctx); err != nil {
			return err
		}
		name := d.vorn() + "test"
		if err := lege(ctx, z, name, []byte("Test "+rand.Text())); err != nil {
			return err
		}
		return z.loesche(ctx, name)
	})
}

func (d *Dienst) sichere(ctx context.Context) error {
	e := *d.einst()
	return d.mitFrist(ctx, func(ctx context.Context) error {
		kennwort, err := d.kennwort(&e)
		if err != nil {
			return err
		}
		roh, err := d.inhalt()
		if err != nil {
			return err
		}
		if len(roh) == 0 || len(roh) > maxInhalt {
			return Fehler("Die Einstellungen sind leer oder zu groß für eine Sicherung.")
		}
		z, err := d.oeffneZiel(&e)
		if err != nil {
			return err
		}
		defer z.schliesse()
		l, err := z.liste(ctx)
		if err != nil {
			return err
		}
		d.mu.Lock()
		alt := d.s
		d.mu.Unlock()
		weg, inhalt := zielName(&e), summe(roh)
		if e.Verschluesselt {
			weg += "|verschluesselt"
		}
		if alt.Ziel != weg || alt.Inhalt != inhalt || !slices.Contains(l, alt.Datei) || !unversehrt(ctx, z, &alt) {
			if alt.Ziel == weg && !slices.ContainsFunc(l, d.istStand) {
				d.mu.Lock()
				d.hinweise = append(d.hinweise, "Am Ziel fehlten alle früheren Stände. Stimmt das Ziel noch?")
				d.mu.Unlock()
			}
			if err := d.schreibeNeu(ctx, z, &e, l, roh, kennwort, weg, inhalt); err != nil {
				return err
			}
		}
		return d.raeumeAuf(ctx, z, e.Behalten)
	})
}

// unversehrt liest den letzten Stand am Ziel und vergleicht ihn.
func unversehrt(ctx context.Context, z ziel, s *stand) bool {
	roh, err := z.lies(ctx, s.Datei)
	return err == nil && summe(roh) == s.Summe
}

func (d *Dienst) schreibeNeu(ctx context.Context, z ziel, e *vorgaben.Einstellungen, l []string, roh []byte, kennwort, weg, inhalt string) error {
	endung, jetzt := endungOffen, d.Uhr()
	if e.Verschluesselt {
		var err error
		if roh, err = verschluessle(roh, kennwort); err != nil {
			return err
		}
		endung = endungZu
	}
	name := ""
	for t := jetzt; name == "" || slices.Contains(l, name); t = t.Add(time.Second) {
		name = d.vorn() + t.Format(zeitform) + endung
	}
	if err := lege(ctx, z, name, roh); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	// Wurde inzwischen das Kennwort gewechselt, zählt dieser Stand nicht.
	if e.Verschluesselt && d.geheim[vorgaben.Kennwort].Wert != kennwort {
		inhalt = ""
	}
	d.s.Ziel, d.s.Inhalt, d.s.Datei, d.s.Summe, d.s.Geschrieben = weg, inhalt, name, summe(roh), jetzt
	return d.halte()
}

// raeumeAuf löscht überzählige eigene Stände, nie den zuletzt geschriebenen.
// Dessen Name kann bei verstellter Uhr der älteste sein.
func (d *Dienst) raeumeAuf(ctx context.Context, z ziel, behalten int) error {
	l, err := z.liste(ctx)
	if err != nil {
		return err
	}
	d.mu.Lock()
	letzte := d.s.Datei
	d.mu.Unlock()
	if !slices.Contains(l, letzte) {
		return Fehler("Der neue Stand steht nicht im Verzeichnis des Ziels. Alte Stände bleiben deshalb liegen.")
	}
	var staende, zuviel []string
	for _, n := range l {
		if n != letzte && d.istStand(n) {
			staende = append(staende, n)
		} else if d.istRest(n) {
			zuviel = append(zuviel, n)
		}
	}
	slices.Sort(staende)
	zuviel = append(zuviel, staende[:max(0, len(staende)-(behalten-1))]...)
	for _, n := range zuviel {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := z.loesche(ctx, n); err != nil {
			return Fehler("Gesichert ist alles, aber ein alter Stand ließ sich nicht löschen: " + err.Error())
		}
	}
	return nil
}

// Jetzt sichert sofort, auch wenn die Automatik ausgeschaltet ist.
func (d *Dienst) Jetzt(ctx context.Context) error { return d.lauf(ctx, false) }

func (d *Dienst) lauf(ctx context.Context, automatik bool) error {
	err := d.sichere(ctx)
	if ctx.Err() != nil {
		return err // abgebrochen, das sagt nichts über das Ziel
	}
	e, jetzt := d.einst(), d.Uhr()
	d.mu.Lock()
	melde := true
	if err == nil {
		d.fehler, d.fehlerZeit, d.versuche, d.sperre = "", time.Time{}, 0, time.Time{}
		d.s.Erfolg, d.s.Erledigt = jetzt, e.Letzter(jetzt)
	} else {
		d.fehler, d.fehlerZeit = err.Error(), jetzt
		log.Printf("Sicherung: %v", err)
		if melde = automatik; automatik {
			d.versuche++
			// Einmal darf es klemmen, etwa beim Neustart des Netzlaufwerks.
			melde = d.versuche > 1
			if d.versuche <= len(warten) {
				d.sperre = jetzt.Add(warten[d.versuche-1])
			} else {
				d.versuche, d.sperre, d.s.Erledigt = 0, time.Time{}, e.Letzter(jetzt)
			}
		}
	}
	if x := d.halte(); x != nil {
		log.Printf("Stand der Sicherung nicht gesichert: %v", x)
	}
	d.mu.Unlock()
	if melde && err != nil {
		d.melde(true, "Die automatische Sicherung klappt nicht: "+err.Error())
	} else if melde {
		d.melde(false, "Die Sicherung ist auf dem neuesten Stand.")
	}
	return err
}

func (d *Dienst) melde(gestoert bool, text string) {
	if d.Zustand != nil {
		d.Zustand(gestoert, text)
	}
}

func (d *Dienst) arbeite(ctx context.Context) {
	e, jetzt := d.einst(), d.Uhr()
	letzter, plan := e.Letzter(jetzt), ""
	if e.An {
		plan = e.Uhrzeit
	}
	d.mu.Lock()
	// Nach dem Einschalten geht es zur nächsten Uhrzeit los, nicht mitten im
	// Einrichten. Auch eine zurückgestellte Uhr soll nichts aufhalten.
	neu := d.s.Plan != plan
	if neu || d.s.Erledigt.After(jetzt) {
		d.s.Plan, d.s.Erledigt, d.versuche, d.sperre = plan, letzter, 0, time.Time{}
		if err := d.halte(); err != nil {
			log.Printf("Stand der Sicherung nicht gesichert: %v", err)
		}
	}
	if neu && !e.An {
		d.fehler, d.fehlerZeit = "", time.Time{}
	}
	faellig := e.An && d.s.Erledigt.Before(letzter) && !jetzt.Before(d.sperre)
	d.mu.Unlock()
	if neu && !e.An {
		d.melde(false, "Die automatische Sicherung ist ausgeschaltet.")
	}
	if faellig {
		_ = d.lauf(ctx, true)
	}
}

// Laufe sichert täglich, bis ctx endet. Was bei ausgeschaltetem Server
// ausgefallen ist, holt es nach.
func (d *Dienst) Laufe(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			d.arbeite(ctx)
		}
	}
}

// Stand ist für die Oberfläche gedacht.
type Stand struct {
	An     bool `json:"an"`
	Laeuft bool `json:"laeuft"`
	// Hinterlegt, nicht lesbar.
	Passwort bool `json:"passwort_hinterlegt"` // für die eingestellte Adresse
	Kennwort bool `json:"kennwort_hinterlegt"`

	Erfolg      time.Time `json:"erfolg,omitzero"`      // zuletzt geprüft und aktuell
	Geschrieben time.Time `json:"geschrieben,omitzero"` // zuletzt neu geschrieben
	Datei       string    `json:"datei"`
	Fehler      string    `json:"fehler"`
	FehlerZeit  time.Time `json:"fehler_zeit,omitzero"`
	Naechste    time.Time `json:"naechste,omitzero"`
	Hinweise    []string  `json:"hinweise"`
}

// Stand greift nicht auf das Ziel zu und antwortet immer sofort.
func (d *Dienst) Stand() Stand {
	e, jetzt := d.einst(), d.Uhr()
	d.mu.Lock()
	defer d.mu.Unlock()
	aus := Stand{An: e.An, Laeuft: len(d.belegt) > 0, Kennwort: d.geheim[vorgaben.Kennwort].Wert != "", Erfolg: d.s.Erfolg, Geschrieben: d.s.Geschrieben, Datei: d.s.Datei, Fehler: d.fehler, FehlerZeit: d.fehlerZeit, Hinweise: []string{}}
	u, err := e.WebDAV.Zerlege()
	if err == nil {
		g := d.geheim[vorgaben.WebDAV]
		aus.Passwort = g.Wert != "" && g.Ziel == herkunft(u)
	}
	if e.An {
		aus.Naechste = e.Naechster(jetzt)
		if d.sperre.After(jetzt) && d.sperre.Before(aus.Naechste) {
			aus.Naechste = d.sperre
		}
	}
	if e.Ziel == vorgaben.WebDAV && err == nil && u.Scheme == "http" {
		s := "Ohne https lassen sich Benutzer und Passwort im Heimnetz mitlesen."
		if !e.Verschluesselt {
			s = "Ohne https lassen sich Benutzer, Passwort und Sicherung im Heimnetz mitlesen."
		}
		aus.Hinweise = append(aus.Hinweise, s)
	}
	if d.hinweisZu == zielName(e) {
		aus.Hinweise = append(aus.Hinweise, d.hinweise...)
	}
	return aus
}
