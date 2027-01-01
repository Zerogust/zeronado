package aktuell

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const hoechstens = 200 << 20

// Wechsel tauscht das Programm aus. Er läuft als root, der Datenordner gehört
// aber dem Dienst. Deshalb geht jeder Zugriff dort über os.Root: Ein Verweis
// nach draußen führt ins Leere.
type Wechsel struct {
	Ordner string // Daten des Dienstes
	Ziel   string // das Programm
	Ablage string // Stand und Kopien, gehört root
	Quelle string
	Client *http.Client
	// Dienst ruft systemctl auf.
	Dienst func(ctx context.Context, args ...string) (string, error)
	// Gesund prüft nach dem Start, ob wieder alles antwortet.
	Gesund func(ctx context.Context) error
	// Version fragt ein Programm nach seiner Version.
	Version func(ctx context.Context, pfad string) (string, error)
	Sag     func(string)
}

// NeuerWechsel ist die Fassung für die übliche Installation.
func NeuerWechsel(ordner string) *Wechsel {
	w := &Wechsel{
		Ordner: ordner, Ziel: "/usr/local/bin/zeronado", Ablage: ablage, Quelle: Quelle,
		Client: &http.Client{Timeout: 10 * time.Minute},
		Dienst: func(ctx context.Context, args ...string) (string, error) {
			aus, err := exec.CommandContext(ctx, "systemctl", args...).CombinedOutput()
			if err != nil {
				return "", fmt.Errorf("systemctl %s: %w %s", strings.Join(args, " "), err, bytes.TrimSpace(aus))
			}
			return strings.TrimSpace(string(aus)), nil
		},
		Version: func(ctx context.Context, pfad string) (string, error) {
			ctx, stopp := context.WithTimeout(ctx, 20*time.Second)
			defer stopp()
			aus, err := exec.CommandContext(ctx, pfad, "-version").Output()
			return strings.TrimPrefix(strings.TrimSpace(string(aus)), "Zeronado "), err
		},
		Sag: func(s string) { fmt.Println(s) },
	}
	w.Gesund = w.antwortet
	return w
}

// AusNetz holt die neueste Version, falls sie neuer ist als die laufende.
func (w *Wechsel) AusNetz(ctx context.Context) error {
	// Zuerst weg damit, sonst startete systemd sofort den nächsten Versuch.
	if r, err := os.OpenRoot(w.Ordner); err == nil {
		err = r.Remove(wunschDatei)
		r.Close()
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	von, err := w.Version(ctx, w.Ziel)
	if err != nil {
		return err
	}
	e := Ergebnis{Zeit: time.Now(), Von: von, Laeuft: true}
	if err := w.merke(e); err != nil {
		return err
	}
	ohne := *w.Client
	ohne.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	nach, err := neueste(ctx, &ohne, w.Quelle)
	if err != nil {
		return w.fertig(e, fmt.Errorf("GitHub antwortet nicht: %w", err))
	}
	e.Nach = nach
	if !Neuer(nach, von) {
		w.Sag("Version " + von + " ist aktuell")
		return w.fertig(e, nil)
	}
	if err := w.merke(e); err != nil {
		return err
	}
	w.Sag("Version " + nach + " laden")
	neu := w.Ziel + ".neu"
	if err := w.lade(ctx, nach, neu); err != nil {
		return w.fertig(e, err)
	}
	return w.fertig(e, w.tausche(ctx, neu, nach))
}

// AusDatei nimmt ein schon geprüftes Programm, das das Installationsskript
// abgelegt hat.
func (w *Wechsel) AusDatei(ctx context.Context, neu string) error {
	if filepath.Dir(neu) != filepath.Dir(w.Ziel) || neu == w.Ziel {
		return fmt.Errorf("das neue Programm muss neben %s liegen", w.Ziel)
	}
	von, err := w.Version(ctx, w.Ziel)
	if err != nil {
		von = "unbekannt"
	}
	nach, err := w.Version(ctx, neu)
	if err != nil {
		return fmt.Errorf("das neue Programm startet nicht: %w", err)
	}
	e := Ergebnis{Zeit: time.Now(), Von: von, Nach: nach, Laeuft: true}
	if versionForm.MatchString(von) && !Neuer(nach, von) {
		w.Sag("Version " + von + " ist aktuell")
		return os.Remove(neu)
	}
	if err := w.merke(e); err != nil {
		return err
	}
	return w.fertig(e, w.tausche(ctx, neu, nach))
}

// lade holt Programm und Prüfsumme und legt es erst ab, wenn beides passt.
func (w *Wechsel) lade(ctx context.Context, version, ziel string) error {
	name := "zeronado-linux-" + runtime.GOARCH
	basis := w.Quelle + "/releases/download/v" + version + "/"
	var summen bytes.Buffer
	if err := w.hole(ctx, basis+"SHA256SUMS", &summen, 1<<20); err != nil {
		return err
	}
	soll := ""
	for z := bufio.NewScanner(&summen); z.Scan(); {
		if f := strings.Fields(z.Text()); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			soll = f[0]
		}
	}
	if len(soll) != 64 {
		return fmt.Errorf("für %s fehlt die Prüfsumme", name)
	}
	f, err := os.OpenFile(ziel, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	h := sha256.New()
	err = w.hole(ctx, basis+name, io.MultiWriter(f, h), hoechstens)
	if err == nil {
		err = f.Sync()
	}
	if err2 := f.Close(); err == nil {
		err = err2
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != soll {
		err = errors.New("die Prüfsumme stimmt nicht, die Datei ist beschädigt oder verändert")
	}
	if err == nil {
		var ist string
		if ist, err = w.Version(ctx, ziel); err == nil && ist != version {
			err = fmt.Errorf("geladen wurde Version %s statt %s", ist, version)
		}
	}
	if err != nil {
		_ = os.Remove(ziel)
	}
	return err
}

func (w *Wechsel) hole(ctx context.Context, url string, ziel io.Writer, grenze int64) error {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	a, err := w.Client.Do(r)
	if err != nil {
		return err
	}
	defer a.Body.Close()
	if a.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, a.Status)
	}
	n, err := io.Copy(ziel, io.LimitReader(a.Body, grenze+1))
	if err == nil && n > grenze {
		err = fmt.Errorf("%s ist unerwartet groß", url)
	}
	return err
}

