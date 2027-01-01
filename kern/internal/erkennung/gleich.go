package erkennung

import (
	"cmp"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"dnsblocker/internal/einstellungen"
)

// Handys würfeln ihre MAC-Adresse je WLAN und manchmal neu. Dann sieht ein
// bekanntes Gerät wie ein fremdes aus. Hier entstehen nur Vorschläge, welches
// es sein könnte. Zusammengelegt wird nichts von allein.

const (
	maxVerlauf = 1000
	verlaufAlt = 90 * 24 * time.Hour
	// So oft müssen zwei Adressen bei derselben Prüfung da gewesen sein. Nach
	// einem Wechsel gilt die alte noch bis zu 45 Sekunden als erreichbar.
	zugleichAb    = 5
	maxNeben      = 300
	abwarten      = 15 * time.Minute // vorher ist „nie gleichzeitig“ nichts wert
	vorschlagFuer = 14 * 24 * time.Hour
)

// verlauf hält fest, wann eine MAC-Adresse im Netz war.
type verlauf struct {
	Name    string         `json:"name,omitempty"`
	Erst    time.Time      `json:"erst"`
	Zuletzt time.Time      `json:"zuletzt"`
	Neben   map[string]int `json:"neben,omitempty"` // gleichzeitig gesehen, nur bei zufälligen
	Nicht   []string       `json:"nicht,omitempty"` // abgelehnte Geräte
}

// zufaellig erkennt am zweiten Bit, dass keine Firma die Adresse vergeben hat.
func zufaellig(mac string) bool {
	return len(mac) == 17 && strings.ContainsRune("26ae", rune(mac[1]))
}

func (d *Dienst) dateiMACs() string {
	return filepath.Join(filepath.Dir(d.datei), "erkennung-macs.json")
}

func liesVerlauf(pfad string) map[string]*verlauf {
	aus := map[string]*verlauf{}
	roh, err := os.ReadFile(pfad)
	if err != nil {
		return aus
	}
	if err := json.Unmarshal(roh, &aus); err != nil || aus == nil {
		log.Printf("%s ist unlesbar und wird neu angelegt: %v", pfad, err)
		return map[string]*verlauf{}
	}
	for m, v := range aus {
		if v == nil {
			delete(aus, m)
		}
	}
	return aus
}

// fuehre schreibt den Verlauf der gerade aktiven Adressen fort. mu ist gehalten.
func (d *Dienst) fuehre(jetzt time.Time, aktiv map[string]bool) {
	namen := map[string]string{}
	for ip, s := range d.spur {
		if m := d.macs[ip]; m != "" && s.Name != "" {
			namen[m] = s.Name
		}
	}
	for m, v := range d.klassMAC {
		if v.Name != "" {
			namen[m] = v.Name
		}
	}
	for m := range aktiv {
		if d.router[m] {
			continue // Hinter dem Router oder Repeater können viele stecken.
		}
		v := d.verlauf[m]
		if v == nil {
			if len(d.verlauf) >= maxVerlauf {
				d.vergissAeltesten()
			}
			v = &verlauf{Erst: jetzt}
			d.verlauf[m] = v
		}
		v.Zuletzt = jetzt
		if n := namen[m]; n != "" {
			v.Name = n
		}
		if !zufaellig(m) {
			continue
		}
		if v.Neben == nil {
			v.Neben = map[string]int{}
		}
		for x := range aktiv {
			if n, da := v.Neben[x]; x != m && n < zugleichAb && (da || len(v.Neben) < maxNeben) {
				v.Neben[x]++
			}
		}
	}
	for m, v := range d.verlauf {
		if jetzt.Sub(v.Zuletzt) > verlaufAlt {
			delete(d.verlauf, m)
		}
	}
}

func (d *Dienst) vergissAeltesten() {
	weg := ""
	for m, v := range d.verlauf {
		if weg == "" || v.Zuletzt.Before(d.verlauf[weg].Zuletzt) {
			weg = m
		}
	}
	delete(d.verlauf, weg)
}

// Vorschlag fragt: Ist die unbekannte Adresse MAC dasselbe Gerät wie Geraet?
type Vorschlag struct {
	MAC        string    `json:"mac"`
	Name       string    `json:"name"` // so meldet es sich im Netz
	Geraet     string    `json:"geraet"`
	GeraetName string    `json:"geraet_name"`
	Seit       time.Time `json:"seit"`
	Grund      string    `json:"grund"`
	Sicher     int       `json:"sicher"` // 1 vage, 2 möglich, 3 wahrscheinlich
}

// Vorschlaege sucht zu zufälligen, noch nicht zugeordneten Adressen bekannte
// Geräte, den besten Vorschlag zuerst.
func (d *Dienst) Vorschlaege() []Vorschlag { return d.vorschlaege(time.Now()) }

