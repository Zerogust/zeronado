package sicherung

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dnsblocker/internal/sicherung/vorgaben"
)

type pruefling struct {
	*Dienst
	t      *testing.T
	daten  string
	e      vorgaben.Einstellungen
	inhalt string
	uhr    time.Time
	meldet []string
}

func neu(t *testing.T) *pruefling {
	t.Helper()
	p := &pruefling{t: t, daten: t.TempDir(), e: vorgaben.Vorgabe(), inhalt: `{"a":1}`, uhr: time.Date(2026, 12, 31, 12, 0, 0, 0, time.Local)}
	p.e.Ordner = t.TempDir()
	p.starte()
	return p
}

func (p *pruefling) starte() {
	p.t.Helper()
	d, err := Oeffne(p.daten, func() *vorgaben.Einstellungen { return &p.e }, func() ([]byte, error) { return []byte(p.inhalt), nil })
	if err != nil {
		p.t.Fatal(err)
	}
	d.Uhr = func() time.Time { return p.uhr }
	d.Zustand = func(g bool, _ string) { p.meldet = append(p.meldet, fmt.Sprint(g)) }
	p.Dienst = d
}

func (p *pruefling) sichereJetzt() {
	p.t.Helper()
	p.uhr = p.uhr.Add(time.Minute)
	if err := p.Jetzt(p.t.Context()); err != nil {
		p.t.Fatal(err)
	}
}

func (p *pruefling) will(fehler string) {
	p.t.Helper()
	if err := p.Jetzt(p.t.Context()); err == nil || !strings.Contains(err.Error(), fehler) {
		p.t.Fatalf("Fehler %v statt %q", err, fehler)
	}
}

func (p *pruefling) dateien() []string {
	p.t.Helper()
	l, err := os.ReadDir(p.e.Ordner)
	if err != nil {
		p.t.Fatal(err)
	}
	var aus []string
	for _, e := range l {
		aus = append(aus, e.Name())
	}
	return aus
}

func (p *pruefling) zahl(n int) {
	p.t.Helper()
	if l := p.dateien(); len(l) != n {
		p.t.Fatalf("%d Dateien statt %d: %v", len(l), n, l)
	}
}