// tausche hält den Dienst an, sichert Programm und Einstellungen und startet
// die neue Version. Antwortet sie nicht, kommt alles Alte zurück.
func (w *Wechsel) tausche(ctx context.Context, neu, nach string) error {
	vorher := filepath.Join(w.Ablage, "vorher")
	if err := os.RemoveAll(vorher); err != nil {
		return err
	}
	if err := os.MkdirAll(vorher, 0o700); err != nil {
		return err
	}
	alt := filepath.Join(vorher, "zeronado")
	if err := kopiere(w.Ziel, alt, 0o755); err != nil {
		return err
	}
	w.Sag("Version " + nach + " starten")
	if _, err := w.Dienst(ctx, "stop", "zeronado"); err != nil {
		_, _ = w.Dienst(ctx, "start", "zeronado")
		return err
	}
	err := w.sichereDaten(vorher)
	if err != nil {
		_, _ = w.Dienst(ctx, "start", "zeronado")
		return fmt.Errorf("die Einstellungen ließen sich nicht sichern: %w", err)
	}
	if err = os.Rename(neu, w.Ziel); err == nil {
		if _, err = w.Dienst(ctx, "start", "zeronado"); err == nil {
			err = w.Gesund(ctx)
		}
	}
	if err == nil {
		return nil
	}
	w.Sag("Die neue Version antwortet nicht, die alte kommt zurück")
	// Auch nach einer abgelaufenen Frist muss der Rückweg zu Ende laufen.
	zurueck, stopp := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Minute)
	defer stopp()
	_, _ = w.Dienst(zurueck, "stop", "zeronado")
	err2 := kopiere(alt, w.Ziel+".alt", 0o755)
	if err2 == nil {
		err2 = os.Rename(w.Ziel+".alt", w.Ziel)
	}
	err2 = errors.Join(err2, w.holeDaten(vorher))
	// Nach mehreren Abstürzen verweigert systemd sonst den Start.
	_, _ = w.Dienst(zurueck, "reset-failed", "zeronado")
	_, err3 := w.Dienst(zurueck, "start", "zeronado")
	if err2 = errors.Join(err2, err3); err2 != nil {
		return fmt.Errorf("Version %s antwortet nicht (%w), und die alte ließ sich nicht ganz zurückholen: %w", nach, err, err2)
	}
	return fmt.Errorf("Version %s antwortet nicht, die alte läuft wieder: %w", nach, err)
}

