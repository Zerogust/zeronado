package web

import (
	"net/url"
	"slices"
	"testing"
	"time"

	"dnsblocker/internal/dnsdienst"
)

// Filter grenzen ein, geben aber nie etwas frei, was die Rolle nicht sehen darf.
func TestProtokollFilter(t *testing.T) {
	p := aufbau(t)
	for i, e := range []dnsdienst.Eintrag{
		{ID: "mia", Domain: "a.example", Kategorie: "Streaming"},
		{ID: "tab", Domain: "b.example", Kategorie: "Spiele"},
		{ID: "lap", Domain: "c.example", Kategorie: "Streaming"},
		{ID: "192.168.9.9", Domain: "d.example"},
	} {
		e.Zeit, e.Typ, e.Weg = time.Now().Add(time.Duration(i)*time.Second), "A", dnsdienst.WegSelbst
		p.s.Protokoll.Schreibe(e)
	}
	for _, x := range []struct {
		wer, filter string
		soll        []string
	}{
		{"admin", "", []string{"d.example", "c.example", "b.example", "a.example"}},
		{"admin", "gruppe=kinder", []string{"b.example", "a.example"}},
		{"admin", "gruppe=-", []string{"d.example"}},
		{"admin", "geraet=lap", []string{"c.example"}},
		{"admin", "geraet=192.168.9.9", []string{"d.example"}},
		{"admin", "kat=Streaming", []string{"c.example", "a.example"}},
		{"admin", "kat=-", []string{"d.example"}},
		{"admin", "gruppe=kinder&kat=Streaming&suche=" + url.QueryEscape("a.ex"), []string{"a.example"}},
		{"admin", "gruppe=arbeit&geraet=mia", nil},
		{"eltern", "gruppe=arbeit", nil},
		{"eltern", "geraet=lap", nil},
		{"eltern", "kat=Streaming", []string{"a.example"}},
		{"mitglied", "geraet=tab", nil},
		{"mitglied", "gruppe=kinder", []string{"a.example"}},
	} {
		var l []struct{ Domain string }
		p.will(x.wer, "GET", "protokoll?n=50&"+x.filter, nil, 200, &l)
		var ist []string
		for _, e := range l {
			ist = append(ist, e.Domain)
		}
		if !slices.Equal(ist, x.soll) {
			t.Errorf("%s %q: %v statt %v", x.wer, x.filter, ist, x.soll)
		}
	}
}

func TestHauptdomain(t *testing.T) {
	for d, soll := range map[string]string{"m.youtube.com": "youtube.com", "youtube.com": "youtube.com", "a.b.example.co.uk": "example.co.uk", "drucker.home": "", "nas": "", "com": "", "1.168.192.in-addr.arpa": "192.in-addr.arpa"} {
		if h := hauptdomain(d); h != soll {
			t.Errorf("%s: %q statt %q", d, h, soll)
		}
	}
}
