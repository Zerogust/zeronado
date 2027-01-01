// Package aktuell sieht nach neuen Versionen und tauscht das Programm aus.
//
// Der Dienst selbst läuft ohne root und kann sich nicht ersetzen. Er legt nur
// eine leere Datei ab. Darauf startet systemd das Programm noch einmal als
// root (siehe wechsel.go). Was geladen wird, bestimmt allein dieser Teil.
package aktuell

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// Quelle ist das Projekt, aus dem neue Versionen kommen.
	Quelle = "https://github.com/Zerogust/zeronado"

	wunschDatei = "update-anfordern"
	merkDatei   = "aktualisierung.json"
	ablage      = "/var/lib/zeronado-update"
	ausloeser   = "/etc/systemd/system/zeronado-update.path"
)

// Arten, auf die das Programm eingerichtet sein kann.
const (
	ArtKnopf  = "knopf"  // kann sich auf Knopfdruck aktualisieren
	ArtDocker = "docker" // das Abbild wird von außen getauscht
	ArtHand   = "hand"
)

// Ergebnis beschreibt den letzten Versuch.
type Ergebnis struct {
	Zeit   time.Time `json:"zeit"`
	Von    string    `json:"von"`
	Nach   string    `json:"nach"`
	Laeuft bool      `json:"laeuft"`
	Ok     bool      `json:"ok"`
	Text   string    `json:"text,omitempty"`
}

// Stand ist, was die Oberfläche zeigt.
type Stand struct {
	Version  string    `json:"version"`
	Neueste  string    `json:"neueste"`
	Neu      bool      `json:"neu"`
	Geprueft time.Time `json:"geprueft"`
	Fehler   string    `json:"fehler,omitempty"`
	Taeglich bool      `json:"taeglich"`
	Art      string    `json:"art"`
	Abbild   string    `json:"abbild,omitempty"`
	Laeuft   bool      `json:"laeuft"`
	Letztes  *Ergebnis `json:"letztes,omitempty"`
	Seite    string    `json:"seite"`
}

type gemerkt struct {
	Neueste  string    `json:"neueste"`
	Geprueft time.Time `json:"geprueft"`
	Aus      bool      `json:"aus"` // nicht täglich nachsehen
}

// Dienst sieht im Auftrag der Oberfläche nach neuen Versionen.
type Dienst struct {
	ordner, version string
	client          *http.Client
	quelle, ablage  string
	art, abbild     string

	mu      sync.Mutex
	m       gemerkt
	fehler  string
	versuch time.Time
}

// Oeffne liest, was beim letzten Nachsehen herauskam.
func Oeffne(ordner, version string, c *http.Client) *Dienst {
	d := &Dienst{ordner: ordner, version: version, quelle: Quelle, ablage: ablage, art: ArtHand, abbild: os.Getenv("ZERONADO_ABBILD")}
	kopie := *c
	kopie.Timeout = 30 * time.Second
	// Die Adresse der Weiterleitung nennt die Version, mehr wird nicht geladen.
	kopie.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	d.client = &kopie
	if d.abbild != "" {
		d.art = ArtDocker
	}
	if roh, err := os.ReadFile(filepath.Join(ordner, merkDatei)); err == nil && json.Unmarshal(roh, &d.m) != nil {
		d.m = gemerkt{} // unlesbar, das nächste Nachsehen ersetzt sie
	}
	return d
}