// sichereDaten kopiert die Einstellungen. Eine ältere Version kann Angaben, die
// eine neuere dazugeschrieben hat, nicht lesen.
func (w *Wechsel) sichereDaten(ziel string) error {
	r, err := os.OpenRoot(w.Ordner)
	if err != nil {
		return err
	}
	defer r.Close()
	l, err := fs.ReadDir(r.FS(), ".")
	if err != nil {
		return err
	}
	for _, x := range l {
		if !x.Type().IsRegular() || filepath.Ext(x.Name()) != ".json" {
			continue
		}
		roh, err := r.ReadFile(x.Name())
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(ziel, x.Name()), roh, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// holeDaten schreibt in die vorhandenen Dateien, damit sie dem Dienst gehören.
func (w *Wechsel) holeDaten(von string) error {
	r, err := os.OpenRoot(w.Ordner)
	if err != nil {
		return err
	}
	defer r.Close()
	l, err := os.ReadDir(von)
	if err != nil {
		return err
	}
	var alle error
	for _, x := range l {
		if filepath.Ext(x.Name()) != ".json" {
			continue
		}
		roh, err := os.ReadFile(filepath.Join(von, x.Name()))
		if err != nil {
			alle = errors.Join(alle, err)
			continue
		}
		f, err := r.OpenFile(x.Name(), os.O_WRONLY|os.O_TRUNC, 0)
		if err != nil {
			alle = errors.Join(alle, err)
			continue
		}
		_, err = f.Write(roh)
		alle = errors.Join(alle, err, f.Close())
	}
	return alle
}

// antwortet wartet, bis DNS und Oberfläche Verbindungen annehmen und der
// Prozess danach noch derselbe ist.
func (w *Wechsel) antwortet(ctx context.Context) error {
	ctx, stopp := context.WithTimeout(ctx, 2*time.Minute)
	defer stopp()
	ziele := w.adressen()
	offen := func() error {
		for _, z := range ziele {
			c, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp", z)
			if err != nil {
				return err
			}
			c.Close()
		}
		return nil
	}
	warte := func(d time.Duration) bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
			return true
		}
	}
	var letzter error
	for {
		if letzter = offen(); letzter == nil {
			p, _ := w.Dienst(ctx, "show", "-p", "MainPID", "--value", "zeronado")
			if !warte(8 * time.Second) {
				break
			}
			q, _ := w.Dienst(ctx, "show", "-p", "MainPID", "--value", "zeronado")
			if letzter = offen(); letzter == nil && p != "" && p != "0" && p == q {
				return nil
			}
			letzter = errors.Join(letzter, errors.New("das Programm startet immer wieder neu"))
		}
		// Wer mehrmals abstürzt, kommt nicht mehr. Solange er fehlt, fehlt auch DNS.
		if n, _ := w.Dienst(ctx, "show", "-p", "NRestarts", "--value", "zeronado"); len(n) > 1 || n >= "4" {
			return errors.Join(letzter, errors.New("das Programm stürzt immer wieder ab"))
		}
		if !warte(time.Second) {
			break
		}
	}
	return letzter
}

// adressen liest aus den Einstellungen, wo der Dienst lauscht.
func (w *Wechsel) adressen() []string {
	var e struct {
		DNS struct {
			Adressen []string `json:"adressen"`
		} `json:"dns"`
		Web struct {
			Adresse string `json:"adresse"`
		} `json:"web"`
	}
	if r, err := os.OpenRoot(w.Ordner); err == nil {
		if roh, err := r.ReadFile("einstellungen.json"); err == nil {
			_ = json.Unmarshal(roh, &e) // dann gelten die üblichen Adressen
		}
		r.Close()
	}
	dns, web := ":53", e.Web.Adresse
	if len(e.DNS.Adressen) > 0 {
		dns = e.DNS.Adressen[0]
	}
	if web == "" {
		web = ":8080"
	}
	return []string{lokal(dns), lokal(web)}
}

func lokal(a string) string {
	host, port, err := net.SplitHostPort(a)
	if err != nil {
		return a
	}
	if ip, err := netip.ParseAddr(host); host == "" || err == nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

func (w *Wechsel) fertig(e Ergebnis, err error) error {
	e.Zeit, e.Laeuft, e.Ok = time.Now(), false, err == nil
	if err != nil {
		e.Text = err.Error()
	}
	return errors.Join(err, w.merke(e))
}

func (w *Wechsel) merke(e Ergebnis) error {
	if err := os.MkdirAll(w.Ablage, 0o755); err != nil {
		return err
	}
	roh, err := json.Marshal(e)
	if err != nil {
		return err
	}
	p := filepath.Join(w.Ablage, "stand.json")
	if err := os.WriteFile(p+".neu", roh, 0o644); err != nil {
		return err
	}
	return os.Rename(p+".neu", p)
}

func kopiere(von, nach string, rechte fs.FileMode) error {
	q, err := os.Open(von)
	if err != nil {
		return err
	}
	defer q.Close()
	z, err := os.OpenFile(nach, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, rechte)
	if err != nil {
		return err
	}
	_, err = io.Copy(z, q)
	if err == nil {
		err = z.Sync()
	}
	return errors.Join(err, z.Close())
}
