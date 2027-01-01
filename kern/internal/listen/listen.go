// Package listen lädt Blocklisten und den Dienste-Katalog und macht sie
// schnell durchsuchbar.
package listen

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"math/bits"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dnsblocker/internal/einstellungen"
)

// maxGroesse begrenzt, was eine einzelne Quelle schicken darf.
const maxGroesse = 200 << 20

// Index hält alle Listen gemeinsam. Je Domain steht ein Bitfeld bereit, in
// dem Bit i für die Liste i steht. Gespeichert wird nur ein 64-Bit-Hash des
// Namens, das spart bei Millionen Einträgen den größten Teil des Speichers.
type Index struct {
	seed      maphash.Seed
	mitUnter  map[uint64]uint32
	exakt     map[uint64]uint32
	ausnahmen map[uint64]uint32
	Anzahl    []int
	Ausgel    []int
}

func NeuerIndex(listen int) *Index {
	return &Index{seed: maphash.MakeSeed(), mitUnter: map[uint64]uint32{}, exakt: map[uint64]uint32{}, ausnahmen: map[uint64]uint32{}, Anzahl: make([]int, listen), Ausgel: make([]int, listen)}
}

// Treffer liefert das Bitfeld aller Listen, die name blockieren.
func (x *Index) Treffer(name string) uint32 {
	h := maphash.String(x.seed, name)
	block, aus := x.exakt[h]|x.mitUnter[h], x.ausnahmen[h]
	for rest := name; ; {
		i := strings.IndexByte(rest, '.')
		if i < 0 {
			return block &^ aus
		}
		rest = rest[i+1:]
		h = maphash.String(x.seed, rest)
		block |= x.mitUnter[h]
		aus |= x.ausnahmen[h]
	}
}

// Nur zählt je Liste die Domains, die auf keiner anderen stehen.
func (x *Index) Nur() []int {
	aus := make([]int, len(x.Anzahl))
	for _, m := range []map[uint64]uint32{x.mitUnter, x.exakt} {
		for _, b := range m {
			if b&(b-1) == 0 && b != 0 {
				aus[bits.TrailingZeros32(b)]++
			}
		}
	}
	return aus
}

// Suche nennt die Namen, die eine Quelle sperren würde, ohne die Quelle im
// Speicher zu halten.
func Suche(r io.Reader, namen []string) (map[string]bool, error) {
	unter, genau := map[string][]string{}, map[string]bool{}
	for _, n := range namen {
		genau[n] = true
		for rest := n; strings.Contains(rest, "."); _, rest, _ = strings.Cut(rest, ".") {
			unter[rest] = append(unter[rest], n)
		}
	}
	aus, frei := map[string]bool{}, map[string]bool{}
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64<<10), 1<<20)
	for s.Scan() {
		d, a := zeile(s.Text())
		switch a {
		case exakt:
			if genau[d] {
				aus[d] = true
			}
		case mitUnter, ausnahme:
			for _, n := range unter[d] {
				if a == ausnahme {
					frei[n] = true
				} else {
					aus[n] = true
				}
			}
		}
	}
	for n := range frei {
		delete(aus, n)
	}
	return aus, s.Err()
}

func domain(s string) string { return einstellungen.Domain(s) }

type art uint8

const (
	nichts art = iota
	mitUnter
	exakt
	ausnahme
	unbekannt
)

// zeile versteht Hosts-Dateien, einfache Domainlisten und die DNS-tauglichen
// AdGuard-Regeln. Alles andere wird gezählt und ausgelassen, nie geraten.
func zeile(z string) (string, art) {
	z = strings.TrimSpace(z)
	if z == "" || z[0] == '#' || z[0] == '!' || z[0] == '[' {
		return "", nichts
	}
	if strings.HasPrefix(z, "||") || strings.HasPrefix(z, "@@||") || z[0] == '|' {
		a := mitUnter
		if strings.HasPrefix(z, "@@") {
			z, a = z[2:], ausnahme
		}
		if strings.HasPrefix(z, "||") {
			z = z[2:]
		} else {
			z, a = z[1:], exakt
		}
		z, zusatz, _ := strings.Cut(z, "$")
		if istIP(strings.TrimSuffix(z, "^")) {
			return "", nichts
		}
		if zusatz != "" && zusatz != "important" {
			return "", unbekannt
		}
		// Ein Stern am Anfang hieße "nur Unterdomains", das kennt der Index nicht.
		d := einstellungen.Domain(strings.TrimSuffix(z, "^"))
		if d == "" || strings.Contains(z, "*") {
			return "", unbekannt
		}
		return d, a
	}
	if i := strings.IndexByte(z, '#'); i > 0 {
		z = z[:i]
	}
	t := strings.Fields(z)
	switch {
	case len(t) == 1:
		if istIP(t[0]) {
			return "", nichts
		}
		if d := einstellungen.Domain(t[0]); d != "" {
			return d, mitUnter
		}
	case len(t) == 2 && (t[0] == "0.0.0.0" || t[0] == "127.0.0.1" || t[0] == "::" || t[0] == "::1"):
		if d := einstellungen.Domain(t[1]); d != "" {
			return d, exakt
		}
		return "", nichts // localhost und ähnliche Zeilen am Dateianfang
	}
	return "", unbekannt
}

// istIP erkennt Sperren für reine IP-Adressen. Über DNS sind sie wirkungslos,
// machen eine Liste wie URLhaus aber nicht ungültig.
func istIP(s string) bool {
	_, err := netip.ParseAddr(s)
	return err == nil
}

