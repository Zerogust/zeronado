// Package verschluesselt nimmt DNS over HTTPS (RFC 8484), auch mit HTTP/3, DNS
// over TLS (RFC 7858) und DNS over QUIC (RFC 9250) an, damit der Schutz auch
// unterwegs gilt. Geräte weisen sich mit einer langen zufälligen Kennung aus,
// sonst entstünde ein offener Resolver.
//
// Das Paket kennt die übrigen Einstellungen nicht. So kann das Paket
// einstellungen den Typ Einstellungen einbetten, ohne im Kreis zu importieren.
package verschluesselt

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Arten, an ein Zertifikat zu kommen.
const (
	ZertDatei = "datei" // eigene PEM-Dateien
	ZertACME  = "acme"  // Let's Encrypt
)

type Einstellungen struct {
	An bool `json:"an"`
	// Name ist die öffentliche Domain des Servers, etwa dns.beispiel.de.
	Name string `json:"name"`
	// DoH und DoT sind die Adressen zum Lauschen, etwa ":443" und ":853".
	// Leer heißt aus.
	DoH string `json:"doh"`
	DoT string `json:"dot"`
	// QUIC nimmt auf denselben Ports auch UDP an: HTTP/3 neben HTTPS und DNS
	// over QUIC neben DNS over TLS.
	QUIC bool `json:"quic"`
	// DoHPort ist der von außen sichtbare Port, falls der Router umleitet.
	// Bei DoT ist er immer 853, etwas anderes nehmen Handys nicht an.
	DoHPort int `json:"doh_port"`
	// Erlaubt sind Netze, die ohne Kennung fragen dürfen. Die Vorgabe ist leer:
	// Hinter Docker oder einem Proxy sähe sonst das ganze Internet aus wie das
	// Heimnetz.
	Erlaubt    []string   `json:"erlaubte_netze"`
	Limit      int        `json:"anfragen_je_minute"` // je Kennung
	Zugaenge   []Zugang   `json:"zugaenge"`
	Zertifikat Zertifikat `json:"zertifikat"`
}

// Zugang ist ein Gerät unterwegs. Die Kennung steht im Klartext da, weil die
// Oberfläche sie zum Einrichten wieder anzeigen muss. Mit ihr lässt sich nur
// DNS fragen, sonst nichts.
type Zugang struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Geraet  string `json:"geraet"` // Kennung des Geräts in den Einstellungen, darf fehlen
	Kennung string `json:"kennung"`
	An      bool   `json:"an"`
}

type Zertifikat struct {
	Art string `json:"art"`
	// Kette und Schluessel sind Pfade zu PEM-Dateien.
	Kette      string `json:"kette"`
	Schluessel string `json:"schluessel"`
	// Mail bekommt Warnungen von Let's Encrypt, darf fehlen.
	Mail string `json:"mail"`
	// Zugestimmt heißt: Der Betreiber hat den Bedingungen von Let's Encrypt
	// selbst zugestimmt.
	Zugestimmt bool `json:"zugestimmt"`
	// Verzeichnis ist leer für Let's Encrypt, sonst ein anderer ACME-Dienst.
	Verzeichnis string `json:"verzeichnis"`
}

func Vorgabe() Einstellungen {
	return Einstellungen{DoH: ":443", DoT: ":853", QUIC: true, DoHPort: 443, Limit: 600, Erlaubt: []string{}, Zugaenge: []Zugang{}, Zertifikat: Zertifikat{Art: ZertDatei}}
}

var klein = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// NeueKennung erzeugt 160 zufällige Bit in 32 Zeichen, die auch als Teil
// eines Rechnernamens erlaubt sind.
func NeueKennung() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return klein.EncodeToString(b)
}

var (
	kennungForm = regexp.MustCompile(`^[a-z2-7]{32}$`)
	nameForm    = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)
)

