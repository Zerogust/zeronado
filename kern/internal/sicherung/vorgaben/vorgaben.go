// Package vorgaben beschreibt die Einstellungen der automatischen Sicherung. Es
// hängt von nichts ab, damit das Paket einstellungen es einbinden kann.
package vorgaben

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// Ziele der Sicherung. WebDAV ist zugleich der Name des Geheimnisses dazu.
const (
	Ordner = "ordner"
	WebDAV = "webdav"
)

// Kennwort ist der Name des Geheimnisses für die Verschlüsselung.
const Kennwort = "kennwort"

type Einstellungen struct {
	An      bool   `json:"an"`
	Uhrzeit string `json:"uhrzeit"`
	// Behalten ist die Zahl der Stände, ältere werden gelöscht.
	Behalten       int       `json:"behalten"`
	Ziel           string    `json:"ziel"`
	Ordner         string    `json:"ordner"`
	WebDAV         WebDAVWeg `json:"webdav"`
	Verschluesselt bool      `json:"verschluesselt"`
}

// WebDAVWeg: Die Adresse ist die eines vorhandenen Ordners.
type WebDAVWeg struct {
	Adresse  string `json:"adresse"`
	Benutzer string `json:"benutzer"`
}

func Vorgabe() Einstellungen {
	return Einstellungen{Uhrzeit: "03:30", Behalten: 14, Ziel: Ordner}
}

// Letzter ist der jüngste geplante Zeitpunkt, der nicht in der Zukunft liegt.
func (e *Einstellungen) Letzter(jetzt time.Time) time.Time {
	if t := e.am(jetzt, 0); !t.After(jetzt) {
		return t
	}
	return e.am(jetzt, -1)
}

// Naechster ist der nächste geplante Zeitpunkt.
func (e *Einstellungen) Naechster(jetzt time.Time) time.Time {
	if t := e.am(jetzt, 0); t.After(jetzt) {
		return t
	}
	return e.am(jetzt, 1)
}

func (e *Einstellungen) am(jetzt time.Time, tage int) time.Time {
	t, _ := time.Parse("15:04", e.Uhrzeit)
	return time.Date(jetzt.Year(), jetzt.Month(), jetzt.Day()+tage, t.Hour(), t.Minute(), 0, 0, jetzt.Location())
}

// Heimnetz meldet, ob eine Adresse zum eigenen Netz gehört.
func Heimnetz(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
}

// Zerlege prüft und zerlegt die Adresse des WebDAV-Ordners.
func (w WebDAVWeg) Zerlege() (*url.URL, error) {
	u, err := url.Parse(w.Adresse)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("die Adresse muss mit https:// oder http:// beginnen und darf weder Zugangsdaten noch ? oder # enthalten")
	}
	// Bei Namen zeigt sich das erst beim Verbinden.
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && u.Scheme == "http" && !Heimnetz(ip) {
		return nil, errors.New("ohne https geht es nur im Heimnetz")
	}
	return u, nil
}

// Pruefe meldet alle Fehler auf einmal. Ein fehlendes Ziel stört nur, wenn die
// Sicherung eingeschaltet ist.
func (e *Einstellungen) Pruefe() error {
	var f []error
	add := func(s string, a ...any) { f = append(f, fmt.Errorf("Sicherung: "+s, a...)) }
	if _, err := time.Parse("15:04", e.Uhrzeit); err != nil {
		add("Die Uhrzeit ist ungültig, richtig ist zum Beispiel 03:30")
	}
	if e.Behalten < 1 || e.Behalten > 365 {
		add("Behalten lassen sich 1 bis 365 Stände")
	}
	if e.Ziel != Ordner && e.Ziel != WebDAV {
		add("Das Ziel %q gibt es nicht", e.Ziel)
	}
	if o := e.Ordner; o != "" && (!filepath.IsAbs(o) || filepath.Dir(filepath.Clean(o)) == filepath.Clean(o) || strings.ContainsFunc(o, steuerzeichen)) {
		add("Der Ordner braucht einen vollständigen Pfad, zum Beispiel /mnt/sicherung")
	}
	if e.WebDAV.Adresse != "" {
		if _, err := e.WebDAV.Zerlege(); err != nil {
			add("WebDAV: %w", err)
		}
	}
	// Ein Doppelpunkt trennt bei der Anmeldung Benutzer und Passwort.
	if b := e.WebDAV.Benutzer; len(b) > 200 || strings.Contains(b, ":") || strings.ContainsFunc(b, steuerzeichen) {
		add("WebDAV: Der Benutzername ist ungültig")
	}
	if e.An {
		if err := e.Vollstaendig(); err != nil {
			add("%w", err)
		}
	}
	return errors.Join(f...)
}

// Vollstaendig meldet, ob das gewählte Ziel ausgefüllt ist.
func (e *Einstellungen) Vollstaendig() error {
	switch {
	case e.Ziel == Ordner && e.Ordner == "":
		return errors.New("Es fehlt noch der Ordner")
	case e.Ziel == WebDAV && e.WebDAV.Adresse == "":
		return errors.New("Es fehlt noch die WebDAV-Adresse")
	}
	return nil
}

func steuerzeichen(r rune) bool { return r < ' ' || r == 127 }