// Lies fügt eine Quelle als Liste nr hinzu.
func (x *Index) Lies(nr int, r io.Reader) error {
	bit := uint32(1) << nr
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64<<10), 1<<20)
	for s.Scan() {
		d, a := zeile(s.Text())
		var ziel map[uint64]uint32
		switch a {
		case nichts:
			continue
		case unbekannt:
			x.Ausgel[nr]++
			continue
		case mitUnter:
			ziel = x.mitUnter
		case exakt:
			ziel = x.exakt
		case ausnahme:
			ziel = x.ausnahmen
		}
		h := maphash.String(x.seed, d)
		if ziel[h]&bit == 0 {
			ziel[h] |= bit
			if a != ausnahme {
				x.Anzahl[nr]++
			}
		}
	}
	return s.Err()
}

// Lager legt geladene Quellen auf der Platte ab, damit der Schutz auch nach
// einem Neustart ohne Internet sofort gilt.
type Lager struct {
	Ordner  string
	Clients []*http.Client
}

func (l *Lager) pfad(adresse string) string {
	s := sha256.Sum256([]byte(adresse))
	return filepath.Join(l.Ordner, hex.EncodeToString(s[:12])+".txt")
}

// Alter ist die Zeit seit dem letzten Laden, ok ist falsch, wenn nichts da ist.
func (l *Lager) Alter(adresse string) (alter time.Duration, ok bool) {
	i, err := os.Stat(l.pfad(adresse))
	if err != nil {
		return 0, false
	}
	return time.Since(i.ModTime()), true
}

func (l *Lager) Oeffne(adresse string) (*os.File, error) { return os.Open(l.pfad(adresse)) }

// spiegel nennt die offiziellen Ausweichadressen einer Quelle. HaGeZis Ablage
// bei GitHub war am 31.12.2026 nicht erreichbar, seine Anleitung nennt GitLab
// und Codeberg als vollständige Spiegel.
var spiegel = []struct {
	von  string
	nach []string
}{
	{"https://raw.githubusercontent.com/hagezi/dns-blocklists/main/", []string{
		"https://gitlab.com/hagezi/mirror/-/raw/main/dns-blocklists/",
		"https://codeberg.org/hagezi/mirror2/raw/branch/main/dns-blocklists/",
	}},
}

// Hole lädt eine Quelle neu, notfalls von einem Spiegel. Die alte Fassung
// bleibt, bis die neue vollständig da ist und pruefe sie angenommen hat.
func (l *Lager) Hole(ctx context.Context, adresse string, pruefe func(io.Reader) error) error {
	orte := []string{adresse}
	for _, s := range spiegel {
		if datei, da := strings.CutPrefix(adresse, s.von); da {
			for _, n := range s.nach {
				orte = append(orte, n+datei)
			}
		}
	}
	var fehler []error
	for _, ort := range orte {
		for _, c := range l.Clients {
			err := l.hole(ctx, c, ort, l.pfad(adresse), pruefe)
			if err == nil {
				return nil
			}
			fehler = append(fehler, err)
		}
	}
	return errors.Join(fehler...)
}

func (l *Lager) hole(ctx context.Context, c *http.Client, adresse, ziel string, pruefe func(io.Reader) error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, adresse, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "zeronado")
	antwort, err := c.Do(req)
	if err != nil {
		return err
	}
	defer antwort.Body.Close()
	if antwort.StatusCode != http.StatusOK {
		return fmt.Errorf("%s antwortet mit %s", adresse, antwort.Status)
	}
	f, err := os.CreateTemp(l.Ordner, "neu-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(antwort.Body, maxGroesse+1))
	if err != nil {
		return err
	}
	if n > maxGroesse {
		return fmt.Errorf("%s ist größer als %d MB", adresse, maxGroesse>>20)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := pruefe(f); err != nil {
		return fmt.Errorf("%s: %w", adresse, err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), ziel)
}

// PruefeListe weist leere Dateien und Fehlerseiten ab.
func PruefeListe(r io.Reader) error {
	x := NeuerIndex(1)
	if err := x.Lies(0, r); err != nil {
		return err
	}
	if x.Anzahl[0] == 0 || x.Ausgel[0] > x.Anzahl[0] {
		return fmt.Errorf("sieht nicht wie eine Blockliste aus (%d Domains, %d unbekannte Zeilen)", x.Anzahl[0], x.Ausgel[0])
	}
	return nil
}

// PruefeHersteller weist alles ab, was nicht nach MAC-Präfixen aussieht.
func PruefeHersteller(r io.Reader) error {
	n := 0
	LiesHersteller(r, func(string, string) { n++ })
	if n < 1000 {
		return errors.New("die Herstellerliste ist unvollständig")
	}
	return nil
}

// LiesHersteller meldet jedes Präfix (Hexziffern ohne Trennzeichen) mit Namen.
func LiesHersteller(r io.Reader, f func(praefix, name string)) {
	s := bufio.NewScanner(r)
	for s.Scan() {
		t := strings.Split(s.Text(), "\t")
		if len(t) < 3 || strings.HasPrefix(t[0], "#") {
			continue
		}
		p, laenge, _ := strings.Cut(strings.TrimSpace(t[0]), "/")
		p = strings.ToLower(strings.ReplaceAll(p, ":", ""))
		n := map[string]int{"": 6, "28": 7, "36": 9}[laenge]
		if n > 0 && len(p) >= n {
			f(p[:n], strings.TrimSpace(t[2]))
		}
	}
}

// PruefeZusatz weist einen unlesbaren Zusatzkatalog ab.
func PruefeZusatz(r io.Reader) error { return leereKategorien().LiesZusatz(r) }

// PruefeKategorien weist einen unlesbaren Katalog ab.
func PruefeKategorien(r io.Reader) error {
	_, err := LiesKategorien(r)
	return err
}
