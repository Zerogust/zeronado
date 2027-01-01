package betrug

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Grenzen für eine Quelle neuer Domains.
const (
	maxBytes   = 200 << 20 // ausgepackt
	maxDomains = 8_000_000
	// maxAlter: Danach sagt eine Liste nichts mehr über „seit kurzem“ aus.
	maxAlter = 30 * 24 * time.Hour
	abstand  = 24 * time.Hour // zwischen zwei Abrufen
	nochmal  = time.Hour      // nach einem Fehler, solange gar nichts da ist
	maxDauer = 10 * time.Minute
)

// tafel hält Domains als 48-Bit-Hash: Die oberen 16 Bit wählen das Fach, die
// nächsten 32 stehen sortiert darin. Das kostet 4 Byte je Domain. Bei drei
// Millionen Einträgen trifft etwa eine von 90 Millionen Fragen zufällig.
type tafel struct {
	fach  []uint32 // 65537 Anfänge in werte
	werte []uint32
}

const faecher = 1 << 16

// streu ist FNV-1a mit abschließender Durchmischung. Der Wert steht auch auf
// der Platte und darf sich deshalb nicht ändern.
func streu(s string) uint64 {
	h := uint64(14695981039346656037)
	for i := range len(s) {
		h = (h ^ uint64(s[i])) * 1099511628211
	}
	h = (h ^ h>>33) * 0xff51afd7ed558ccd
	h = (h ^ h>>33) * 0xc4ceb9fe1a85ec53
	return h ^ h>>33
}

func (t *tafel) kennt(h uint64) bool {
	f := h >> 48
	_, da := slices.BinarySearch(t.werte[t.fach[f]:t.fach[f+1]], uint32(h>>16))
	return da
}

// baue ordnet n Hashes aus r in die Fächer. anzahl zählt sie je Fach. So
// bleibt der Bedarf bei der fertigen Größe, ein Sortierpuffer entfällt.
func baue(r io.Reader, n int, anzahl []uint32) (*tafel, error) {
	t := &tafel{fach: make([]uint32, faecher+1), werte: make([]uint32, n)}
	platz := make([]uint32, faecher)
	summe := uint32(0)
	for i, a := range anzahl {
		platz[i] = summe
		summe += a
	}
	var b [8]byte
	for range n {
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return nil, err
		}
		h := binary.LittleEndian.Uint64(b[:])
		t.werte[platz[h>>48]] = uint32(h >> 16)
		platz[h>>48]++
	}
	von, ziel := uint32(0), uint32(0)
	for i := range faecher {
		f := t.werte[von:platz[i]]
		von = platz[i]
		slices.Sort(f)
		t.fach[i] = ziel
		ziel += uint32(copy(t.werte[ziel:], slices.Compact(f)))
	}
	t.fach[faecher] = ziel
	t.werte = t.werte[:ziel]
	return t, nil
}

const kennung = "DNBNEU1\n"

func (t *tafel) schreibe(w io.Writer) error {
	p := crc32.NewIEEE()
	b := bufio.NewWriterSize(io.MultiWriter(w, p), 64<<10)
	_, _ = b.WriteString(kennung)
	for _, teil := range [][]uint32{{uint32(len(t.werte))}, t.fach, t.werte} {
		for _, v := range teil {
			_, _ = b.Write(binary.LittleEndian.AppendUint32(b.AvailableBuffer(), v))
		}
	}
	if err := b.Flush(); err != nil { // meldet auch frühere Fehler
		return err
	}
	return binary.Write(w, binary.LittleEndian, p.Sum32())
}

var errKaputt = errors.New("Datei ist beschädigt")

func liesTafel(datei string) (*tafel, error) {
	f, err := os.Open(datei)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil {
		return nil, err
	}
	p := crc32.NewIEEE()
	r := bufio.NewReaderSize(f, 64<<10)
	lies := func(ziel []uint32) error {
		var b [4]byte
		for i := range ziel {
			if _, err := io.ReadFull(r, b[:]); err != nil {
				return errKaputt
			}
			_, _ = p.Write(b[:])
			ziel[i] = binary.LittleEndian.Uint32(b[:])
		}
		return nil
	}
	k := make([]byte, len(kennung))
	if _, err := io.ReadFull(r, k); err != nil || string(k) != kennung {
		return nil, errKaputt
	}
	_, _ = p.Write(k)
	var n, summe [1]uint32
	if err := lies(n[:]); err != nil {
		return nil, err
	}
	// Erst die Größe vergleichen, dann Speicher holen.
	if n[0] > maxDomains || i.Size() != int64(len(kennung))+4*(int64(n[0])+faecher+3) {
		return nil, errKaputt
	}
	t := &tafel{fach: make([]uint32, faecher+1), werte: make([]uint32, n[0])}
	if err := errors.Join(lies(t.fach), lies(t.werte)); err != nil {
		return nil, err
	}
	soll := p.Sum32()
	if err := lies(summe[:]); err != nil || summe[0] != soll || !slices.IsSorted(t.fach) || t.fach[faecher] != n[0] {
		return nil, errKaputt
	}
	return t, nil
}

