package regeln

import (
	"fmt"
	"testing"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/listen"
)

func TestNamen(t *testing.T) {
	e := einstellungen.Vorgabe()
	e.DNS.Namen = []einstellungen.Name{
		{Name: "*.Heim.example", Ziel: "192.168.1.6"},
		{Name: "nas", Ziel: "192.168.1.5"},
		{Name: "a.heim.example", Ziel: "wiki.example"},
		{Name: "NAS", Ziel: "fd00::5"},
		{Name: "zweit", Ziel: "192.168.1.5"},
		{Name: "*.b.heim.example", Ziel: "192.168.1.7"},
	}
	e.DNS.Weiter = []einstellungen.Weiter{{Domain: "*.fritz.box", Adresse: "192.168.1.1:53"}, {Domain: "firma.example", Adresse: "10.0.0.1:53"}}
	z := Neu(e, listen.NeuerIndex(len(e.Listen)), nil)
	for range 2 { // Das Nachschlagen darf nichts verändern.
		for name, soll := range map[string]string{
			"nas":              "192.168.1.5 fd00::5 ",
			"a.heim.example":   "192.168.1.6 wiki.example ",
			"heim.example":     "",
			"x.b.heim.example": "192.168.1.6 192.168.1.7 ",
			"kein.example":     "",
			"":                 "",
		} {
			hat := ""
			for _, x := range z.EigenerName(name) {
				if x.IP.IsValid() {
					hat += fmt.Sprint(x.IP, " ")
				} else {
					hat += x.Name + " "
				}
			}
			if hat != soll {
				t.Errorf("%s: %q statt %q", name, hat, soll)
			}
		}
	}
	if n := z.Umkehr("5.1.168.192.in-addr.arpa"); n != "nas" {
		t.Error(n)
	}
	if n := z.Umkehr("6.1.168.192.in-addr.arpa"); n != "" {
		t.Error("Umkehrung zu einem Muster:", n)
	}
	for name, soll := range map[string]string{"fritz.box": "192.168.1.1:53", "nas.fritz.box": "192.168.1.1:53", "nichtfritz.box": "", "x.firma.example": "10.0.0.1:53"} {
		if a := z.Weiterleitung(name); a != soll {
			t.Errorf("%s: %q", name, a)
		}
	}
}
