package betrug

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// server liefert, was antwort gerade tut, und zählt die Abrufe.
type server struct {
	*httptest.Server
	antwort atomic.Pointer[http.HandlerFunc]
	abrufe  atomic.Int32
}

func neuerServer(t *testing.T) *server {
	s := &server{}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.abrufe.Add(1)
		if a := r.UserAgent(); a != "zeronado" {
			t.Errorf("User-Agent %q", a)
		}
		(*s.antwort.Load())(w, r)
	}))
	s.Config.ErrorLog = nil
	t.Cleanup(s.Close)
	return s
}

func (s *server) sage(f http.HandlerFunc) { s.antwort.Store(&f) }

func (s *server) liste(etag string, zeilen ...string) {
	s.sage(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		fmt.Fprintln(w, strings.Join(zeilen, "\n"))
	})
}

type uhr struct{ t atomic.Int64 }

func (u *uhr) jetzt() time.Time    { return time.Unix(u.t.Load(), 0) }
func (u *uhr) vor(d time.Duration) { u.t.Add(int64(d / time.Second)) }

func neuerTest(t *testing.T) (*Schutz, *server, *uhr, Einstellungen) {
	s := neuerServer(t)
	u := &uhr{}
	u.t.Store(1_800_000_000)
	x, err := NeuerSchutz(t.TempDir(), s.Client())
	if err != nil {
		t.Fatal(err)
	}
	x.neue.jetzt = u.jetzt
	e := Vorgabe()
	e.NeuAdressen = []string{s.URL + "/neu.txt"}
	if err := x.Setze(e); err != nil {
		t.Fatal(err)
	}
	return x, s, u, e
}