// quelle ist eine Adresse mit ihrem letzten guten Stand.
type quelle struct {
	adresse string
	tafel   *tafel // nil, solange nichts geladen ist
	stand
	fehler string
}

// stand liegt neben der Tafel auf der Platte.
type stand struct {
	ETag     string    `json:"etag"`
	Geladen  time.Time `json:"geladen"`
	Versucht time.Time `json:"versucht"`
}

// QuellenStand beschreibt eine Quelle für die Oberfläche.
type QuellenStand struct {
	Adresse string    `json:"adresse"`
	Domains int       `json:"domains"`
	Geladen time.Time `json:"geladen"`
	Fehler  string    `json:"fehler,omitempty"`
}

// neue verwaltet die Quellen neu registrierter Domains. Gelesen wird ohne
// Sperre, ein neuer Stand löst den alten in einem Zug ab.
type neue struct {
	ordner string
	client *http.Client
	jetzt  func() time.Time
	grenze int64 // Bytes je Quelle, ausgepackt

	laden   sync.Mutex // nur ein Abruf zur Zeit
	mu      sync.Mutex // schützt Änderungen an quellen
	quellen atomic.Pointer[[]quelle]
}

func neueQuellen(ordner string, client *http.Client) *neue {
	c := *client
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) >= 5 {
			return errors.New("unerlaubte Weiterleitung")
		}
		return nil
	}
	n := &neue{ordner: ordner, client: &c, jetzt: time.Now, grenze: maxBytes}
	n.quellen.Store(new([]quelle))
	return n
}

func (n *neue) kennt(z *zerlegt) bool {
	jetzt := n.jetzt()
	for _, q := range *n.quellen.Load() {
		if q.tafel == nil || jetzt.Sub(q.Geladen) > maxAlter {
			continue
		}
		// Manche Einträge nennen eine Unterdomain, weiter hinauf als bis zum
		// registrierten Namen geht es nicht.
		for i := 0; ; {
			if q.tafel.kennt(streu(z.ganz[i:])) {
				return true
			}
			if i >= len(z.davor) {
				break
			}
			i += strings.IndexByte(z.ganz[i:], '.') + 1
		}
	}
	return false
}

func (n *neue) datei(adresse, endung string) string {
	s := sha256.Sum256([]byte(adresse))
	return filepath.Join(n.ordner, "neu-"+hex.EncodeToString(s[:12])+endung)
}

// setze übernimmt die Adressen und liest, was von ihnen auf der Platte liegt.
func (n *neue) setze(adressen []string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	alt := *n.quellen.Load()
	liste := make([]quelle, 0, len(adressen))
	for _, a := range adressen {
		if i := slices.IndexFunc(alt, func(q quelle) bool { return q.adresse == a }); i >= 0 {
			liste = append(liste, alt[i])
			continue
		}
		q := quelle{adresse: a}
		if roh, err := os.ReadFile(n.datei(a, ".json")); err == nil {
			_ = json.Unmarshal(roh, &q.stand) // sonst wird neu geladen
		}
		t, err := liesTafel(n.datei(a, ".idx"))
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				log.Printf("Neue Domains: %v, wird neu geladen", err)
			}
			q.stand = stand{Versucht: q.Versucht}
		}
		q.tafel = t
		liste = append(liste, q)
	}
	n.quellen.Store(&liste)
}

func (n *neue) stand() []QuellenStand {
	aus := []QuellenStand{}
	for _, q := range *n.quellen.Load() {
		s := QuellenStand{Adresse: q.adresse, Geladen: q.Geladen, Fehler: q.fehler}
		if q.tafel != nil {
			s.Domains = len(q.tafel.werte)
		}
		aus = append(aus, s)
	}
	return aus
}

// erneuere lädt jede fällige Quelle. Bei Fehlern bleibt ihr letzter Stand.
func (n *neue) erneuere(ctx context.Context) error {
	n.laden.Lock()
	defer n.laden.Unlock()
	var fehler []error
	for _, q := range *n.quellen.Load() {
		warte := abstand
		if q.tafel == nil {
			warte = nochmal
		}
		jetzt := n.jetzt()
		if vor := jetzt.Sub(q.Versucht); vor >= 0 && vor < warte {
			continue
		}
		q.Versucht = jetzt
		err := n.hole(ctx, &q)
		q.fehler = ""
		if err != nil {
			err = fmt.Errorf("%s: %w", q.adresse, err)
			q.fehler = err.Error()
			fehler = append(fehler, err)
		}
		if roh, err := json.Marshal(q.stand); err == nil {
			if err := os.WriteFile(n.datei(q.adresse, ".json"), roh, 0o600); err != nil {
				fehler = append(fehler, err)
			}
		}
		n.ersetze(q)
	}
	return errors.Join(fehler...)
}

// ersetze tauscht eine Quelle aus, falls es sie noch gibt.
func (n *neue) ersetze(q quelle) {
	n.mu.Lock()
	defer n.mu.Unlock()
	liste := slices.Clone(*n.quellen.Load())
	for i := range liste {
		if liste[i].adresse == q.adresse {
			liste[i] = q
		}
	}
	n.quellen.Store(&liste)
}

