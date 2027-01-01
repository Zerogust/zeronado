// Package einmalcode rechnet Einmalcodes nach RFC 6238 (TOTP) und zeichnet den
// QR-Code zum Einrichten. Es merkt sich nichts und fragt niemanden.
package einmalcode

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Diese Werte verstehen alle verbreiteten Apps. Manche ignorieren andere
// Angaben im QR-Code und zeigen dann falsche Codes.
const (
	stellen = 6
	schritt = 30 // Sekunden
	fenster = 1  // so viele Schritte darf die Uhr daneben liegen

	notfallZahl = 10
	maxAdresse  = 360 // passt sicher in den QR-Code
)

var base = base32.StdEncoding.WithPadding(base32.NoPadding)

// Geheimnis erzeugt einen neuen Schlüssel, 160 Bit wie in RFC 4226 empfohlen.
func Geheimnis() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b) // scheitert laut Dokumentation nie
	return base.EncodeToString(b)
}

// hotp ist RFC 4226.
func hotp(schluessel []byte, zaehler uint64, stellen int) string {
	h := hmac.New(sha1.New, schluessel)
	_ = binary.Write(h, binary.BigEndian, zaehler)
	s := h.Sum(nil)
	ab := s[len(s)-1] & 0xf
	n := uint64(binary.BigEndian.Uint32(s[ab:]) & 0x7fffffff)
	teiler := uint64(1)
	for range stellen {
		teiler *= 10
	}
	return fmt.Sprintf("%0*d", stellen, n%teiler)
}

func zaehler(t time.Time) int64 { return t.Unix() / schritt }

// Pruefe vergleicht einen Code mit dem laufenden Zeitfenster und den beiden
// daneben. Fenster bis einschließlich zuletzt sind verbraucht. Der Aufrufer
// merkt sich den gelieferten Zähler als neues zuletzt, damit kein Code zweimal
// gilt.
func Pruefe(geheimnis, code string, jetzt time.Time, zuletzt int64) (benutzt int64, ok bool) {
	schluessel, err := base.DecodeString(geheimnis)
	code = Glatt(code)
	if err != nil || len(schluessel) == 0 || len(code) != stellen {
		return 0, false
	}
	for z := zaehler(jetzt) - fenster; z <= zaehler(jetzt)+fenster; z++ {
		if subtle.ConstantTimeCompare([]byte(hotp(schluessel, uint64(z), stellen)), []byte(code)) == 1 && z > zuletzt {
			benutzt, ok = z, true
		}
	}
	return benutzt, ok
}

// Glatt entfernt, was Menschen und Apps zum Lesen einfügen.
func Glatt(code string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '\u00a0' || r == '\t' {
			return -1
		}
		return r
	}, code))
}

// Notfallcodes erzeugt Ersatzcodes für ein verlorenes Handy, je 80 Bit.
func Notfallcodes() []string {
	aus := make([]string, notfallZahl)
	for i := range aus {
		t := rand.Text()
		aus[i] = t[:4] + "-" + t[4:8] + "-" + t[8:12] + "-" + t[12:16]
	}
	return aus
}

// NotfallHash ist die Fassung zum Speichern. Die Codes sind lang und zufällig,
// ein langsamer Hash wie bei Passwörtern brächte nichts.
func NotfallHash(code string) string {
	s := sha256.Sum256([]byte("notfall:" + Glatt(code)))
	return hex.EncodeToString(s[:])
}

// Adresse baut den Text für den QR-Code. Sehr lange Kontonamen werden gekürzt,
// sie dienen in der App nur der Anzeige.
func Adresse(aussteller, konto, geheimnis string) string {
	ohne := strings.NewReplacer(":", " ")
	aussteller = ohne.Replace(aussteller)
	name := []rune(ohne.Replace(konto))
	for {
		a := fmt.Sprintf("otpauth://totp/%s:%s?secret=%s&issuer=%s&algorithm=SHA1&digits=%d&period=%d",
			url.PathEscape(aussteller), url.PathEscape(string(name)), geheimnis, url.PathEscape(aussteller), stellen, schritt)
		if len(a) <= maxAdresse || len(name) == 0 {
			return a
		}
		name = name[:len(name)-1]
	}
}
