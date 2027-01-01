package sicherung

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"strings"
	"syscall"
	"time"

	"dnsblocker/internal/sicherung/vorgaben"
)

// ziel ist ein Ordner, in dem die Stände liegen. Namen sind nie Pfade.
type ziel interface {
	liste(ctx context.Context) ([]string, error) // nur Dateien
	lies(ctx context.Context, name string) ([]byte, error)
	schreibe(ctx context.Context, name string, roh []byte) error
	loesche(ctx context.Context, name string) error
	schliesse()
}

func liesBegrenzt(r io.Reader, grenze int) ([]byte, error) {
	roh, err := io.ReadAll(io.LimitReader(r, int64(grenze)+1))
	if err == nil && len(roh) > grenze {
		return nil, Fehler("Die Antwort des Ziels ist zu groß.")
	}
	return roh, err
}

// Ordner

// ordner arbeitet über os.Root, Verknüpfungen führen damit nicht hinaus.
type ordner struct{ wurzel *os.Root }

func oeffneOrdner(pfad string) (*ordner, error) {
	w, err := os.OpenRoot(pfad)
	if err != nil {
		return nil, ordnerFehler(err)
	}
	return &ordner{w}, nil
}

func ordnerFehler(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return Fehler("Den Ordner gibt es nicht. Ist das Laufwerk eingehängt?")
	case errors.Is(err, syscall.EROFS):
		return Fehler("Der Ordner ist für den Dienst schreibgeschützt. Unter systemd muss er als ReadWritePaths freigegeben sein.")
	case errors.Is(err, fs.ErrPermission):
		return Fehler("Der Dienst hat in diesem Ordner nicht die nötigen Rechte.")
	case errors.Is(err, syscall.ENOSPC):
		return Fehler("Im Ordner ist kein Platz mehr.")
	}
	return Fehler("Der Ordner lässt sich nicht benutzen: " + err.Error())
}

func (o *ordner) schliesse() { _ = o.wurzel.Close() }

func (o *ordner) liste(context.Context) ([]string, error) {
	l, err := fs.ReadDir(o.wurzel.FS(), ".")
	if err != nil {
		return nil, ordnerFehler(err)
	}
	var aus []string
	for _, e := range l {
		if e.Type().IsRegular() {
			aus = append(aus, e.Name())
		}
	}
	return aus, nil
}

func (o *ordner) lies(_ context.Context, name string) ([]byte, error) {
	f, err := o.wurzel.Open(name)
	if err != nil {
		return nil, ordnerFehler(err)
	}
	defer f.Close()
	roh, err := liesBegrenzt(f, maxDatei)
	return roh, ordnerFehler(err)
}

// schreibe legt die Datei erst unter ihrem Namen ab, wenn sie vollständig ist.
func (o *ordner) schreibe(_ context.Context, name string, roh []byte) error {
	teil := name + endungTeil
	if err := o.wurzel.Remove(teil); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return ordnerFehler(err)
	}
	f, err := o.wurzel.OpenFile(teil, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return ordnerFehler(err)
	}
	_, err = f.Write(roh)
	if err == nil {
		// Nicht jedes Dateisystem kann das.
		if err = f.Sync(); errors.Is(err, errors.ErrUnsupported) || errors.Is(err, syscall.EINVAL) {
			err = nil
		}
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		err = o.wurzel.Rename(teil, name)
	}
	if err != nil {
		_ = o.wurzel.Remove(teil)
	}
	return ordnerFehler(err)
}

func (o *ordner) loesche(_ context.Context, name string) error {
	return ordnerFehler(o.wurzel.Remove(name))
}

// WebDAV

type webdav struct {
	basis              *url.URL
	benutzer, passwort string
	client             *http.Client
}

