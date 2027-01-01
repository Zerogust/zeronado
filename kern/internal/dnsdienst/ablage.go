package dnsdienst

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"dnsblocker/internal/einstellungen"
)

// Ablage hält das Protokoll auf der Platte fest, eine Datei je Tag, und gibt
// es auf Wunsch per Syslog weiter. Ist die Platte zu langsam, gehen Einträge
// verloren. Die DNS-Antworten warten nie darauf.
type Ablage struct {
	Ordner        string
	Einstellungen func() *einstellungen.Einstellungen

	kanal chan Eintrag
}

var tagDatei = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}\.jsonl$`)

const tagForm = "2006-01-02"

func NeueAblage(ordner string, e func() *einstellungen.Einstellungen) (*Ablage, error) {
	return &Ablage{Ordner: ordner, Einstellungen: e, kanal: make(chan Eintrag, 4096)}, os.MkdirAll(ordner, 0o700)
}

// Filter wendet die Vorgaben zum Umfang an.
func (a *Ablage) Filter(e *Eintrag) bool {
	l := a.Einstellungen().Log
	if l.Umfang == einstellungen.LogAus || slices.Contains(l.Ohne, e.ID) {
		return false
	}
	if l.Umfang == einstellungen.LogOhneGeraet {
		e.ID, e.Wer, e.IP = "", "", netip.Addr{}
	}
	return true
}

func (a *Ablage) Nimm(e Eintrag) {
	if l := a.Einstellungen().Log; !l.Speichern && l.Syslog == "" {
		return
	}
	select {
	case a.kanal <- e:
	default:
	}
}

// Tage listet die vorhandenen Tage, den neuesten zuerst.
func (a *Ablage) Tage() []string {
	aus := []string{}
	d, _ := os.ReadDir(a.Ordner)
	for _, x := range d {
		if tagDatei.MatchString(x.Name()) {
			aus = append(aus, strings.TrimSuffix(x.Name(), ".jsonl"))
		}
	}
	slices.Sort(aus)
	slices.Reverse(aus)
	return aus
}

// Lies meldet jeden Eintrag eines Tages, den ältesten zuerst.
func (a *Ablage) Lies(tag string, f func(Eintrag) bool) error {
	if !tagDatei.MatchString(tag + ".jsonl") {
		return os.ErrNotExist
	}
	d, err := os.Open(filepath.Join(a.Ordner, tag+".jsonl"))
	if err != nil {
		return err
	}
	defer d.Close()
	s := bufio.NewScanner(d)
	for s.Scan() {
		var e Eintrag
		if json.Unmarshal(s.Bytes(), &e) == nil && !f(e) {
			break
		}
	}
	return s.Err()
}

// Letzte liest die jüngsten n Einträge für den Neustart.
func (a *Ablage) Letzte(n int) []Eintrag {
	var aus []Eintrag
	t := a.Tage()
	for _, tag := range t[:min(len(t), 2)] {
		var l []Eintrag
		_ = a.Lies(tag, func(e Eintrag) bool {
			l = append(l, e)
			if len(l) > 2*n {
				l = slices.Clone(l[len(l)-n:])
			}
			return true
		})
		aus = append(l, aus...)
		if len(aus) >= n {
			break
		}
	}
	return aus[max(0, len(aus)-n):]
}

// Loesche entfernt alle Tage.
func (a *Ablage) Loesche() error {
	for _, t := range a.Tage() {
		// Kürzen statt entfernen, die Datei von heute ist noch offen.
		if err := os.Truncate(filepath.Join(a.Ordner, t+".jsonl"), 0); err != nil {
			return err
		}
	}
	return nil
}

// Laufe schreibt, bis ctx endet.
func (a *Ablage) Laufe(ctx context.Context) {
	var (
		datei *os.File
		puf   *bufio.Writer
		tag   string
		netz  net.Conn
		ziel  string
		sperr time.Time
	)
	zu := func() {
		if datei != nil {
			_ = puf.Flush()
			_ = datei.Close()
			datei = nil
		}
	}
	defer zu()
	takt := time.NewTicker(2 * time.Second)
	defer takt.Stop()
	schreibe := func(e Eintrag) {
		l := a.Einstellungen().Log
		if l.Speichern {
			if t := e.Zeit.Format(tagForm); t != tag || datei == nil {
				zu()
				f, err := os.OpenFile(filepath.Join(a.Ordner, t+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
				if err != nil {
					log.Printf("Protokoll: %v", err)
				} else {
					datei, puf, tag = f, bufio.NewWriterSize(f, 64<<10), t
					a.raeumeAuf(l.Tage)
				}
			}
			if datei != nil {
				if roh, err := json.Marshal(e); err == nil {
					_, _ = puf.Write(append(roh, '\n'))
				}
			}
		} else {
			zu()
		}
		if l.Syslog != ziel {
			if netz != nil {
				_ = netz.Close()
			}
			netz, ziel, sperr = nil, l.Syslog, time.Time{}
		}
		if ziel == "" || time.Now().Before(sperr) {
			return
		}
		if netz == nil {
			u, err := url.Parse(ziel)
			if err == nil {
				netz, err = net.DialTimeout(u.Scheme, u.Host, 2*time.Second)
			}
			if err != nil {
				log.Printf("Syslog: %v", err)
				netz, sperr = nil, time.Now().Add(time.Minute)
				return
			}
		}
		_ = netz.SetWriteDeadline(time.Now().Add(time.Second))
		if _, err := netz.Write(syslogZeile(e)); err != nil {
			_ = netz.Close()
			netz, sperr = nil, time.Now().Add(10*time.Second)
		}
	}
	for {
		select {
		case e := <-a.kanal:
			schreibe(e)
		case <-takt.C:
			if datei != nil {
				_ = puf.Flush()
				a.raeumeAuf(a.Einstellungen().Log.Tage)
			}
		case <-ctx.Done():
			for {
				select {
				case e := <-a.kanal:
					schreibe(e)
				default:
					return
				}
			}
		}
	}
}

func (a *Ablage) raeumeAuf(tage int) {
	grenze := time.Now().AddDate(0, 0, -tage+1).Format(tagForm)
	for _, t := range a.Tage() {
		if t < grenze {
			_ = os.Remove(filepath.Join(a.Ordner, t+".jsonl"))
		}
	}
}

// syslogZeile folgt RFC 5424, Bereich local0, Stufe info.
func syslogZeile(e Eintrag) []byte {
	host, _ := os.Hostname()
	feld := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `]`, `\]`, "\n", " ", "\r", " ").Replace
	return fmt.Appendf(nil, "<134>1 %s %s zeronado - anfrage [dns@32473 geraet=\"%s\" ip=\"%s\" domain=\"%s\" typ=\"%s\" weg=\"%s\" grund=\"%s\" kategorie=\"%s\"] %s %s\n",
		e.Zeit.Format(time.RFC3339Nano), feld(host), feld(e.Wer), ipText(e), feld(e.Domain), e.Typ, e.Weg, feld(e.Grund), feld(e.Kategorie), feld(e.Domain), e.Weg)
}

func ipText(e Eintrag) string {
	if e.ID == "" || !e.IP.IsValid() {
		return ""
	}
	return e.IP.String()
}