func TestNurBeiAenderung(t *testing.T) {
	t.Parallel()
	p := neu(t)
	p.sichereJetzt()
	p.sichereJetzt()
	p.zahl(1)
	roh, _ := os.ReadFile(filepath.Join(p.e.Ordner, p.Stand().Datei))
	if string(roh) != p.inhalt {
		t.Fatalf("Inhalt %q", roh)
	}
	p.starte() // merkt sich das über einen Neustart
	p.sichereJetzt()
	p.zahl(1)
	p.inhalt = `{"a":2}`
	p.sichereJetzt()
	p.zahl(2)
	// Beschädigt oder gelöscht: neu schreiben, auch ohne Änderung.
	if err := os.WriteFile(filepath.Join(p.e.Ordner, p.Stand().Datei), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.sichereJetzt()
	p.zahl(3)
	for _, n := range p.dateien() {
		_ = os.Remove(filepath.Join(p.e.Ordner, n))
	}
	p.sichereJetzt()
	p.zahl(1)
	// Unter Linux kommt der Hinweis auf dieselbe Platte dazu.
	if h := p.Stand().Hinweise; len(h) == 0 || !strings.Contains(h[len(h)-1], "früheren") {
		t.Fatalf("Hinweise %v", h)
	}
}

func TestLoeschtNurEigenes(t *testing.T) {
	t.Parallel()
	p := neu(t)
	p.e.Behalten = 2
	k := "dnsblocker-" + p.s.Kennung + "-"
	fremd := []string{
		"dnsblocker-00000000-20200101-000000.json", "dnsblocker-2020-01-01.json", "urlaub.jpg",
		k + "20200101-000000.json.bak", k + "20200101-000000.txt", "x" + k + "20200101-000000.json", k + "2020.json",
	}
	eigen := []string{k + "20200101-000000.json", k + "20200102-000000.dnssicherung", k + "20200103-000000.json.teil", k + "test", k + "test.teil"}
	for _, n := range append(slices.Clone(fremd), eigen...) {
		if err := os.WriteFile(filepath.Join(p.e.Ordner, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Ein Ordner mit passendem Namen bleibt auch.
	ordner := k + "20190101-000000.json"
	if err := os.Mkdir(filepath.Join(p.e.Ordner, ordner), 0o700); err != nil {
		t.Fatal(err)
	}
	p.sichereJetzt()
	soll := append(slices.Clone(fremd), ordner, eigen[1], p.Stand().Datei)
	slices.Sort(soll)
	if ist := p.dateien(); !slices.Equal(ist, soll) {
		t.Fatalf("übrig:\n%v\nstatt\n%v", ist, soll)
	}
	// Steht die Uhr falsch, ist der neue Stand dem Namen nach der älteste.
	p.uhr, p.inhalt, p.e.Behalten = time.Date(1970, 1, 1, 0, 0, 0, 0, time.Local), `{"a":3}`, 1
	p.sichereJetzt()
	if n := p.Stand().Datei; !strings.Contains(n, "-1970") || !slices.Contains(p.dateien(), n) {
		t.Fatalf("neuer Stand %s fehlt", n)
	}
	p.zahl(len(fremd) + 2)
}

func TestVerschluesselt(t *testing.T) {
	t.Parallel()
	p := neu(t)
	p.e.Verschluesselt = true
	p.will("kein Kennwort")
	p.zahl(0) // auf keinen Fall offen ablegen
	if err := p.SetzeGeheimnis(vorgaben.Kennwort, "zu kurz"); err == nil {
		t.Fatal("kurzes Kennwort angenommen")
	}
	setze := func(k string) {
		t.Helper()
		if err := p.SetzeGeheimnis(vorgaben.Kennwort, k); err != nil {
			t.Fatal(err)
		}
	}
	setze("richtig geheim ü")
	p.sichereJetzt()
	p.sichereJetzt()
	p.zahl(1)
	datei := filepath.Join(p.e.Ordner, p.Stand().Datei)
	roh, err := os.ReadFile(datei)
	if err != nil || !Verschluesselt(roh) || bytes.Contains(roh, []byte(p.inhalt)) || filepath.Ext(datei) != endungZu {
		t.Fatalf("%v: %q", err, roh)
	}
	if aus, err := Entschluessle(roh, "richtig geheim ü"); err != nil || string(aus) != p.inhalt {
		t.Fatalf("%q, %v", aus, err)
	}
	kaputt := bytes.Clone(roh)
	kaputt[len(kaputt)-1] ^= 1
	salz := bytes.Clone(roh)
	salz[len(kopf)] ^= 1
	for name, x := range map[string][]byte{"verändert": kaputt, "Salz": salz, "kurz": roh[:len(kopf)+salzLaenge+3], "nur Kopf": []byte(kopf), "offen": []byte(p.inhalt), "leer": nil} {
		if _, err := Entschluessle(x, "richtig geheim ü"); err == nil {
			t.Errorf("%s: kein Fehler", name)
		}
	}
	if _, err := Entschluessle(roh, "falsches Kennwort"); err == nil {
		t.Error("falsches Kennwort angenommen")
	}
	setze("ein anderes Kennwort")
	p.sichereJetzt()
	p.zahl(2)
	p.e.Verschluesselt = false
	p.sichereJetzt()
	p.zahl(3)
}

// dav ist ein kleiner WebDAV-Server.
type dav struct {
	*httptest.Server
	mu       sync.Mutex
	m        map[string][]byte
	anfragen atomic.Int32
	verdirb  bool
	status   int
}

func neuesDAV(t *testing.T, tls bool) *dav {
	d := &dav{m: map[string][]byte{}}
	d.Server = httptest.NewUnstartedServer(http.HandlerFunc(d.bediene))
	d.Config.ErrorLog = nil
	if tls {
		d.StartTLS()
	} else {
		d.Start()
	}
	t.Cleanup(d.Close)
	return d
}

func (d *dav) bediene(w http.ResponseWriter, r *http.Request) {
	d.anfragen.Add(1)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.status != 0 {
		w.Header().Set("Location", "/woanders")
		w.WriteHeader(d.status)
		return
	}
	if b, k, _ := r.BasicAuth(); b != "kim" || k != "p:w ä" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	name, ok := strings.CutPrefix(r.URL.Path, "/dav/Meine Sicherung/")
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	switch r.Method {
	case "PROPFIND":
		if r.Header.Get("Depth") != "1" || name != "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"><d:response><d:href>/dav/Meine%20Sicherung/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop></d:propstat></d:response>`)
		for n, x := range d.m {
			art := ""
			if x == nil {
				art = "<d:collection/>"
			}
			fmt.Fprintf(w, `<d:response><d:href>/dav/Meine%%20Sicherung/%s</d:href><d:propstat><d:prop><d:resourcetype>%s</d:resourcetype></d:prop></d:propstat></d:response>`, url.PathEscape(n), art)
		}
		_, _ = io.WriteString(w, `</d:multistatus>`)
	case http.MethodPut:
		roh, _ := io.ReadAll(r.Body)
		if d.verdirb {
			roh = roh[:len(roh)/2]
		}
		d.m[name] = roh
		w.WriteHeader(http.StatusCreated)
	case http.MethodGet:
		roh, da := d.m[name]
		if !da {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(roh)
	case http.MethodDelete:
		delete(d.m, name)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (d *dav) namen() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var aus []string
	for n := range d.m {
		aus = append(aus, n)
	}
	slices.Sort(aus)
	return aus
}

func (p *pruefling) nimm(s *dav) {
	p.t.Helper()
	p.e.Ziel = vorgaben.WebDAV
	p.e.WebDAV = vorgaben.WebDAVWeg{Adresse: s.URL + "/dav/Meine%20Sicherung", Benutzer: "kim"}
	if err := p.SetzeGeheimnis(vorgaben.WebDAV, "p:w ä"); err != nil {
		p.t.Fatal(err)
	}
}

func TestWebDAV(t *testing.T) {
	t.Parallel()
	p, s := neu(t), neuesDAV(t, true)
	p.nimm(s)
	p.will("Zertifikat")
	p.wurzeln = s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	if err := p.Teste(t.Context()); err != nil || len(s.namen()) != 0 {
		t.Fatalf("%v, übrig %v", err, s.namen())
	}
	p.e.Behalten = 2
	k := "dnsblocker-" + p.s.Kennung + "-"
	s.mu.Lock()
	s.m["brief.txt"], s.m[k+"20200101-000000.json"], s.m[k+"20200102-000000.json"], s.m[k+"20190101-000000.json"] = []byte("x"), []byte("x"), []byte("x"), nil
	s.mu.Unlock()
	p.sichereJetzt()
	p.sichereJetzt()
	if l, soll := s.namen(), []string{"brief.txt", k + "20190101-000000.json", k + "20200102-000000.json", p.Stand().Datei}; !slices.Equal(l, soll) {
		t.Fatalf("%v statt %v", l, soll)
	}
	if h := p.Stand().Hinweise; len(h) != 0 {
		t.Fatalf("Hinweise %v", h)
	}

	// Kommt weniger an, bleibt nichts Halbes liegen und nichts wird gelöscht.
	vorher := s.namen()
	p.inhalt, s.verdirb = `{"a":2}`, true
	p.will("nicht unverändert")
	if l := s.namen(); !slices.Equal(l, vorher) {
		t.Fatalf("%v statt %v", l, vorher)
	}
	s.verdirb = false
	for status, text := range map[int]string{302: "leitet weiter", 401: "Passwort", 403: "erlaubt", 404: "gibt es", 405: "kein WebDAV", 503: "gestört", 507: "Platz"} {
		s.status = status
		n := s.anfragen.Load()
		p.will(text)
		if s.anfragen.Load() != n+1 {
			t.Errorf("%d: %d Anfragen", status, s.anfragen.Load()-n)
		}
	}
}

func TestPasswortBleibtBeimServer(t *testing.T) {
	t.Parallel()
	p, a, b := neu(t), neuesDAV(t, false), neuesDAV(t, false)
	p.nimm(a)
	p.sichereJetzt()
	if h := p.Stand().Hinweise; len(h) != 1 || !strings.Contains(h[0], "mitlesen") {
		t.Fatalf("Hinweise %v", h)
	}
	p.e.WebDAV.Adresse = b.URL + "/dav/Meine%20Sicherung/"
	p.will("neu ein")
	if b.anfragen.Load() != 0 || p.Stand().Passwort {
		t.Fatal("Passwort gilt für eine fremde Adresse")
	}
	roh, _ := json.Marshal(p.Stand())
	if strings.Contains(string(roh), "p:w") {
		t.Fatalf("Passwort im Stand: %s", roh)
	}
	f, err := os.Stat(filepath.Join(p.daten, "sicherung-geheim.json"))
	if err != nil || runtime.GOOS != "windows" && f.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", f, err)
	}
}

func TestOhneTLSNurImHeimnetz(t *testing.T) {
	t.Parallel()
	u, _ := url.Parse("http://192.0.2.1/dav/") // wird vor dem Verbinden abgelehnt
	if _, err := neuesWebDAV(u, "", "", nil).liste(t.Context()); err == nil || !strings.Contains(err.Error(), "Heimnetz") {
		t.Fatal(err)
	}
}

func TestLaufwerkFehlt(t *testing.T) {
	t.Parallel()
	p := neu(t)
	gleich := false
	p.platte = func(_, _ os.FileInfo) bool { return gleich }
	p.sichereJetzt()
	gleich = true
	p.starte()
	p.platte = func(_, _ os.FileInfo) bool { return gleich }
	p.inhalt = `{"a":2}`
	p.will("nicht eingehängt")
	p.zahl(1)
	p.e.Ordner = t.TempDir()
	p.sichereJetzt()
	if h := p.Stand().Hinweise; len(h) != 1 || !strings.Contains(h[0], "derselben Platte") {
		t.Fatalf("Hinweise %v", h)
	}
	p.e.Ordner = filepath.Join(p.e.Ordner, "fehlt")
	p.will("gibt es nicht")
}

func TestPlan(t *testing.T) {
	t.Parallel()
	p := neu(t)
	ctx := t.Context()
	um := func(tag, h, m int) {
		p.uhr = time.Date(2027, 1, tag, h, m, 0, 0, time.Local)
		p.arbeite(ctx)
	}
	um(1, 12, 0)
	p.zahl(0)
	p.e.An = true
	um(1, 12, 1) // eben erst eingeschaltet
	um(2, 3, 29)
	p.zahl(0)
	um(2, 3, 30)
	p.zahl(1)
	p.inhalt = `{"a":2}`
	um(2, 23, 0)
	p.zahl(1)
	p.starte() // war aus, holt nach
	um(5, 9, 0)
	p.zahl(2)
	if n := p.Stand().Naechste; !n.Equal(time.Date(2027, 1, 6, 3, 30, 0, 0, time.Local)) {
		t.Fatal(n)
	}
	p.meldet = nil
	gut := p.e.Ordner
	p.e.Ordner = filepath.Join(gut, "fehlt")
	um(6, 3, 30)
	um(6, 3, 35)
	if len(p.meldet) != 0 || p.Stand().Fehler == "" {
		t.Fatalf("%v %+v", p.meldet, p.Stand())
	}
	um(6, 3, 40)
	um(6, 4, 40)
	um(6, 7, 40)
	um(6, 20, 0) // für heute aufgegeben
	if !slices.Equal(p.meldet, []string{"true", "true", "true"}) {
		t.Fatal(p.meldet)
	}
	p.e.Ordner = gut
	um(7, 3, 30)
	p.e.An = false
	um(7, 4, 0)
	um(9, 4, 0)
	if !slices.Equal(p.meldet, []string{"true", "true", "true", "false", "false"}) || !p.Stand().Naechste.IsZero() {
		t.Fatal(p.meldet)
	}
	// Eine zu weit vorgestellte Uhr darf später nichts aufhalten.
	p.e.An = true
	p.uhr = time.Date(2040, 1, 1, 0, 0, 0, 0, time.Local)
	p.arbeite(ctx)
	p.inhalt = `{"a":3}`
	um(10, 12, 0)
	um(11, 3, 30)
	if !strings.Contains(p.Stand().Datei, "-20270111-") {
		t.Fatal(p.Stand().Datei)
	}
}

func TestHaengt(t *testing.T) {
	t.Parallel()
	p := neu(t)
	weiter := make(chan struct{})
	p.Dienst.inhalt = func() ([]byte, error) { <-weiter; return []byte("{}"), nil }
	p.grenze = 30 * time.Millisecond
	p.will("reagiert nicht")
	if !p.Stand().Laeuft {
		t.Fatal("gilt schon als fertig")
	}
	p.will("läuft noch")
	close(weiter)
	p.belegt <- struct{}{} // wartet, bis der alte Lauf fertig ist
	<-p.belegt
	p.grenze = time.Minute
	p.sichereJetzt()

	ctx, stopp := context.WithCancel(t.Context())
	stopp()
	if err := p.Jetzt(ctx); err != nil && !errors.Is(err, context.Canceled) || p.Stand().Fehler != "" {
		t.Fatalf("%v %+v", err, p.Stand())
	}
}

func TestBeschaedigteDatei(t *testing.T) {
	t.Parallel()
	p := neu(t)
	for _, n := range []string{"sicherung.json", "sicherung-geheim.json"} {
		for _, x := range []string{"{", "null", `{"kennung":"../../x"}`} {
			if err := os.WriteFile(filepath.Join(p.daten, n), []byte(x), 0o600); err != nil {
				t.Fatal(err)
			}
			p.starte()
			if !kennung.MatchString(p.s.Kennung) {
				t.Fatalf("Kennung %q", p.s.Kennung)
			}
			if err := p.SetzeGeheimnis(vorgaben.Kennwort, "lang genug ist es"); err != nil {
				t.Fatal(err)
			}
		}
	}
	p.sichereJetzt()
}
