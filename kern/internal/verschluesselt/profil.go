package verschluesselt

import (
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
)

// Arten des Zugangs, zugleich die Werte für DNSProtocol bei Apple.
const (
	ProfilDoH = "HTTPS"
	ProfilDoT = "TLS"
)

// ProfilTyp ist der Content-Type, mit dem Safari die Installation anbietet.
const ProfilTyp = "application/x-apple-aspen-config"

// DoHAdresse ist die Adresse für Browser und Geräte mit DNS over HTTPS.
func (e *Einstellungen) DoHAdresse(z Zugang) string {
	u := url.URL{Scheme: "https", Host: e.Name, Path: "/dns-query/" + z.Kennung}
	if e.DoHPort != 443 {
		u.Host = fmt.Sprintf("%s:%d", e.Name, e.DoHPort)
	}
	return u.String()
}

// AndroidName gehört unter Android in „Privates DNS“, Feld „Hostname des
// Anbieters“. Android nimmt nur einen Namen und fragt immer auf Port 853. Der
// Name ist dabei für jeden sichtbar, der die Leitung mitliest, denn das Handy
// schlägt ihn unverschlüsselt nach.
func (e *Einstellungen) AndroidName(z Zugang) string { return z.Kennung + "." + e.Name }

// Profil erzeugt ein Konfigurationsprofil (.mobileconfig) für iPhone, iPad und
// Mac. In den WLANs aus heim bleibt es außer Kraft, dort fragt das Gerät direkt
// den Server im Haus. Das Profil enthält die Kennung und gehört nur auf dieses
// eine Gerät. Es ist nicht signiert, das Gerät weist bei der Installation
// darauf hin.
//
// Felder nach https://github.com/apple/device-management, release-Zweig:
// mdm/profiles/com.apple.dnsSettings.managed.yaml, TopLevel.yaml und
// CommonPayloadKeys.yaml. Ab iOS 27 und macOS 27 gilt diese Art Profil dort als
// veraltet, aufgehoben ist sie nicht.
func (e *Einstellungen) Profil(z Zugang, art string, heim []string) ([]byte, error) {
	dns := woerterbuch{{"DNSProtocol", art}}
	switch {
	case !kennungForm.MatchString(z.Kennung) || !nameForm.MatchString(e.Name):
		return nil, errors.New("für das Profil fehlen Name oder Kennung")
	case art == ProfilDoH:
		dns = append(dns, feld{"ServerURL", e.DoHAdresse(z)})
	case art == ProfilDoT:
		dns = append(dns, feld{"ServerName", e.AndroidName(z)})
	default:
		return nil, fmt.Errorf("die Profilart %q gibt es nicht", art)
	}
	name := "Zeronado"
	if z.Name != "" {
		name += " (" + z.Name + ")"
	}
	inhalt := woerterbuch{
		{"PayloadType", "com.apple.dnsSettings.managed"},
		{"PayloadVersion", 1},
		{"PayloadIdentifier", "dnsblocker." + e.Name + ".dns"},
		{"PayloadUUID", uuid("inhalt", art, z.Kennung)},
		{"PayloadDisplayName", name},
		{"DNSSettings", dns},
	}
	if len(heim) > 0 {
		inhalt = append(inhalt, feld{"OnDemandRules", []any{
			woerterbuch{{"Action", "Disconnect"}, {"SSIDMatch", heim}},
			woerterbuch{{"Action", "Connect"}},
		}})
	}
	var b bytes.Buffer
	b.WriteString(xml.Header + `<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n<plist version=\"1.0\">\n")
	plist(&b, woerterbuch{
		{"PayloadType", "Configuration"},
		{"PayloadVersion", 1},
		// Gleiche Kennzeichnung heißt: Ein neues Profil ersetzt das alte.
		{"PayloadIdentifier", "dnsblocker." + e.Name},
		{"PayloadUUID", uuid("profil", art, z.Kennung)},
		{"PayloadDisplayName", name},
		{"PayloadDescription", "Schickt alle DNS-Anfragen verschlüsselt an " + e.Name + "."},
		{"PayloadContent", []any{inhalt}},
	})
	b.WriteString("</plist>\n")
	return b.Bytes(), nil
}

type feld struct {
	name string
	wert any
}

type woerterbuch []feld

func plist(b *bytes.Buffer, w any) {
	text := func(art, t string) {
		b.WriteString("<" + art + ">")
		_ = xml.EscapeText(b, []byte(t))
		b.WriteString("</" + art + ">\n")
	}
	liste := func(n int, f func(int)) {
		b.WriteString("<array>\n")
		for i := range n {
			f(i)
		}
		b.WriteString("</array>\n")
	}
	switch w := w.(type) {
	case string:
		text("string", w)
	case int:
		text("integer", fmt.Sprint(w))
	case []string:
		liste(len(w), func(i int) { text("string", w[i]) })
	case []any:
		liste(len(w), func(i int) { plist(b, w[i]) })
	case woerterbuch:
		b.WriteString("<dict>\n")
		for _, f := range w {
			text("key", f.name)
			plist(b, f.wert)
		}
		b.WriteString("</dict>\n")
	}
}

// uuid hängt nur von den Angaben ab, damit dasselbe Profil gleich bleibt.
// Aufbau nach RFC 9562, Version 8.
func uuid(teile ...string) string {
	h := sha256.Sum256(fmt.Appendf(nil, "%q", teile))
	h[6], h[8] = h[6]&0x0f|0x80, h[8]&0x3f|0x80
	return fmt.Sprintf("%X-%X-%X-%X-%X", h[:4], h[4:6], h[6:8], h[8:10], h[10:16])
}