func erneuere(t *testing.T, x *Schutz) {
	t.Helper()
	if err := x.Erneuere(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestStufen(t *testing.T) {
	t.Parallel()
	x, s, _, e := neuerTest(t)
	s.liste(`"1"`, "# Kopf", "harmlos-neu.de", "paypal-hilfe-login.com", "tief.beispiel.co.uk")
	erneuere(t, x)
	stufe := func(d string) string {
		b, ok := x.Pruefe(d)
		if !ok {
			return "frei"
		}
		if b.Text == "" {
			t.Errorf("%s ohne Text", d)
		}
		return b.Stufe
	}
	for _, f := range []struct{ aehnlich, neu, harmlos, beides, nurAehnlich, deutlich string }{
		{Sperren, NurMit, "frei", StufeBlockieren, StufeHinweis, StufeBlockieren},
		{Sperren, NeuImmer, StufeBlockieren, StufeBlockieren, StufeHinweis, StufeBlockieren},
		{Sperren, Aus, "frei", StufeHinweis, StufeHinweis, StufeBlockieren},
		{Hinweis, NurMit, "frei", StufeBlockieren, StufeHinweis, StufeHinweis},
		{Aus, NurMit, "frei", StufeBlockieren, "frei", "frei"},
		{Aus, Aus, "frei", "frei", "frei", "frei"},
	} {
		e.Aehnlich, e.Neu = f.aehnlich, f.neu
		if err := x.Setze(e); err != nil {
			t.Fatal(err)
		}
		ist := [4]string{stufe("www.harmlos-neu.de"), stufe("paypal-hilfe-login.com"), stufe("klarna-login.com"), stufe("klarna-login.top")}
		if ist != [4]string{f.harmlos, f.beides, f.nurAehnlich, f.deutlich} {
			t.Errorf("%s/%s: %v", f.aehnlich, f.neu, ist)
		}
	}
	e.Neu = NeuImmer
	e.Ausnahmen = []string{" Harmlos-Neu.de. "}
	if err := x.Setze(e); err != nil {
		t.Fatal(err)
	}
	if _, ok := x.Pruefe("a.b.harmlos-neu.de"); ok {
		t.Error("Ausnahme gilt nicht für Unterdomains")
	}
	for d, soll := range map[string]bool{"x.tief.beispiel.co.uk": true, "beispiel.co.uk": false, "co.uk": false, "de": false, "neu.de": false} {
		if x.Neu(d) != soll {
			t.Errorf("Neu(%s) ist nicht %v", d, soll)
		}
	}
}

func TestEinstellungen(t *testing.T) {
	t.Parallel()
	gut := Vorgabe()
	if err := gut.Pruefe(); err != nil {
		t.Fatal(err)
	}
	for i, f := range []func(*Einstellungen){
		func(e *Einstellungen) { e.Aehnlich = "" },
		func(e *Einstellungen) { e.Neu = "ja" },
		func(e *Einstellungen) { e.NeuAdressen = []string{"http://beispiel.de/liste"} },
		func(e *Einstellungen) { e.NeuAdressen = []string{"https://"} },
		func(e *Einstellungen) { e.NeuAdressen = make([]string, 6) },
	} {
		e := Vorgabe()
		if f(&e); e.Pruefe() == nil {
			t.Errorf("Fall %d angenommen", i)
		}
	}
}

func TestAbrufeUndNeustart(t *testing.T) {
	t.Parallel()
	x, s, u, e := neuerTest(t)
	s.liste(`"1"`, "eins.de")
	erneuere(t, x)
	erneuere(t, x)
	u.vor(23 * time.Hour)
	erneuere(t, x)
	if n := s.abrufe.Load(); n != 1 {
		t.Fatalf("%d Abrufe an einem Tag", n)
	}
	// Nach einem Neustart gilt der Stand von der Platte samt ETag.
	y, _ := NeuerSchutz(x.neue.ordner, s.Client())
	y.neue.jetzt = u.jetzt
	if err := y.Setze(e); err != nil {
		t.Fatal(err)
	}
	if !y.Neu("eins.de") {
		t.Fatal("Stand nach Neustart weg")
	}
	u.vor(2 * time.Hour)
	s.sage(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != `"1"` {
			t.Error("ETag fehlt")
		}
		w.WriteHeader(http.StatusNotModified)
	})
	erneuere(t, y)
	if q := y.Quellen()[0]; s.abrufe.Load() != 2 || q.Domains != 1 || q.Fehler != "" {
		t.Fatalf("%d Abrufe, %+v", s.abrufe.Load(), q)
	}
	// Ein Monat ohne neue Daten: „seit kurzem“ stimmt nicht mehr.
	u.vor(31 * 24 * time.Hour)
	if y.Neu("eins.de") {
		t.Error("veraltete Liste gilt noch")
	}
}

func TestKaputteDownloads(t *testing.T) {
	t.Parallel()
	viele := make([]string, 500)
	for i := range viele {
		viele[i] = fmt.Sprintf("domain%d.de", i)
	}
	ganz := strings.Join(viele, "\n")
	for name, f := range map[string]http.HandlerFunc{
		"Fehlerseite": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
		"HTML":        func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, strings.Repeat("<p>Wartung</p>\n", 50)) },
		"leer":        func(http.ResponseWriter, *http.Request) {},
		"abgebrochen": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "99999")
			fmt.Fprint(w, ganz)
		},
		"mitten im Strom": func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, ganz)
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		},
		"gzip gekürzt": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			fmt.Fprint(z, ganz)
			_ = z.Flush() // ohne Ende
		},
		"gekürzt laut Kopf": func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, "# Number of entries: 501\n", ganz)
		},
		"zu wenig": func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "eine.de\nzwei.de") },
		"zu groß": func(w http.ResponseWriter, _ *http.Request) {
			for i := range 100_000 {
				fmt.Fprintf(w, "ein-langer-name-%d.beispiel.de\n", i)
			}
		},
		"ohne https": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://127.0.0.1:1/", http.StatusFound)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x, s, u, _ := neuerTest(t)
			x.neue.grenze = 1 << 20
			s.liste(`"1"`, viele...)
			erneuere(t, x)
			s.sage(f)
			u.vor(25 * time.Hour)
			if err := x.Erneuere(context.Background()); err == nil {
				t.Error("kein Fehler gemeldet")
			}
			if q := x.Quellen()[0]; q.Domains != 500 || q.Fehler == "" || !x.Neu("domain499.de") {
				t.Errorf("letzter Stand verloren: %+v", q)
			}
			if r, _ := filepath.Glob(filepath.Join(x.neue.ordner, "*.tmp")); len(r) > 0 {
				t.Error("Reste:", r)
			}
			u.vor(25 * time.Hour)
			s.liste(`"2"`, append(viele, "danach.de")...)
			erneuere(t, x)
			if q := x.Quellen()[0]; q.Domains != 501 || q.Fehler != "" || !x.Neu("danach.de") {
				t.Errorf("erholt sich nicht: %+v", q)
			}
		})
	}
}

func TestErsterAbrufScheitert(t *testing.T) {
	t.Parallel()
	x, s, u, _ := neuerTest(t)
	s.sage(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) })
	for range 3 {
		_ = x.Erneuere(context.Background())
	}
	if s.abrufe.Load() != 1 {
		t.Error("fragt nach einem Fehler sofort wieder")
	}
	u.vor(time.Hour)
	s.liste(`"1"`, "eins.de")
	erneuere(t, x)
	if !x.Neu("eins.de") {
		t.Error("nach einer Stunde nicht geladen")
	}
}

// Läuft absichtlich nicht parallel, weil der Test die Spiegel austauscht.
func TestSpiegel(t *testing.T) {
	x, s, _, e := neuerTest(t)
	alt := spiegel
	defer func() { spiegel = alt }()
	spiegel = map[string][]string{e.NeuAdressen[0]: {s.URL + "/weg.txt", s.URL + "/spiegel.txt"}}
	s.sage(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/spiegel.txt" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprintln(w, "eins.de")
	})
	erneuere(t, x)
	if !x.Neu("eins.de") || s.abrufe.Load() != 3 {
		t.Errorf("Spiegel nicht benutzt, %d Abrufe", s.abrufe.Load())
	}
	if len(alt[NeuQuelle]) == 0 {
		t.Error("die mitgelieferte Quelle hat keinen Spiegel")
	}
}

