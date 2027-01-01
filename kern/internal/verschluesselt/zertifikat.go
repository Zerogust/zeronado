package verschluesselt

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"
)

// zertifikate liefert je Verbindung das aktuelle Zertifikat, aus eigenen
// Dateien oder automatisch von Let's Encrypt.
type zertifikate struct {
	ordner string

	mu       sync.Mutex
	name     string
	z        Zertifikat
	acme     *autocert.Manager
	jetzt    *tls.Certificate
	stempel  string    // Größe und Zeit der geladenen Dateien
	geprueft time.Time // zuletzt nach neuen Dateien gesehen
	fehler   string
	// gescheitert ist der letzte erfolglose Versuch bei Let's Encrypt.
	gescheitert time.Time
}

// nachsehen ist der Abstand, in dem Dateien auf Änderungen geprüft werden.
// nachFehler ist die Pause nach einem Fehlversuch. Let's Encrypt erlaubt je
// Name nur 5 in der Stunde, und jeder Besucher löst einen aus.
const (
	nachsehen  = 10 * time.Second
	nachFehler = 15 * time.Minute
)

var errKeins = errors.New("kein Zertifikat eingerichtet")

func (c *zertifikate) setze(name string, z Zertifikat) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.name == name && c.z == z {
		return
	}
	c.name, c.z, c.acme, c.jetzt, c.stempel, c.geprueft, c.fehler, c.gescheitert = name, z, nil, nil, "", time.Time{}, "", time.Time{}
	if z.Art == ZertACME {
		c.acme = &autocert.Manager{
			Prompt: autocert.AcceptTOS, // Pruefe verlangt vorher die Zustimmung
			Cache:  autocert.DirCache(filepath.Join(c.ordner, "zertifikate")),
			// Nur der Servername. Eine Kennung darf nie in einem Zertifikat
			// stehen, denn alle Zertifikate sind öffentlich einsehbar.
			HostPolicy: autocert.HostWhitelist(name),
			Email:      z.Mail,
		}
		if z.Verzeichnis != "" {
			c.acme.Client = &acme.Client{DirectoryURL: z.Verzeichnis}
		}
	}
}

// tls baut die Einstellungen für einen Port. Das Zertifikat wird bei jedem
// Handschlag frisch bestimmt.
func (c *zertifikate) tls(protokolle ...string) *tls.Config {
	// Mit acme-tls/1 weist sich der Server gegenüber Let's Encrypt aus. Das
	// klappt nur, wenn er von außen auf Port 443 erreichbar ist.
	return &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: append(protokolle, acme.ALPNProto), GetCertificate: c.gib}
}

func (c *zertifikate) gib(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
	c.mu.Lock()
	m, name := c.acme, c.name
	if m == nil {
		defer c.mu.Unlock()
		c.lade()
		if c.jetzt == nil {
			return nil, errKeins
		}
		return c.jetzt, nil
	}
	c.mu.Unlock()
	if istNachweis(h) {
		return m.GetCertificate(h)
	}
	c.mu.Lock()
	zu := c.jetzt == nil && time.Since(c.gescheitert) < nachFehler
	c.mu.Unlock()
	if zu {
		return nil, errKeins
	}
	// Auch unter jedem anderen Namen gibt es nur dieses eine Zertifikat. Der
	// Browser warnt dann, wenn der Name nicht passt.
	k := *h
	k.ServerName = name
	z, err := m.GetCertificate(&k)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.acme != m {
		return z, err
	}
	if err != nil {
		c.gescheitert = time.Now()
		c.fehler = fmt.Sprintf("Let's Encrypt hat noch kein Zertifikat ausgestellt: %v", err)
	} else {
		c.jetzt, c.fehler = z, ""
	}
	return z, err
}
func istNachweis(h *tls.ClientHelloInfo) bool {
	return len(h.SupportedProtos) == 1 && h.SupportedProtos[0] == acme.ALPNProto
}

