package einstellungen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVorgabeHinUndZurueck(t *testing.T) {
	p := filepath.Join(t.TempDir(), "e.json")
	if _, err := Lade(p); err != nil { // legt an
		t.Fatal(err)
	}
	e, err := Lade(p)
	if err != nil || len(e.Listen) != 4 || e.Aufloesung.Modus != ModusReserve {
		t.Fatalf("%v %+v", err, e)
	}
	// Der Windows-Editor stellt der Datei manchmal eine Kennung voran.
	roh, _ := os.ReadFile(p)
	os.WriteFile(p, append([]byte("\xef\xbb\xbf"), roh...), 0o600)
	if _, err := Lade(p); err != nil {
		t.Error(err)
	}
	os.WriteFile(p, []byte(`{"tippfehler":1}`), 0o600)
	if _, err := Lade(p); err == nil {
		t.Error("unbekanntes Feld angenommen")
	}
}

func TestPruefeMeldetAlles(t *testing.T) {
	e := Vorgabe()
	e.DNS.Erlaubt = nil
	e.Aufloesung.Anbieter[0].Adresse = "dns.quad9.net"
	e.Listen[0].Adressen = []string{"http://unsicher.example/liste.txt"}
	e.Geraete = []Geraet{{ID: "a", Name: "A", Gruppe: "gibtsnicht", IPs: []string{"192.168.1.5"}}, {ID: "b", Name: "B", IPs: []string{"192.168.1.5"}}}
	e.Regeln = []Regel{{ID: "1", Kategorien: []string{"KI"}, Domain: "x.example", Fuer: []string{"d:c"}, Von: "25:00", Bis: "06:00"}, {ID: "2", Domain: "kein name"}}
	err := e.Pruefe()
	if err == nil {
		t.Fatal("alles angenommen")
	}
	for _, s := range []string{"erlaubte_netze", "IP und Port", "https://", "gibtsnicht", "gehört zu", "entweder", "d:c", "25:00", "kein name", "niemanden"} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("Meldung zu %q fehlt", s)
		}
	}
}

func TestDomain(t *testing.T) {
	for s, soll := range map[string]string{" Bei.Spiel.DE. ": "bei.spiel.de", "*.x.example": "x.example", "localhost": "", "a..b": "", "192.168.1.1": "", "ä.example": "", "_dmarc.x.example": "_dmarc.x.example"} {
		if Domain(s) != soll {
			t.Errorf("%q: %q", s, Domain(s))
		}
	}
}