func (d *Dienst) vorschlaege(jetzt time.Time) []Vorschlag {
	aus := []Vorschlag{}
	e := d.Einstellungen()
	if !e.Erkennung.An {
		return aus
	}
	vergeben, ips := map[string]bool{}, map[string]bool{}
	for i := range e.Geraete {
		for _, m := range e.Geraete[i].AlleMACs() {
			vergeben[m] = true
		}
		for _, ip := range e.Geraete[i].IPs {
			ips[ip] = true
		}
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	for ip, m := range d.macs {
		if ips[ip.String()] {
			vergeben[m] = true // über die IP-Adresse schon erkannt
		}
	}
	for m, v := range d.verlauf {
		if !zufaellig(m) || vergeben[m] || len(kern(v.Name)) < 3 || jetzt.Sub(v.Erst) < abwarten || jetzt.Sub(v.Zuletzt) > vorschlagFuer {
			continue
		}
		var l []Vorschlag
		for i := range e.Geraete {
			if x, ok := d.vergleiche(m, v, &e.Geraete[i]); ok {
				l = append(l, x)
			}
		}
		if len(l) > 1 {
			for i := range l {
				l[i].Sicher = 1
				l[i].Grund += " Der Name passt aber auf mehrere Geräte."
			}
		}
		aus = append(aus, l...)
	}
	slices.SortFunc(aus, func(a, b Vorschlag) int {
		return cmp.Or(b.Sicher-a.Sicher, b.Seit.Compare(a.Seit), cmp.Compare(a.MAC, b.MAC), cmp.Compare(a.Geraet, b.Geraet))
	})
	return aus
}

func (d *Dienst) vergleiche(mac string, v *verlauf, g *einstellungen.Geraet) (Vorschlag, bool) {
	if slices.Contains(v.Nicht, g.ID) {
		return Vorschlag{}, false
	}
	n := kern(v.Name)
	passt := kern(g.Name) == n
	var zuletzt time.Time // mit einer der bisherigen Adressen
	for _, m := range g.AlleMACs() {
		a := d.verlauf[m]
		if v.Neben[m] >= zugleichAb || a != nil && a.Neben[mac] >= zugleichAb {
			return Vorschlag{}, false
		}
		if a != nil {
			passt = passt || kern(a.Name) == n
			if a.Zuletzt.After(zuletzt) {
				zuletzt = a.Zuletzt
			}
		}
	}
	allerwelt := allerweltsname(n)
	// „iPhone“ heißen viele. Dann muss das alte wenigstens verschwunden sein.
	if !passt || allerwelt && (zuletzt.IsZero() || zuletzt.After(v.Erst.Add(time.Hour))) {
		return Vorschlag{}, false
	}
	x := Vorschlag{MAC: mac, Name: v.Name, Geraet: g.ID, GeraetName: g.Name, Seit: v.Erst, Sicher: 3}
	const form = "02.01. um 15:04 Uhr"
	x.Grund = "Der Name „" + v.Name + "“ passt zu diesem Gerät. "
	if zuletzt.IsZero() {
		x.Sicher = 2
		x.Grund += "Wann es mit seiner bisherigen Adresse da war, ist nicht bekannt."
	} else {
		x.Grund += "Beide Adressen waren nie länger gleichzeitig im Netz: die bisherige zuletzt am " + zuletzt.Local().Format(form) + ", die neue zuerst am " + v.Erst.Local().Format(form) + "."
	}
	if allerwelt {
		x.Sicher = 1
		x.Grund += " So heißen allerdings viele Geräte."
	}
	return x, true
}

// Lehne merkt sich, dass eine Adresse nicht zu einem Gerät gehört.
func (d *Dienst) Lehne(mac, geraet string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	v := d.verlauf[mac]
	if v == nil || geraet == "" {
		return false
	}
	if !slices.Contains(v.Nicht, geraet) && len(v.Nicht) < 100 {
		v.Nicht = append(v.Nicht, geraet)
	}
	return true
}

var einfach = strings.NewReplacer("ä", "a", "ö", "o", "ü", "u", "ß", "ss")

// kern lässt vom Namen nur Buchstaben und Ziffern übrig: Aus „Mias iPad“ und
// „Mias-iPad“ wird dasselbe.
func kern(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, einfach.Replace(strings.ToLower(name)))
}

var allerweltsnamen = []string{"iphone", "ipad", "ipod", "applewatch", "watch", "macbook", "macbookair", "macbookpro", "android", "phone", "smartphone", "handy", "tablet", "laptop", "notebook", "desktop", "pc", "localhost", "unknown", "samsung", "huawei", "xiaomi"}

// allerweltsname: Gattung oder Modell, nichts Eigenes.
func allerweltsname(n string) bool {
	for _, m := range []string{"galaxy", "pixel", "redmi", "oneplus", "poco"} {
		if strings.HasPrefix(n, m) {
			return true
		}
	}
	return slices.Contains(allerweltsnamen, strings.TrimRight(n, "0123456789"))
}
