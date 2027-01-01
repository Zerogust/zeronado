package listen

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"hash/maphash"
	"io"
	"slices"
	"strings"

	"dnsblocker/internal/einstellungen"
)

type dienst struct {
	name, kategorie string
	domains         []string
	bild            []byte
}

// Kategorien ordnet Domains einem Dienst und einer Kategorie zu. Ein leerer
// Zeiger ist erlaubt und kennt nichts.
type Kategorien struct {
	seed    maphash.Seed
	domains map[uint64]uint16
	dienste []dienst
}

// Dienst beschreibt einen Dienst für die Oberfläche.
type Dienst struct {
	Name      string `json:"name"`
	Kategorie string `json:"kategorie"`
	Bild      bool   `json:"bild"`
	Domains   int    `json:"domains"`
	// Beispiele sind die ersten Domains, an denen er erkannt wird.
	Beispiele []string `json:"beispiele"`
}

func leereKategorien() *Kategorien {
	return &Kategorien{seed: maphash.MakeSeed(), domains: map[uint64]uint16{}}
}

// NeueKategorien baut eine Zuordnung von Domain zu Kategorie. Der Name eines
// Dienstes folgt nach einem Schrägstrich, etwa "Streaming/YouTube".
func NeueKategorien(m map[string]string) *Kategorien {
	k := leereKategorien()
	for d, x := range m {
		kat, name, _ := strings.Cut(x, "/")
		k.setze(d, k.dienst(name, kat))
	}
	return k
}

// dienst liefert die Nummer und legt sie an, falls es den Namen noch nicht gibt.
func (k *Kategorien) dienst(name, kat string) uint16 {
	for i, d := range k.dienste {
		if d.name == name && (name != "" || d.kategorie == kat) {
			return uint16(i)
		}
	}
	k.dienste = append(k.dienste, dienst{name: name, kategorie: kat})
	return uint16(len(k.dienste) - 1)
}

// Verteilnetz meldet, ob ein Name in einem gemeinsam genutzten Verteilnetz liegt.
func Verteilnetz(name string) bool {
	for {
		if verteilnetze[name] {
			return true
		}
		_, rest, ok := strings.Cut(name, ".")
		if !ok {
			return false
		}
		name = rest
	}
}

func (k *Kategorien) setze(domain string, nr uint16) {
	if verteilnetze[domain] {
		return
	}
	h := maphash.String(k.seed, domain)
	if _, da := k.domains[h]; da {
		return
	}
	k.domains[h] = nr
	if d := &k.dienste[nr]; d.name != "" {
		d.domains = append(d.domains, domain)
	}
}

var gruppen = map[string]string{
	"ai": "KI", "dating": "Dating", "gambling": "Glücksspiel", "gaming": "Spiele",
	"messenger": "Messenger", "shopping": "Einkaufen", "social_network": "Social Media", "streaming": "Streaming",
	"hosting": "Cloud-Speicher", "privacy": einstellungen.KatVPN, "software": "Software",
}

// LiesKategorien liest den Dienste-Katalog von AdGuard und ergänzt die eigenen.
func LiesKategorien(r io.Reader) (*Kategorien, error) {
	var roh struct {
		Dienste []struct {
			Name   string   `json:"name"`
			Gruppe string   `json:"group"`
			Bild   string   `json:"icon_svg"`
			Regeln []string `json:"rules"`
		} `json:"blocked_services"`
	}
	if err := json.NewDecoder(r).Decode(&roh); err != nil {
		return nil, err
	}
	k := leereKategorien()
	for _, d := range korrekturen {
		nr := k.dienst(d.name, d.kategorie)
		for _, dom := range d.domains {
			k.setze(dom, nr)
		}
	}
	for _, d := range umgehungsDienste { // vor AdGuard, dort zählt Proton VPN zu Proton
		nr := k.dienst(d.name, d.kategorie)
		for _, dom := range d.domains {
			k.setze(dom, nr)
		}
	}
	for _, d := range werbeDienste { // vor AdGuard, sonst zählt Werbung zu dem Dienst, der sie zeigt
		nr := k.dienst(d.name, d.kategorie)
		for _, dom := range d.domains {
			k.setze(dom, nr)
		}
	}
	vorher := len(k.domains)
	for _, d := range roh.Dienste {
		kat := gruppen[d.Gruppe]
		if kat == "" {
			continue
		}
		if neu := umgruppiert[d.Name]; neu != "" {
			kat = neu
		}
		nr := k.dienst(d.Name, kat)
		k.dienste[nr].bild = bild(d.Bild)
		for _, z := range d.Regeln {
			if dom, a := zeile(z); a == mitUnter || a == exakt {
				k.setze(dom, nr)
			}
		}
	}
	if len(k.domains) == vorher {
		return nil, errors.New("der Dienste-Katalog enthält keine bekannten Kategorien")
	}
	for _, d := range eigeneDienste {
		nr := k.dienst(d.name, d.kategorie)
		for _, dom := range d.domains {
			k.setze(dom, nr)
		}
	}
	for _, d := range pornoDienste {
		nr := k.dienst(d.name, einstellungen.Pornografie)
		for _, dom := range d.domains {
			k.setze(dom, nr)
		}
	}
	return k, nil
}