// Pruefe meldet alle Fehler auf einmal. Ausgeschaltet zählen nur Fehler, die
// auch die Oberfläche über HTTPS betreffen.
func (e *Einstellungen) Pruefe() error {
	var f []error
	add := func(s string, a ...any) { f = append(f, fmt.Errorf(s, a...)) }

	if e.Name != "" && (!nameForm.MatchString(e.Name) || len(e.Name) > 253-33) {
		add("Der Name %q ist keine gültige Domain, erwartet wird zum Beispiel dns.beispiel.de", e.Name)
	}
	z := e.Zertifikat
	switch z.Art {
	case ZertDatei:
		if (z.Kette == "") != (z.Schluessel == "") {
			add("Zum Zertifikat gehören zwei Dateien, die Kette und der Schlüssel")
		}
	case ZertACME:
		if e.Name == "" {
			add("Für Let's Encrypt fehlt der öffentliche Name")
		}
		if !z.Zugestimmt {
			add("Let's Encrypt stellt nur Zertifikate aus, wenn du den Nutzungsbedingungen zustimmst")
		}
		if u, err := url.Parse(z.Verzeichnis); z.Verzeichnis != "" && (err != nil || u.Scheme != "https" || u.Host == "") {
			add("Die Adresse des Zertifikatsdienstes muss mit https:// beginnen")
		}
		// Ein Zertifikat je Kennung stünde samt Kennung in den öffentlichen
		// Verzeichnissen aller Zertifikate, und einen Platzhalter gibt es nur
		// über einen DNS-Eintrag, den autocert nicht setzen kann.
		if e.An && e.DoT != "" {
			add("DNS over TLS geht nicht mit dem automatischen Zertifikat. Nimm ein eigenes, das auch für *.%s gilt, oder schalte DNS over TLS aus", e.Name)
		}
	default:
		add("Die Zertifikatsart %q gibt es nicht", z.Art)
	}

	da := map[string]bool{}
	for _, g := range e.Zugaenge {
		if g.ID == "" || da["i"+g.ID] {
			add("Zugang %q: Die Nummer fehlt oder kommt doppelt vor", g.Name)
		}
		if !kennungForm.MatchString(g.Kennung) || da["k"+g.Kennung] {
			add("Zugang %q: Die Kennung ist ungültig oder kommt doppelt vor", g.Name)
		}
		da["i"+g.ID], da["k"+g.Kennung] = true, true
	}
	for _, n := range e.Erlaubt {
		if p, err := netip.ParsePrefix(n); err != nil {
			add("Erlaubtes Netz %q ist ungültig", n)
		} else if p.Bits() < 7 {
			add("Das erlaubte Netz %s ist zu groß, damit dürfte fast jeder ohne Kennung fragen", n)
		}
	}
	if !e.An {
		return errors.Join(f...)
	}

	if e.Name == "" {
		add("Der öffentliche Name des Servers fehlt")
	}
	if z.Art == ZertDatei && z.Kette == "" {
		add("Es fehlt ein Zertifikat")
	}
	if e.DoH == "" && e.DoT == "" {
		add("Schalte DNS over HTTPS oder DNS over TLS ein")
	}
	for _, a := range []string{e.DoH, e.DoT} {
		if a == "" {
			continue
		}
		host, port, err := net.SplitHostPort(a)
		if _, ipErr := netip.ParseAddr(host); err != nil || host != "" && ipErr != nil {
			add("Die Adresse %q ist ungültig, erwartet wird zum Beispiel :443", a)
		} else if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			add("Der Port in %q ist ungültig", a)
		}
	}
	if e.DoHPort < 1 || e.DoHPort > 65535 {
		add("Der öffentliche Port muss zwischen 1 und 65535 liegen")
	}
	if e.Limit < 1 || e.Limit > 100_000 {
		add("Die Grenze je Gerät muss zwischen 1 und 100000 Anfragen je Minute liegen")
	}
	return errors.Join(f...)
}

// stand ist die vorbereitete Fassung, die bei jeder Anfrage gelesen wird.
type stand struct {
	name     string
	limit    int
	kennung  map[string]bool
	erlaubte []netip.Prefix
}

func (e *Einstellungen) stand() *stand {
	s := &stand{name: e.Name, limit: e.Limit, kennung: map[string]bool{}}
	for _, z := range e.Zugaenge {
		if z.An {
			s.kennung[z.Kennung] = true
		}
	}
	for _, n := range e.Erlaubt {
		if p, err := netip.ParsePrefix(n); err == nil {
			s.erlaubte = append(s.erlaubte, p.Masked())
		}
	}
	return s
}

// darf liefert die gültige Kennung, oder "" für ein erlaubtes Netz.
func (s *stand) darf(ip netip.Addr, kennung string) (string, bool) {
	if s.kennung[kennung] {
		return kennung, true
	}
	for _, p := range s.erlaubte {
		if p.Contains(ip) {
			return "", true
		}
	}
	return "", false
}

// ausSNI nimmt den ersten Namensteil vor dem Servernamen.
func (s *stand) ausSNI(sni string) string {
	k, _ := strings.CutSuffix(strings.ToLower(strings.TrimSuffix(sni, ".")), "."+s.name)
	return k // Alles andere als eine Kennung findet darf ohnehin nicht.
}