func (d *Dienst) Stand() Stand {
	d.mu.Lock()
	defer d.mu.Unlock()
	// Das Installationsskript kann den Auslöser auch nachträglich einrichten.
	if _, err := os.Stat(ausloeser); err == nil && d.art == ArtHand {
		d.art = ArtKnopf
	}
	s := Stand{Version: d.version, Neueste: d.m.Neueste, Neu: Neuer(d.m.Neueste, d.version), Geprueft: d.m.Geprueft, Fehler: d.fehler, Taeglich: !d.m.Aus, Art: d.art, Abbild: d.abbild, Seite: d.quelle + "/releases"}
	if d.art != ArtKnopf {
		return s
	}
	if _, err := os.Stat(filepath.Join(d.ordner, wunschDatei)); err == nil {
		s.Laeuft = true
	}
	if roh, err := os.ReadFile(filepath.Join(d.ablage, "stand.json")); err == nil {
		var e Ergebnis
		if json.Unmarshal(roh, &e) == nil {
			// Ein abgewürgter Versuch soll den Knopf nicht ewig sperren.
			e.Laeuft = e.Laeuft && time.Since(e.Zeit) < 20*time.Minute
			s.Letztes, s.Laeuft = &e, s.Laeuft || e.Laeuft
		}
	}
	return s
}

// Pruefe fragt jetzt nach der neuesten Version.
func (d *Dienst) Pruefe(ctx context.Context) error {
	v, err := neueste(ctx, d.client, d.quelle)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.versuch = time.Now()
	if err != nil {
		if ctx.Err() == nil {
			d.fehler = "GitHub antwortet nicht. Später sieht Zeronado noch einmal nach."
		}
		return err
	}
	d.fehler, d.m.Neueste, d.m.Geprueft = "", v, time.Now()
	return d.sichere()
}

func (d *Dienst) SetzeTaeglich(an bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.m.Aus = !an
	return d.sichere()
}

func (d *Dienst) sichere() error {
	roh, err := json.Marshal(d.m)
	if err != nil {
		return err
	}
	p := filepath.Join(d.ordner, merkDatei)
	if err := os.WriteFile(p+".neu", roh, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".neu", p)
}

// Starte bittet systemd um den Wechsel.
func (d *Dienst) Starte() error {
	s := d.Stand()
	switch {
	case s.Art != ArtKnopf:
		return errors.New("Hier geht das Update nicht per Knopf.")
	case s.Laeuft:
		return errors.New("Das Update läuft schon.")
	case !s.Neu:
		return errors.New("Es gibt keine neuere Version.")
	}
	return os.WriteFile(filepath.Join(d.ordner, wunschDatei), nil, 0o600)
}

// Laufe sieht einmal am Tag nach, kurz nach dem Start zum ersten Mal.
func (d *Dienst) Laufe(ctx context.Context) {
	t := time.NewTicker(2 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		d.mu.Lock()
		faellig := !d.m.Aus && time.Since(d.m.Geprueft) > 24*time.Hour && time.Since(d.versuch) > time.Hour
		d.mu.Unlock()
		if !faellig {
			continue
		}
		if err := d.Pruefe(ctx); err != nil && ctx.Err() == nil {
			log.Printf("Neue Version suchen: %v", err)
		}
	}
}

// neueste liest die Version aus der Weiterleitung von /releases/latest. Das
// braucht keinen Zugang und zählt nicht gegen die Grenze der GitHub-API.
func neueste(ctx context.Context, c *http.Client, quelle string) (string, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, quelle+"/releases/latest", nil)
	if err != nil {
		return "", err
	}
	a, err := c.Do(r)
	if err != nil {
		return "", err
	}
	defer a.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(a.Body, 1<<16))
	_, marke, da := strings.Cut(a.Header.Get("Location"), "/releases/tag/v")
	if !da || !versionForm.MatchString(marke) {
		return "", fmt.Errorf("unerwartete Antwort von %s: %s", r.URL, a.Status)
	}
	return marke, nil
}

var versionForm = regexp.MustCompile(`^(\d{1,5})\.(\d{1,5})\.(\d{1,5})$`)

// Neuer meldet, ob a eine höhere Version als b ist. Selbst gebaute Programme
// ohne Versionsnummer gelten nie als veraltet.
func Neuer(a, b string) bool {
	x, y := versionForm.FindStringSubmatch(a), versionForm.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}
