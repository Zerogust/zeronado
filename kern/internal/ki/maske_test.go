package ki

import (
	"strings"
	"testing"
)

func TestMaske(t *testing.T) {
	m := NeueMaske("YouTube", "Netflix")
	for _, g := range []string{"Mias Tablet", "Handy Mia", "Netflix-Fernseher", "Gerät 9", "Jörgs iPhone"} {
		m.Nimm("Gerät", g)
		m.Worte(g)
	}
	m.Nimm("Gruppe", "Kinder")
	for frage, soll := range map[string]string{
		"Sperre YouTube auf mias tablet ab 20 Uhr":   "Sperre YouTube auf Gerät 1 ab 20 Uhr",
		"Darf Mia noch Netflix schauen?":             "Darf Name 1 noch Netflix schauen?",
		"Was macht Mias Handy, und Miami?":           "Was macht Name 1 Handy, und Miami?",
		"Kinder: 192.168.1.20 und fe80::1.":          "Gruppe 1: Adresse 1 und Adresse 2.",
		"Gerät 9 von JÖRG":                           "Gerät 4 von Name 2",
		"mail an mia@example.org, aa:BB:cc:00:11:22": "mail an Adresse 3, Kennung 1",
	} {
		if ist := m.Verdecke(frage); !gleichBisAufNummern(ist, soll) {
			t.Errorf("%q: %q statt %q", frage, ist, soll)
		}
	}
	for _, f := range []string{"Sperre YouTube auf Mias Tablet", "Gerät 9 von Jörg", "Kinder und 192.168.1.20"} {
		if z := m.Enthuelle(m.Verdecke(f)); z != f {
			t.Errorf("%q kommt als %q zurück", f, z)
		}
	}
	if z := m.Enthuelle("Gerät 77 kenne ich nicht"); z != "Gerät 77 kenne ich nicht" {
		t.Error(z)
	}
	for d, soll := range map[string]bool{"mia.example.org": true, "mias-pc.example.org": true, "joerg.example.org": true, "miami.example.org": false, "example.org": false} {
		if m.Nennt(d) != soll {
			t.Errorf("Nennt(%s) ist nicht %v", d, soll)
		}
	}
}

// Die Nummern von Adressen hängen von der Reihenfolge der Fragen ab.
func gleichBisAufNummern(a, b string) bool {
	ohne := func(s string) string {
		for _, z := range "0123456789" {
			s = strings.ReplaceAll(s, "Adresse "+string(z), "Adresse")
		}
		return s
	}
	return ohne(a) == ohne(b)
}

func TestKuerzeDomain(t *testing.T) {
	for d, soll := range map[string]string{
		"telemetry.microsoft.com":          "telemetry.microsoft.com",
		"a1b2c3d4e5f6.tracker.example.com": "x.tracker.example.com",
		"www.beispiel.de":                  "www.beispiel.de",
		"mein-anschluss.myfritz.net":       "x.myfritz.net",
		"kamera.mein-anschluss.dyndns.org": "x.x.dyndns.org",
		"d111111abcdef8.cloudfront.net":    "x.cloudfront.net",
	} {
		if ist := KuerzeDomain(d); ist != soll {
			t.Errorf("%s: %s statt %s", d, ist, soll)
		}
	}
}
