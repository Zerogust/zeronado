package einstellungen

import (
	"slices"
	"testing"
)

func TestAnbieterProtokoll(t *testing.T) {
	gut := Anbieter{Name: "A", Adresse: "9.9.9.9:443", TLSName: "dns.example", An: true}
	for _, f := range []struct {
		was    string
		aender func(*Anbieter)
		ok     bool
	}{
		{"TLS", func(*Anbieter) {}, true},
		{"QUIC", func(a *Anbieter) { a.Protokoll = ProtQUIC }, true},
		{"HTTPS mit Pfad", func(a *Anbieter) { a.Protokoll, a.Pfad = ProtHTTPS, "/eigen" }, true},
		{"HTTP/3", func(a *Anbieter) { a.Protokoll = ProtHTTP3 }, true},
		{"unbekannt", func(a *Anbieter) { a.Protokoll = "gopher" }, false},
		{"ohne Namen", func(a *Anbieter) { a.Protokoll, a.TLSName = ProtQUIC, "" }, false},
		{"Pfad ohne Schrägstrich", func(a *Anbieter) { a.Protokoll, a.Pfad = ProtHTTPS, "eigen" }, false},
		{"Pfad mit Zeilenumbruch", func(a *Anbieter) { a.Protokoll, a.Pfad = ProtHTTPS, "/a\r\nHost: x" }, false},
		{"unverschlüsselt und QUIC", func(a *Anbieter) { a.Protokoll, a.TLSName, a.Klartext = ProtQUIC, "", true }, false},
	} {
		a, fehler := gut, 0
		f.aender(&a)
		a.pruefe(func(string, ...any) { fehler++ })
		if (fehler == 0) != f.ok {
			t.Errorf("%s: %d Fehler", f.was, fehler)
		}
	}
	for _, k := range AnbieterKatalog {
		if len(k.Wege) == 0 || !slices.Contains(k.Wege, k.Protokoll) {
			t.Errorf("%s: Wege %q", k.Name, k.Wege)
		}
	}
}
