package aktuell

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestNeuer(t *testing.T) {
	t.Parallel()
	for _, f := range []struct {
		a, b string
		soll bool
	}{
		{"0.3.1", "0.3.0", true}, {"0.10.0", "0.9.9", true}, {"1.0.0", "0.99.99", true},
		{"0.3.0", "0.3.0", false}, {"0.3.0", "0.3.1", false},
		{"0.3.1", "entwicklung", false}, {"", "0.3.0", false}, {"0.4.0-rc1", "0.3.0", false},
	} {
		if Neuer(f.a, f.b) != f.soll {
			t.Errorf("Neuer(%q, %q) ist nicht %v", f.a, f.b, f.soll)
		}
	}
}

// github spielt die Seiten nach, die das Programm braucht.
func github(t *testing.T, version, programm, summe string) *httptest.Server {
	t.Helper()
	name := "zeronado-linux-" + runtime.GOARCH
	m := http.NewServeMux()
	m.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases/tag/v"+version, http.StatusFound)
	})
	m.HandleFunc("/releases/download/v"+version+"/SHA256SUMS", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%064d  installieren.sh\n%s  %s\n", 0, summe, name)
	})
	m.HandleFunc("/releases/download/v"+version+"/"+name, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, programm) })
	s := httptest.NewServer(m)
	t.Cleanup(s.Close)
	return s
}

