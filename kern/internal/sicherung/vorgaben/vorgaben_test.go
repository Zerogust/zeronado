package vorgaben

import (
	"path/filepath"
	"testing"
	"time"
)

func TestPruefe(t *testing.T) {
	t.Parallel()
	pfad := t.TempDir()
	for name, x := range map[string]struct {
		f   func(*Einstellungen)
		gut bool
	}{
		"Vorgabe":                  {func(*Einstellungen) {}, true},
		"Ordner":                   {func(e *Einstellungen) { e.An, e.Ordner = true, pfad }, true},
		"ohne Ordner":              {func(e *Einstellungen) { e.An = true }, false},
		"relativ":                  {func(e *Einstellungen) { e.Ordner = "sicherung" }, false},
		"Wurzel":                   {func(e *Einstellungen) { e.Ordner = filepath.VolumeName(pfad) + string(filepath.Separator) }, false},
		"Uhrzeit":                  {func(e *Einstellungen) { e.Uhrzeit = "24:00" }, false},
		"Behalten":                 {func(e *Einstellungen) { e.Behalten = 0 }, false},
		"Ziel":                     {func(e *Einstellungen) { e.Ziel = "ftp" }, false},
		"ohne Adresse":             {func(e *Einstellungen) { e.An, e.Ziel = true, WebDAV }, false},
		"https":                    {func(e *Einstellungen) { e.WebDAV.Adresse = "https://wolke.example/dav/" }, true},
		"http im Heimnetz":         {func(e *Einstellungen) { e.WebDAV.Adresse = "http://192.168.1.5:5005/dav" }, true},
		"http IPv6":                {func(e *Einstellungen) { e.WebDAV.Adresse = "http://[fd00::1]/dav" }, true},
		"http außerhalb":           {func(e *Einstellungen) { e.WebDAV.Adresse = "http://192.0.2.1/dav" }, false},
		"mit Zugangsdaten":         {func(e *Einstellungen) { e.WebDAV.Adresse = "https://a:b@wolke.example/" }, false},
		"mit Abfrage":              {func(e *Einstellungen) { e.WebDAV.Adresse = "https://wolke.example/?a" }, false},
		"Datei":                    {func(e *Einstellungen) { e.WebDAV.Adresse = "file:///etc" }, false},
		"Benutzer mit Doppelpunkt": {func(e *Einstellungen) { e.WebDAV.Benutzer = "a:b" }, false},
	} {
		e := Vorgabe()
		x.f(&e)
		if err := e.Pruefe(); (err == nil) != x.gut {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestZeitpunkte(t *testing.T) {
	t.Parallel()
	e := Vorgabe()
	am := func(tag, h, m int) time.Time { return time.Date(2027, 1, tag, h, m, 0, 0, time.UTC) }
	for _, x := range [][3]time.Time{
		{am(5, 3, 29), am(4, 3, 30), am(5, 3, 30)},
		{am(5, 3, 30), am(5, 3, 30), am(6, 3, 30)},
		{am(5, 23, 0), am(5, 3, 30), am(6, 3, 30)},
	} {
		if l, n := e.Letzter(x[0]), e.Naechster(x[0]); !l.Equal(x[1]) || !n.Equal(x[2]) {
			t.Errorf("%v: %v und %v", x[0], l, n)
		}
	}
}