func TestKaputteDatei(t *testing.T) {
	t.Parallel()
	x, s, _, e := neuerTest(t)
	s.liste(`"1"`, "eins.de", "zwei.de")
	erneuere(t, x)
	d := x.neue.datei(e.NeuAdressen[0], ".idx")
	gut, err := os.ReadFile(d)
	if err != nil {
		t.Fatal(err)
	}
	kipp := func(i int) []byte {
		b := append([]byte{}, gut...)
		b[i] ^= 0x40
		return b
	}
	for name, roh := range map[string][]byte{"leer": {}, "halb": gut[:len(gut)/2], "Kopf": kipp(2), "Zahl": kipp(11), "Fach": kipp(5000), "Wert": kipp(len(gut) - 6), "länger": append(kipp(0), 1)} {
		if err := os.WriteFile(d, roh, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := liesTafel(d); err == nil {
			t.Errorf("%s: angenommen", name)
		}
	}
	// Ohne lesbare Tafel darf das alte ETag nicht zu einem leeren 304 führen.
	y, _ := NeuerSchutz(x.neue.ordner, s.Client())
	if err := y.Setze(e); err != nil {
		t.Fatal(err)
	}
	y.neue.jetzt = func() time.Time { return time.Unix(1_800_000_000, 0).Add(2 * time.Hour) }
	erneuere(t, y)
	if !y.Neu("zwei.de") {
		t.Error("nicht neu geladen")
	}
}

func TestTauschUnterLast(t *testing.T) {
	t.Parallel()
	x, s, u, e := neuerTest(t)
	liste := func(runde int) []string {
		z := []string{"immer.de"}
		for i := range 2000 {
			z = append(z, fmt.Sprintf("r%d-%d.de", runde, i))
		}
		return z
	}
	s.liste(`"0"`, liste(0)...)
	erneuere(t, x)
	var wg sync.WaitGroup
	halt := make(chan struct{})
	var fragen atomic.Int64
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-halt:
					return
				default:
				}
				if !x.Neu("immer.de") || x.Neu("nie.de") {
					t.Error("Aussetzer beim Tausch")
					return
				}
				x.Pruefe("paypal-login.top")
				fragen.Add(1)
			}
		})
	}
	for r := 1; r <= 15; r++ {
		u.vor(25 * time.Hour)
		s.liste(fmt.Sprintf(`"%d"`, r), liste(r)...)
		erneuere(t, x)
		if err := x.Setze(e); err != nil {
			t.Error(err)
		}
		if !x.Neu(fmt.Sprintf("r%d-7.de", r)) || x.Neu(fmt.Sprintf("r%d-7.de", r-1)) {
			t.Errorf("Runde %d nicht übernommen", r)
		}
	}
	close(halt)
	wg.Wait()
	if fragen.Load() == 0 {
		t.Error("keine Last")
	}
}

// erzeuge liefert n verschiedene Domains als Strom.
func erzeuge(n int) io.Reader {
	r, w := io.Pipe()
	go func() {
		b := make([]byte, 0, 64<<10)
		for i := range n {
			if b = fmt.Appendf(b, "beispiel-%d.top\n", i); len(b) > 60<<10 {
				_, _ = w.Write(b)
				b = b[:0]
			}
		}
		_, _ = w.Write(b)
		_ = w.Close()
	}()
	return r
}

// Läuft allein, sonst stört der Speicher anderer Tests die Messung.
func TestSpeicherbedarf(t *testing.T) {
	const n = 3_000_000
	x := neueQuellen(t.TempDir(), http.DefaultClient)
	mb := func() float64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return float64(m.HeapAlloc) / (1 << 20)
	}
	vorher := mb()
	start := time.Now()
	tafel, err := x.lies(erzeuge(n))
	if err != nil {
		t.Fatal(err)
	}
	dauer, bedarf := time.Since(start), mb()-vorher
	if len(tafel.werte) < n-5 {
		t.Errorf("nur %d Einträge", len(tafel.werte))
	}
	fehl := 0
	for i := range 200_000 {
		if !tafel.kennt(streu(fmt.Sprintf("beispiel-%d.top", i*15))) {
			t.Fatal("Eintrag fehlt")
		}
		if tafel.kennt(streu(fmt.Sprintf("anders-%d.top", i))) {
			fehl++
		}
	}
	t.Logf("%.1f MB für %d Domains, Aufbau %v, %d Zufallstreffer", bedarf, n, dauer.Round(time.Millisecond), fehl)
	if bedarf > 40 || fehl > 1 {
		t.Error("zu viel Speicher oder Zufallstreffer")
	}
}

func BenchmarkNeu(b *testing.B) {
	x := neueQuellen(b.TempDir(), http.DefaultClient)
	t, err := x.lies(erzeuge(1_000_000))
	if err != nil {
		b.Fatal(err)
	}
	x.quellen.Store(&[]quelle{{tafel: t, stand: stand{Geladen: time.Now()}}})
	s := &Schutz{neue: x}
	s.lage.Store(&lage{aehnlich: Sperren, neu: NeuImmer})
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(p *testing.PB) {
		for p.Next() {
			s.Pruefe("www.tagesschau.de")
		}
	})
}
