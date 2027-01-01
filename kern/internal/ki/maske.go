package ki

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/publicsuffix"
)

// Maske ersetzt Namen aus dem Haushalt durch Nummern und macht das in der
// Antwort der KI rückgängig. Die Zuordnung verlässt den Server nie. Eigennamen,
// die nirgends in den Einstellungen stehen, kann sie nicht erkennen.
type Maske struct {
	hin   map[string]string // klein geschriebenes Original
	her   map[string]string
	zahl  map[string]int
	lang  []string // Originale, das längste zuerst
	offen []string // Wörter, die nie ersetzt werden, etwa Dienste
}

// Allgemeine Wörter in Gerätenamen verraten nichts und helfen der KI.
var allgemein = strings.Fields(`der die das den dem des vom von im in am an auf für mit und oder ist unser unsere mein meine
	alt alte altes neu neue neues groß klein oben unten eltern kinder kind gast gäste arbeit familie
	handy telefon smartphone tablet laptop notebook rechner computer pc mac server fernseher tv konsole drucker kamera
	router switch lampe licht steckdose thermostat heizung sauger saugroboter lautsprecher box radio uhr klingel
	zimmer küche bad flur keller garage garten büro wohnzimmer schlafzimmer kinderzimmer esszimmer dachboden haus smart home
	netz netzwerk wlan lan gastnetz heimnetz gruppe gerät geräte
	samsung galaxy apple iphone ipad macbook google pixel xiaomi huawei sony playstation xbox nintendo switch amazon echo alexa
	fire stick lenovo dell hp asus acer microsoft surface windows android linux philips hue sonos bosch siemens lg`)

// NeueMaske nimmt Wörter entgegen, die immer lesbar bleiben sollen.
func NeueMaske(offen ...string) *Maske {
	m := &Maske{hin: map[string]string{}, her: map[string]string{}, zahl: map[string]int{}}
	for _, o := range offen {
		m.offen = append(m.offen, strings.ToLower(o))
	}
	return m
}

// Nimm merkt sich einen Namen und liefert seinen Platzhalter, etwa "Gerät 1".
func (m *Maske) Nimm(art, name string) string {
	k := strings.ToLower(strings.TrimSpace(name))
	if k == "" {
		return ""
	}
	if p, da := m.hin[k]; da {
		return p
	}
	m.zahl[art]++
	p := fmt.Sprintf("%s %d", art, m.zahl[art])
	m.hin[k], m.her[p] = p, strings.TrimSpace(name)
	i, _ := slices.BinarySearchFunc(m.lang, k, func(a, b string) int { return len(b) - len(a) })
	m.lang = slices.Insert(m.lang, i, k)
	return p
}

// Worte merkt sich die Eigennamen in einem Namen, aus "Mias Tablet" also
// "Mia", und liefert deren Platzhalter.
func (m *Maske) Worte(name string) []string {
	aus := []string{}
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) }) {
		k := strings.ToLower(w)
		if len([]rune(k)) < 3 || slices.Contains(allgemein, k) || slices.ContainsFunc(m.offen, func(o string) bool { return slices.Contains(strings.Fields(o), k) }) {
			continue
		}
		// Genitiv: „Mias“ und „Mia“ sind dieselbe Person.
		if s := strings.TrimSuffix(k, "s"); len([]rune(s)) >= 3 {
			w = w[:len(s)]
		}
		if p := m.Nimm("Name", w); !slices.Contains(aus, p) {
			aus = append(aus, p)
		}
	}
	return aus
}

var (
	mailadresse = regexp.MustCompile(`[\pL\pN._%+\-]+@[\pL\pN.\-]+\.\pL{2,}`)
	hardware    = regexp.MustCompile(`(?i)\b[0-9a-f]{2}([:\-][0-9a-f]{2}){5}\b`)
	ipartig     = regexp.MustCompile(`(?i)[0-9a-f:.]*[0-9a-f:]`)
	platzhalter = regexp.MustCompile(`(Gerät|Gruppe|Netz|Name|Adresse|Kennung|Domain) \d+`)
)

// Verdecke ersetzt alles Bekannte sowie Adressen in freiem Text.
func (m *Maske) Verdecke(t string) string {
	t = mailadresse.ReplaceAllStringFunc(t, func(s string) string { return m.Nimm("Adresse", s) })
	t = hardware.ReplaceAllStringFunc(t, func(s string) string { return m.Nimm("Kennung", s) })
	t = ipartig.ReplaceAllStringFunc(t, func(s string) string {
		if _, err := netip.ParseAddr(s); err != nil {
			return s
		}
		return m.Nimm("Adresse", s)
	})
	buchstabe := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	z := []rune(t)
	klein := make([]rune, len(z))
	for i, r := range z {
		klein[i] = unicode.ToLower(r)
	}
	var b strings.Builder
	for i := 0; i < len(z); {
		if i > 0 && buchstabe(z[i-1]) {
			b.WriteRune(z[i])
			i++
			continue
		}
		weiter := 0
		for _, k := range m.lang {
			w := []rune(k)
			n := i + len(w)
			if n > len(z) || !slices.Equal(klein[i:n], w) {
				continue
			}
			if n < len(z) && klein[n] == 's' && (n+1 == len(z) || !buchstabe(z[n+1])) {
				n++
			}
			if n < len(z) && buchstabe(z[n]) {
				continue
			}
			b.WriteString(m.hin[k])
			weiter = n
			break
		}
		if weiter == 0 {
			b.WriteRune(z[i])
			weiter = i + 1
		}
		i = weiter
	}
	return b.String()
}

// Enthuelle setzt die echten Namen wieder ein.
func (m *Maske) Enthuelle(t string) string {
	return platzhalter.ReplaceAllStringFunc(t, func(p string) string {
		if o, da := m.her[p]; da {
			return o
		}
		return p
	})
}

// Nennt meldet, ob in einer Domain ein bekannter Name steckt.
func (m *Maske) Nennt(domain string) bool {
	u := strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")
	return slices.ContainsFunc(m.lang, func(k string) bool {
		k = u.Replace(k)
		return len(k) >= 3 && slices.ContainsFunc(strings.FieldsFunc(domain, func(r rune) bool { return r == '.' || r == '-' || r == '_' }), func(t string) bool {
			return t == k || t == k+"s" || len(k) >= 5 && strings.Contains(t, k)
		})
	})
}

// KuerzeDomain lässt Teile weg, die ein Gerät oder einen Anschluss
// kennzeichnen könnten: lange Kennungen und alles vor Diensten wie DynDNS.
func KuerzeDomain(d string) string {
	teile := strings.Split(d, ".")
	stamm := 0
	if s, icann := publicsuffix.PublicSuffix(d); !icann && strings.Contains(s, ".") {
		stamm = strings.Count(s, ".") + 1
	}
	for i, t := range teile {
		if stamm > 0 && i < len(teile)-stamm || i < len(teile)-2 && len(t) >= 10 && strings.ContainsAny(t, "0123456789") {
			teile[i] = "x"
		}
	}
	return strings.Join(teile, ".")
}