// lade liest die Dateien, wenn sie sich geändert haben. Klappt das nicht, gilt
// das alte Zertifikat weiter und der nächste Versuch folgt nach kurzer Zeit.
func (c *zertifikate) lade() {
	if c.z.Art != ZertDatei || c.z.Kette == "" || time.Since(c.geprueft) < nachsehen {
		return
	}
	c.geprueft = time.Now()
	stempel := ""
	for _, p := range []string{c.z.Kette, c.z.Schluessel} {
		i, err := os.Stat(p)
		if err != nil {
			c.fehler = fmt.Sprintf("Das Zertifikat ist nicht lesbar: %v", err)
			return
		}
		stempel += fmt.Sprintln(i.Size(), i.ModTime().UnixNano())
	}
	if stempel == c.stempel {
		c.fehler = ""
		return
	}
	z, err := tls.LoadX509KeyPair(c.z.Kette, c.z.Schluessel)
	if err != nil {
		c.fehler = fmt.Sprintf("Das Zertifikat ist nicht lesbar: %v", err)
		return
	}
	c.jetzt, c.stempel, c.fehler = &z, stempel, ""
}

// holeZertifikat besorgt das automatische Zertifikat schon vor der ersten
// Verbindung.
func (d *Dienst) holeZertifikat(ctx context.Context) {
	fuer, fertig := "", make(chan error, 1)
	var nochmal <-chan time.Time
	for {
		d.mu.Lock()
		name, neu := "", d.geaendert
		if d.e.An && d.e.Zertifikat.Art == ZertACME {
			name = d.e.Name
		}
		d.mu.Unlock()
		if name != fuer {
			if fuer, nochmal = name, nil; name != "" {
				// Kurz warten, bis die Ports offen sind, denn Let's Encrypt fragt zurück.
				nochmal = time.After(2 * time.Second)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-neu:
		case <-nochmal:
			nochmal = nil
			// Das kann Minuten dauern und lässt sich nicht abbrechen, das Beenden
			// soll aber nicht darauf warten.
			go func() {
				// Diese Angaben stehen für ein Gerät, das ECDSA versteht.
				_, err := d.zert.gib(&tls.ClientHelloInfo{SignatureSchemes: []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256}, SupportedCurves: []tls.CurveID{tls.CurveP256}, CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256}})
				select {
				case fertig <- err:
				default:
				}
			}()
		case err := <-fertig:
			if err != nil {
				log.Printf("Zertifikat für %s: %v", name, err)
				nochmal = time.After(nachFehler + time.Second)
			}
		}
	}
}

// ZertStand beschreibt das Zertifikat für die Oberfläche.
type ZertStand struct {
	Da    bool      `json:"da"`
	Namen []string  `json:"namen"`
	Bis   time.Time `json:"bis"`
	// Platzhalter heißt: Es gilt auch für Namen mit Kennung davor. Das braucht
	// DNS over TLS, also auch das private DNS unter Android.
	Platzhalter bool   `json:"platzhalter"`
	Fehler      string `json:"fehler"`
}

func (c *zertifikate) stand() ZertStand {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lade()
	s := ZertStand{Namen: []string{}, Fehler: c.fehler}
	if c.jetzt == nil || c.jetzt.Leaf == nil {
		return s
	}
	l := c.jetzt.Leaf
	s.Da, s.Bis = true, l.NotAfter
	s.Namen = append(s.Namen, l.DNSNames...)
	s.Platzhalter = c.name != "" && l.VerifyHostname(strings.Repeat("a", 32)+"."+c.name) == nil
	if s.Fehler == "" {
		if c.name != "" && l.VerifyHostname(c.name) != nil {
			s.Fehler = "Das Zertifikat gilt nicht für " + c.name
		} else if time.Now().After(l.NotAfter) {
			s.Fehler = "Das Zertifikat ist abgelaufen"
		}
	}
	return s
}
