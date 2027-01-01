package regeln

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/miekg/dns"

	"dnsblocker/internal/einstellungen"
)

// Ziel eines eigenen Namens ist eine Adresse oder ein anderer Name.
type Ziel struct {
	IP   netip.Addr
	Name string
	nr   int // Platz in den Einstellungen
}

// namen hält eigene Namen und Weiterleitungen fertig aufbereitet bereit. Jede
// Anfrage schlägt hier nach.
type namen struct {
	genau  map[string][]Ziel
	stern  map[string][]Ziel // "heim.example" für *.heim.example
	umkehr map[string]string // 5.1.168.192.in-addr.arpa zum Namen
	weiter []einstellungen.Weiter
}

func neueNamen(d *einstellungen.DNS) namen {
	n := namen{genau: map[string][]Ziel{}, stern: map[string][]Ziel{}, umkehr: map[string]string{}}
	for i, x := range d.Namen {
		muster := einstellungen.LokalerName(x.Name)
		if muster == "" {
			continue
		}
		z := Ziel{nr: i}
		var err error
		if z.IP, err = netip.ParseAddr(x.Ziel); err != nil {
			z.Name = einstellungen.LokalerName(x.Ziel)
		}
		if s, ok := strings.CutPrefix(muster, "*."); ok {
			n.stern[s] = append(n.stern[s], z)
			continue
		}
		n.genau[muster] = append(n.genau[muster], z)
		if r, err := dns.ReverseAddr(z.IP.String()); err == nil {
			if r = strings.TrimSuffix(r, "."); n.umkehr[r] == "" {
				n.umkehr[r] = muster
			}
		}
	}
	for _, x := range d.Weiter {
		if x.Domain = strings.TrimPrefix(einstellungen.LokalerName(x.Domain), "*."); x.Domain != "" {
			n.weiter = append(n.weiter, x)
		}
	}
	return n
}

// EigenerName liefert die Ziele eines eigenen Namens in der Reihenfolge der
// Einstellungen, ohne einen Eintrag nil. name ist klein und ohne Punkt am Ende.
func (z *Zustand) EigenerName(name string) []Ziel {
	l := z.namen.genau[name]
	if len(z.namen.stern) == 0 {
		return l
	}
	ab := len(l)
	for rest := name; ; {
		_, danach, ok := strings.Cut(rest, ".")
		if !ok {
			break
		}
		rest = danach
		if m := z.namen.stern[rest]; m != nil {
			l = append(slices.Clip(l), m...)
		}
	}
	if len(l) > ab {
		slices.SortFunc(l, func(a, b Ziel) int { return a.nr - b.nr })
	}
	return l
}

// Umkehr nennt den eigenen Namen zu einer umgekehrten Frage, sonst "".
func (z *Zustand) Umkehr(name string) string { return z.namen.umkehr[name] }

// Weiterleitung nennt den DNS-Server, der für name zuständig ist, sonst "".
func (z *Zustand) Weiterleitung(name string) string {
	for i := range z.namen.weiter {
		if x := &z.namen.weiter[i]; unter(name, x.Domain) {
			return x.Adresse
		}
	}
	return ""
}