func neuesWebDAV(u *url.URL, benutzer, passwort string, wurzeln *x509.CertPool) *webdav {
	w := &net.Dialer{Timeout: 10 * time.Second}
	if u.Scheme == "http" {
		// Geprüft wird die Adresse, mit der wirklich verbunden wird.
		w.Control = func(_, adresse string, _ syscall.RawConn) error {
			if a, err := netip.ParseAddrPort(adresse); err != nil || !vorgaben.Heimnetz(a.Addr()) {
				return Fehler("Ohne https geht es nur im Heimnetz, die Adresse liegt außerhalb.")
			}
			return nil
		}
	}
	return &webdav{u, benutzer, passwort, &http.Client{
		// Ohne Proxy aus der Umgebung und ohne Umleitungen. Beides könnte das
		// Passwort zu einem fremden Server tragen.
		Transport:     &http.Transport{DialContext: w.DialContext, TLSClientConfig: &tls.Config{RootCAs: wurzeln}, TLSHandshakeTimeout: 10 * time.Second, ForceAttemptHTTP2: true, DisableCompression: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (w *webdav) schliesse() { w.client.CloseIdleConnections() }

// frage liefert den Inhalt der Antwort, wenn der Status passt.
func (w *webdav) frage(ctx context.Context, art, name string, roh []byte, grenze int, passt ...int) ([]byte, error) {
	u := w.basis.JoinPath("/") // der Ordner selbst endet mit /
	if name != "" {
		u = w.basis.JoinPath(name)
	}
	r, err := http.NewRequestWithContext(ctx, art, u.String(), bytes.NewReader(roh))
	if err != nil {
		return nil, Fehler("Die WebDAV-Adresse ist ungültig.")
	}
	r.Header.Set("User-Agent", "zeronado")
	switch art {
	case "PROPFIND":
		r.Header.Set("Depth", "1")
		r.Header.Set("Content-Type", "application/xml; charset=utf-8")
	case http.MethodPut:
		r.Header.Set("Content-Type", "application/octet-stream")
	}
	if w.benutzer != "" {
		r.SetBasicAuth(w.benutzer, w.passwort)
	}
	a, err := w.client.Do(r)
	if err != nil {
		return nil, netzFehler(err)
	}
	defer a.Body.Close()
	for _, n := range passt {
		if a.StatusCode == n {
			roh, err := liesBegrenzt(a.Body, grenze)
			if err != nil {
				return nil, netzFehler(err)
			}
			return roh, nil
		}
	}
	switch n := a.StatusCode; {
	case n >= 300 && n < 400:
		return nil, Fehler("Die WebDAV-Adresse leitet weiter. Trage die endgültige Adresse ein.")
	case n == 401:
		return nil, Fehler("Der WebDAV-Server nimmt Benutzer oder Passwort nicht an.")
	case n == 403:
		return nil, Fehler("Der WebDAV-Server erlaubt das in diesem Ordner nicht.")
	case n == 404 || n == 409:
		return nil, Fehler("Den Ordner gibt es auf dem WebDAV-Server nicht. Lege ihn dort zuerst an.")
	case n == 507:
		return nil, Fehler("Auf dem WebDAV-Server ist kein Platz mehr.")
	case n >= 500:
		return nil, Fehler(fmt.Sprintf("Der WebDAV-Server ist gerade gestört (%d).", n))
	case n == 405 || art == "PROPFIND":
		return nil, Fehler("Unter dieser Adresse gibt es kein WebDAV.")
	default:
		return nil, Fehler(fmt.Sprintf("Der WebDAV-Server lehnt ab (%d).", n))
	}
}

func netzFehler(err error) error {
	var f Fehler
	var z *tls.CertificateVerificationError
	switch {
	case errors.As(err, &f):
		return f
	case errors.As(err, &z):
		return Fehler("Das Zertifikat des WebDAV-Servers ist nicht vertrauenswürdig.")
	}
	return Fehler("Der WebDAV-Server ist nicht erreichbar.")
}

func (w *webdav) liste(ctx context.Context) ([]string, error) {
	roh, err := w.frage(ctx, "PROPFIND", "", []byte(`<?xml version="1.0" encoding="utf-8"?><propfind xmlns="DAV:"><prop><resourcetype/></prop></propfind>`), 8<<20, http.StatusMultiStatus)
	if err != nil {
		return nil, err
	}
	var a struct {
		Eintraege []struct {
			Href   string    `xml:"DAV: href"`
			Ordner *struct{} `xml:"DAV: propstat>prop>resourcetype>collection"`
		} `xml:"DAV: response"`
	}
	if err := xml.Unmarshal(roh, &a); err != nil {
		return nil, Fehler("Die Antwort des WebDAV-Servers ist unlesbar.")
	}
	var aus []string
	for _, e := range a.Eintraege {
		// Verwendet wird nur der Name, nie die Adresse aus der Antwort.
		if u, err := url.Parse(strings.TrimSpace(e.Href)); err == nil && e.Ordner == nil && !strings.HasSuffix(u.Path, "/") {
			aus = append(aus, path.Base(u.Path))
		}
	}
	return aus, nil
}

func (w *webdav) lies(ctx context.Context, name string) ([]byte, error) {
	return w.frage(ctx, http.MethodGet, name, nil, maxDatei, http.StatusOK)
}

func (w *webdav) schreibe(ctx context.Context, name string, roh []byte) error {
	_, err := w.frage(ctx, http.MethodPut, name, roh, 1<<20, http.StatusOK, http.StatusCreated, http.StatusNoContent)
	return err
}

func (w *webdav) loesche(ctx context.Context, name string) error {
	_, err := w.frage(ctx, http.MethodDelete, name, nil, 1<<20, http.StatusOK, http.StatusAccepted, http.StatusNoContent)
	return err
}