func summe(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func TestNachsehen(t *testing.T) {
	t.Parallel()
	s := github(t, "0.4.0", "", "")
	o := t.TempDir()
	d := Oeffne(o, "0.3.0", s.Client())
	d.quelle = s.URL
	if x := d.Stand(); x.Neu || !x.Taeglich {
		t.Fatalf("vor dem Nachsehen: %+v", x)
	}
	if err := d.Pruefe(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := d.SetzeTaeglich(false); err != nil {
		t.Fatal(err)
	}
	// Auch nach einem Neustart.
	if x := Oeffne(o, "0.3.0", s.Client()).Stand(); !x.Neu || x.Neueste != "0.4.0" || x.Taeglich {
		t.Fatalf("%+v", x)
	}
	if x := Oeffne(o, "0.4.0", s.Client()).Stand(); x.Neu {
		t.Fatal("die laufende Version gilt als veraltet")
	}
	s.Close()
	if err := d.Pruefe(t.Context()); err == nil || d.Stand().Fehler == "" {
		t.Fatal("ein Fehler bleibt unbemerkt")
	}
	if !d.Stand().Neu {
		t.Fatal("nach einem Fehler ist die bekannte Version vergessen")
	}
}

func TestStarte(t *testing.T) {
	t.Parallel()
	o := t.TempDir()
	d := Oeffne(o, "0.3.0", http.DefaultClient)
	d.ablage, d.art, d.m.Neueste = t.TempDir(), ArtHand, "0.4.0"
	if d.Starte() == nil {
		t.Fatal("ohne den root-Teil darf nichts starten")
	}
	d.art = ArtKnopf
	if err := d.Starte(); err != nil {
		t.Fatal(err)
	}
	if !d.Stand().Laeuft || d.Starte() == nil {
		t.Fatal("ein zweiter Start muss warten")
	}
}

// bau legt eine Installation an. Ein Programm ist hier eine Datei, deren Inhalt
// seine Version ist.
func bau(t *testing.T, quelle string, gesund func(w *Wechsel) error) (*Wechsel, *[]string) {
	t.Helper()
	o := t.TempDir()
	w := &Wechsel{Ordner: filepath.Join(o, "daten"), Ziel: filepath.Join(o, "bin", "zeronado"), Ablage: filepath.Join(o, "ablage"), Quelle: quelle, Client: http.DefaultClient, Sag: func(string) {}}
	rufe := &[]string{}
	w.Dienst = func(_ context.Context, a ...string) (string, error) {
		*rufe = append(*rufe, a[0])
		if a[0] == "start" && inhalt(t, w.Ziel) != "0.3.0" {
			// Die neue Version schreibt Angaben dazu, die die alte nicht kennt.
			schreib(t, filepath.Join(w.Ordner, "einstellungen.json"), `{"neu":1}`)
		}
		return "", nil
	}
	w.Version = func(_ context.Context, p string) (string, error) {
		roh, err := os.ReadFile(p)
		return string(roh), err
	}
	w.Gesund = func(context.Context) error { return gesund(w) }
	schreib(t, w.Ziel, "0.3.0")
	schreib(t, filepath.Join(w.Ordner, "einstellungen.json"), `{"alt":1}`)
	schreib(t, filepath.Join(w.Ordner, wunschDatei), "")
	return w, rufe
}

func schreib(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o755); err != nil {
		t.Fatal(err)
	}
}

func inhalt(t *testing.T, p string) string {
	t.Helper()
	roh, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(roh)
}

func gut(*Wechsel) error { return nil }

func TestWechselAusNetz(t *testing.T) {
	t.Parallel()
	s := github(t, "0.4.0", "0.4.0", summe("0.4.0"))
	w, rufe := bau(t, s.URL, gut)
	if err := w.AusNetz(t.Context()); err != nil {
		t.Fatal(err)
	}
	if inhalt(t, w.Ziel) != "0.4.0" || inhalt(t, filepath.Join(w.Ablage, "vorher", "zeronado")) != "0.3.0" {
		t.Fatal("das Programm ist nicht getauscht oder nicht gesichert")
	}
	if !slices.Equal(*rufe, []string{"stop", "start"}) {
		t.Fatal(*rufe)
	}
	if _, err := os.Stat(filepath.Join(w.Ordner, wunschDatei)); err == nil {
		t.Fatal("der Wunsch liegt noch da, systemd liefe im Kreis")
	}
	if x := inhalt(t, filepath.Join(w.Ablage, "stand.json")); !strings.Contains(x, `"ok":true`) || !strings.Contains(x, `"laeuft":false`) {
		t.Fatal(x)
	}
	// Ein zweites Mal gibt es nichts zu tun.
	*rufe = nil
	if err := w.AusNetz(t.Context()); err != nil || len(*rufe) > 0 {
		t.Fatal(err, *rufe)
	}
}

func TestWechselNimmtNichtsFalsches(t *testing.T) {
	t.Parallel()
	for name, s := range map[string]*httptest.Server{
		"Prüfsumme":      github(t, "0.4.0", "0.4.0", summe("anders")),
		"andere Version": github(t, "0.4.0", "0.2.0", summe("0.2.0")),
		"älter":          github(t, "0.2.9", "0.2.9", summe("0.2.9")),
	} {
		w, rufe := bau(t, s.URL, gut)
		err := w.AusNetz(t.Context())
		if (err == nil) != (name == "älter") {
			t.Errorf("%s: %v", name, err)
		}
		if inhalt(t, w.Ziel) != "0.3.0" || len(*rufe) > 0 {
			t.Errorf("%s: das Programm wurde angefasst", name)
		}
		if _, err := os.Stat(w.Ziel + ".neu"); err == nil {
			t.Errorf("%s: die geladene Datei liegt noch da", name)
		}
	}
}

func TestWechselKommtZurueck(t *testing.T) {
	t.Parallel()
	s := github(t, "0.4.0", "0.4.0", summe("0.4.0"))
	w, rufe := bau(t, s.URL, func(*Wechsel) error { return errors.New("stumm") })
	err := w.AusNetz(t.Context())
	if err == nil || !strings.Contains(err.Error(), "die alte läuft wieder") {
		t.Fatal(err)
	}
	if inhalt(t, w.Ziel) != "0.3.0" || inhalt(t, filepath.Join(w.Ordner, "einstellungen.json")) != `{"alt":1}` {
		t.Fatal("Programm oder Einstellungen sind nicht die alten")
	}
	if !slices.Equal(*rufe, []string{"stop", "start", "stop", "reset-failed", "start"}) {
		t.Fatal(*rufe)
	}
}

func TestWechselAusDatei(t *testing.T) {
	t.Parallel()
	w, _ := bau(t, "", gut)
	schreib(t, w.Ziel+".neu", "0.4.0")
	if err := w.AusDatei(t.Context(), w.Ziel+".neu"); err != nil || inhalt(t, w.Ziel) != "0.4.0" {
		t.Fatal(err)
	}
	if w.AusDatei(t.Context(), filepath.Join(w.Ordner, "einstellungen.json")) == nil {
		t.Fatal("ein Programm aus dem Datenordner darf nie root werden")
	}
}

// Der Datenordner gehört dem Dienst. Ein Verweis darin darf root nicht dazu
// bringen, fremde Dateien zu lesen oder zu überschreiben.
func TestVerweiseFuehrenInsLeere(t *testing.T) {
	t.Parallel()
	w, _ := bau(t, "", gut)
	fremd := filepath.Join(t.TempDir(), "geheim")
	schreib(t, fremd, "geheim")
	p := filepath.Join(w.Ordner, "konten.json")
	if err := os.Symlink(fremd, p); err != nil {
		t.Skip("hier lassen sich keine Verweise anlegen")
	}
	z := t.TempDir()
	if err := w.sichereDaten(z); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(z, "konten.json")); err == nil {
		t.Fatal("die fremde Datei wurde gelesen")
	}
	schreib(t, filepath.Join(z, "konten.json"), "überschrieben")
	if w.holeDaten(z) == nil || inhalt(t, fremd) != "geheim" {
		t.Fatal("die fremde Datei wurde überschrieben")
	}
}