// spiegel nennt Ausweichadressen einer Quelle, siehe auch listen.spiegel.
// HaGeZis Ablage bei GitHub ist seit dem 31.12.2026 nicht erreichbar. Die
// Adresse bleibt trotzdem die erste, denn sie steht so in den Einstellungen.
var spiegel = map[string][]string{
	NeuQuelle: {
		"https://gitlab.com/hagezi/mirror/-/raw/main/dns-blocklists/domains/nrd7.txt",
		"https://codeberg.org/hagezi/mirror2/raw/branch/main/dns-blocklists/domains/nrd7.txt",
	},
}

// hole lädt eine Quelle neu, notfalls von einem Spiegel.
func (n *neue) hole(ctx context.Context, q *quelle) error {
	ctx, ende := context.WithTimeout(ctx, maxDauer)
	defer ende()
	var fehler []error
	for _, ort := range append([]string{q.adresse}, spiegel[q.adresse]...) {
		err := n.holeVon(ctx, q, ort)
		if err == nil {
			return nil
		}
		fehler = append(fehler, err)
	}
	return errors.Join(fehler...)
}

func (n *neue) holeVon(ctx context.Context, q *quelle, ort string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ort, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "zeronado")
	if q.tafel != nil && q.ETag != "" {
		req.Header.Set("If-None-Match", q.ETag)
	}
	a, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer a.Body.Close()
	if a.StatusCode == http.StatusNotModified && q.tafel != nil {
		return nil
	}
	if a.StatusCode != http.StatusOK {
		return fmt.Errorf("Server antwortet mit %s", a.Status)
	}
	t, err := n.lies(a.Body)
	if err != nil {
		return err
	}
	if q.tafel != nil && len(t.werte) < len(q.tafel.werte)/10 {
		return fmt.Errorf("nur noch %d statt %d Domains", len(t.werte), len(q.tafel.werte))
	}
	if err := n.sichere(n.datei(q.adresse, ".idx"), t); err != nil {
		return err
	}
	q.tafel, q.ETag, q.Geladen = t, a.Header.Get("ETag"), q.Versucht
	return nil
}

// lies nimmt eine Domainliste als Strom entgegen. Die Hashes gehen erst in
// eine Zwischendatei, denn ihre Zahl steht vorher nicht fest.
func (n *neue) lies(r io.Reader) (*tafel, error) {
	f, err := os.CreateTemp(n.ordner, "neu-*.tmp")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	w := bufio.NewWriterSize(f, 64<<10)
	grenze := &io.LimitedReader{R: r, N: n.grenze + 1}
	s := bufio.NewScanner(grenze)
	s.Buffer(make([]byte, 4<<10), 4<<10)
	anzahl := make([]uint32, faecher)
	gut, schlecht, soll := 0, 0, -1
	for s.Scan() {
		z := strings.TrimSpace(s.Text())
		if z == "" {
			continue
		}
		if z[0] == '#' || z[0] == '!' {
			// HaGeZi nennt die Zahl der Einträge, das verrät gekürzte Dateien.
			if _, zahl, ok := strings.Cut(z, "Number of entries:"); ok {
				if v, err := strconv.Atoi(strings.TrimSpace(zahl)); err == nil {
					soll = v
				}
			}
			continue
		}
		z = strings.ToLower(z)
		if !brauchbar(z) {
			schlecht++
			continue
		}
		if gut++; gut > maxDomains {
			return nil, fmt.Errorf("mehr als %d Domains", maxDomains)
		}
		h := streu(z)
		anzahl[h>>48]++
		if _, err := w.Write(binary.LittleEndian.AppendUint64(w.AvailableBuffer(), h)); err != nil {
			return nil, err
		}
	}
	switch {
	case s.Err() != nil:
		return nil, s.Err()
	case grenze.N <= 0:
		return nil, fmt.Errorf("größer als %d MB", n.grenze>>20)
	case gut == 0 || schlecht > gut/100+10:
		return nil, fmt.Errorf("sieht nicht wie eine Domainliste aus (%d Domains, %d unbekannte Zeilen)", gut, schlecht)
	case gut+schlecht < soll:
		return nil, fmt.Errorf("unvollständig, %d von %d Domains", gut, soll)
	}
	if err := w.Flush(); err != nil {
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return baue(bufio.NewReaderSize(f, 64<<10), gut, anzahl)
}

func brauchbar(d string) bool {
	if len(d) > 253 || strings.IndexByte(d, '.') < 1 || d[len(d)-1] == '.' {
		return false
	}
	for i := range len(d) {
		if c := d[i]; (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '.' && c != '_' {
			return false
		}
	}
	return true
}

func (n *neue) sichere(ziel string, t *tafel) error {
	f, err := os.CreateTemp(n.ordner, "neu-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := errors.Join(t.schreibe(f), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), ziel)
}

func pruefeAdresse(a string) error {
	u, err := url.Parse(a)
	if err != nil {
		return err
	}
	if u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return fmt.Errorf("%q ist keine https-Adresse", a)
	}
	return nil
}