// marken liefert zu jeder Marke die Nummer ihres Dienstes. Für andere
// Kategorien als Pornografie ist die Antwort leer.
func (k *Kategorien) marken(kat string) map[string]uint16 {
	m := map[string]uint16{}
	if kat == einstellungen.Pornografie {
		for _, d := range pornoDienste {
			if d.marke != "" {
				m[d.marke] = k.dienst(d.name, kat)
			}
		}
	}
	return m
}

// setzeMit ordnet Ausweichadressen einer Marke deren Dienst zu, alles andere nr.
func (k *Kategorien) setzeMit(marken map[string]uint16, domain string, nr uint16) {
	if len(marken) > 0 {
		s, _, _ := strings.Cut(domain, ".")
		n, da := marken[s]
		if !da {
			n, da = marken[strings.TrimRight(s, "0123456789")]
		}
		if da {
			nr = n
		}
	}
	k.setze(domain, nr)
}

// bild nimmt ein SVG im Klartext oder in Base64 an.
func bild(s string) []byte {
	b := []byte(strings.TrimSpace(s))
	if d, err := base64.StdEncoding.DecodeString(string(b)); err == nil {
		b = d
	}
	if len(b) > 64<<10 || !strings.HasPrefix(string(b), "<svg") {
		return nil
	}
	return b
}

// LiesZusatz übernimmt ausgewählte Listen aus dem Katalog von v2fly. Dessen
// Klartextfassung hat genau eine Angabe je Zeile, deshalb genügt zeilenweises
// Lesen. Muster (regexp, keyword) fallen weg, weil sie zu viel träfen.
func (k *Kategorien) LiesZusatz(r io.Reader) error {
	gewollt := map[string]int{}
	for i, z := range zusatz {
		gewollt[z.liste] = i
	}
	gefunden, jetzt := make([][]string, len(zusatz)), -1
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64<<10), 1<<20)
	for s.Scan() {
		z, da := strings.CutPrefix(strings.TrimSpace(s.Text()), "- ")
		if !da {
			continue
		}
		if name, ok := strings.CutPrefix(z, "name:"); ok {
			jetzt = -1
			if i, da := gewollt[strings.ToLower(strings.Trim(strings.TrimSpace(name), `"`))]; da {
				jetzt = i
			}
			continue
		}
		if jetzt < 0 {
			continue
		}
		t := strings.Split(strings.Trim(z, `"`), ":")
		if len(t) < 2 || t[0] != "domain" && t[0] != "full" {
			continue
		}
		if d := domain(t[1]); d != "" {
			gefunden[jetzt] = append(gefunden[jetzt], d)
		}
	}
	if err := s.Err(); err != nil {
		return err
	}
	n := 0
	for i, z := range zusatz {
		n += len(gefunden[i])
		if len(gefunden[i]) == 0 {
			continue
		}
		nr, marken := k.dienst(z.dienst, z.kategorie), k.marken(z.kategorie)
		for _, d := range gefunden[i] {
			k.setzeMit(marken, d, nr)
		}
	}
	if n == 0 {
		return errors.New("der Zusatzkatalog enthält keine der erwarteten Listen")
	}
	return nil
}

// LiesListe ergänzt alle Domains einer Liste als Kategorie. Zuordnungen aus
// dem Dienste-Katalog haben Vorrang.
func (k *Kategorien) LiesListe(kat string, r io.Reader) error {
	nr, marken := k.dienst("", kat), k.marken(kat)
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64<<10), 1<<20)
	for s.Scan() {
		if dom, a := zeile(s.Text()); a == mitUnter || a == exakt {
			k.setzeMit(marken, dom, nr)
		}
	}
	return s.Err()
}

// Von liefert Kategorie und Dienst, die genaueste Zuordnung gewinnt.
func (k *Kategorien) Von(name string) (kategorie, dienstName string) {
	if k == nil {
		return "", ""
	}
	for {
		if nr, da := k.domains[maphash.String(k.seed, name)]; da {
			return k.dienste[nr].kategorie, k.dienste[nr].name
		}
		i := strings.IndexByte(name, '.')
		if i < 0 {
			return "", ""
		}
		name = name[i+1:]
	}
}

// Namen listet alle Kategorien, zu denen es Domains gibt.
func (k *Kategorien) Namen() []string {
	n := []string{}
	if k != nil {
		for _, d := range k.dienste {
			if !slices.Contains(n, d.kategorie) {
				n = append(n, d.kategorie)
			}
		}
	}
	slices.Sort(n)
	return n
}

// Dienste listet alle Dienste mit Namen.
func (k *Kategorien) Dienste() []Dienst {
	aus := []Dienst{}
	if k != nil {
		for _, d := range k.dienste {
			if d.name != "" && len(d.domains) > 0 {
				aus = append(aus, Dienst{d.name, d.kategorie, d.bild != nil, len(d.domains), d.domains[:min(6, len(d.domains))]})
			}
		}
	}
	slices.SortFunc(aus, func(a, b Dienst) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return aus
}

// Bild liefert das Zeichen eines Dienstes als SVG oder nichts.
func (k *Kategorien) Bild(name string) []byte {
	if k != nil {
		for _, d := range k.dienste {
			if d.name == name {
				return d.bild
			}
		}
	}
	return nil
}
