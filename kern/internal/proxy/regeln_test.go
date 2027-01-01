package proxy

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

func werk(t testing.TB, zeilen ...string) *Regelwerk {
	t.Helper()
	w := NeuesRegelwerk()
	if err := w.Lies(strings.NewReader(strings.Join(zeilen, "\n"))); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestRegeln(t *testing.T) {
	t.Parallel()
	for _, f := range []struct {
		regeln string // durch Leerzeichen getrennt
		url    string
		typ    typen
		seite  string
		block  bool
	}{
		{"||ads.example^", "https://ads.example/x.js", tSkript, "zeitung.example", true},
		{"||ads.example^", "https://a.ads.example/", tDokument, "a.ads.example", true},
		{"||ads.example^", "https://bads.example/", tDokument, "bads.example", false},
		{"||ads.example^", "https://ads.example.com/", tSkript, "", false},
		{"||ads.example^", "https://x.example/?u=ads.example/", tSkript, "", false},
		{"||ads.example^", "https://ads.example:8443/a", tBild, "", true},
		{"||ads.examp", "https://ads.example/a", tBild, "", true},
		{"||x.example/ads/*.js|", "https://x.example/ads/a/b.js", tSkript, "", true},
		{"||x.example/ads/*.js|", "https://x.example/ads/a/b.js?x=1", tSkript, "", false},
		{"/banner/*/werbung^", "https://x.example/banner/12/werbung", tBild, "", true},
		{"/banner/*/werbung^", "https://x.example/banner/12/werbungen", tBild, "", false},
		{"/banner/", "https://x.example/banner/a.gif", tBild, "", false}, // regulärer Ausdruck
		{"/banner/*", "https://x.example/banner/a.gif", tBild, "", true},
		{"/Banner/*", "https://x.example/bannER/a.gif", tBild, "", true},
		{"/Banner/*$match-case", "https://x.example/banner/a.gif", tBild, "", false},
		{"/Banner/*$match-case", "https://x.example/Banner/a.gif", tBild, "", true},
		{"/banner/*", "https://x.example/banner/", tDokument, "x.example", false},
		{"/banner/*$document", "https://x.example/banner/", tDokument, "x.example", true},
		{"|https://x.example/a", "https://x.example/abc", tAbruf, "", true},
		{"|https://x.example/a", "http://y.example/?https://x.example/a", tAbruf, "", false},
		{"-ad-300x250.", "https://x.example/img-ad-300x250.png", tBild, "", true},
		{"&werbung=1", "https://x.example/?a=1&werbung=1", tAbruf, "", true},
		{"||cdn.example^$script", "https://cdn.example/a.js", tSkript, "", true},
		{"||cdn.example^$script", "https://cdn.example/a.png", tBild, "", false},
		{"||cdn.example^$~script", "https://cdn.example/a.js", tSkript, "", false},
		{"||cdn.example^$~script", "https://cdn.example/a.png", tBild, "", true},
		{"||cdn.example^$script,image", "https://cdn.example/a.png", tBild, "", true},
		{"||t.example.co.uk^$third-party", "https://t.example.co.uk/a", tBild, "www.example.co.uk", false},
		{"||t.example.co.uk^$third-party", "https://t.example.co.uk/a", tBild, "andere.co.uk", true},
		{"||t.example^$third-party", "https://t.example/a", tBild, "", false},
		{"||t.example^$~third-party", "https://t.example/a", tBild, "t.example", true},
		{"/w.js$domain=a.example|~b.a.example", "https://x.example/w.js", tSkript, "c.a.example", true},
		{"/w.js$domain=a.example|~b.a.example", "https://x.example/w.js", tSkript, "b.a.example", false},
		{"/w.js$domain=a.example|~b.a.example", "https://x.example/w.js", tSkript, "", false},
		{"/w.js$domain=~a.example", "https://x.example/w.js", tSkript, "z.example", true},
		{"*$script,domain=a.example", "https://x.example/beliebig", tSkript, "www.a.example", true},
		{"*$script,domain=suche.*", "https://x.example/beliebig", tSkript, "www.suche.co.uk", true},
		{"*$script,domain=suche.*", "https://x.example/beliebig", tSkript, "suche.evil.example", false},
		{"||ads.example^ @@||ads.example/ok/", "https://ads.example/ok/a.js", tSkript, "", false},
		{"||ads.example^ @@||ads.example/ok/", "https://ads.example/a.js", tSkript, "", true},
		{"@@||ads.example^$domain=a.example ||ads.example^", "https://ads.example/a", tBild, "a.example", false},
		{"@@||ads.example^$domain=a.example ||ads.example^", "https://ads.example/a", tBild, "c.example", true},
		{"||ads.example^$important @@||ads.example^", "https://ads.example/a", tBild, "", true},
		{"||ads.example^$important @@||ads.example^$important", "https://ads.example/a", tBild, "", false},
		{"||ads.example^ @@||shop.example^$document", "https://ads.example/a", tBild, "www.shop.example", false},
		{"||ads.example^ @@||shop.example^$document", "https://ads.example/a", tBild, "b.example", true},
		{"||ads.example^ @@||shop.example^$generichide", "https://ads.example/a", tBild, "shop.example", true},
		{"||ads.example^$popup", "https://ads.example/a", tDokument, "", false},
		{"||ads.example^$removeparam=x", "https://ads.example/a", tBild, "", false},
		{"||ads.example^$script,redirect=noopjs", "https://ads.example/a", tSkript, "", true},
		{"a", "https://ads.example/a", tBild, "", false},
	} {
		u, err := url.Parse(f.url)
		if err != nil {
			t.Fatal(err)
		}
		if r := werk(t, strings.Fields(f.regeln)...).pruefe(neueAnfrage(u, f.typ, f.seite)); (r != "") != f.block {
			t.Errorf("%s auf %s von %q: %q", f.regeln, f.url, f.seite, r)
		}
	}
}

func TestRegelnUebergangen(t *testing.T) {
	t.Parallel()
	w := werk(t, "! Kommentar", "[Adblock Plus 2.0]", "", "x.example##.werbung", "x.example#@#.werbung", "/ads[0-9]+/$script", "||a.example^$csp=x", "||b.example^")
	if w.Zahl() != 1 || w.Uebergangen() != 4 {
		t.Errorf("%d Regeln, %d übergangen", w.Zahl(), w.Uebergangen())
	}
}

func vieleRegeln(t testing.TB) *Regelwerk {
	z := make([]string, 0, 100_000)
	for i := range 25_000 {
		z = append(z, fmt.Sprintf("||werbung%d.example^", i), fmt.Sprintf("/pfad%d/*/ad.js$script,third-party", i), fmt.Sprintf("-banner%d.", i), fmt.Sprintf("@@||cdn%d.example/ok^$domain=a%d.example", i, i))
	}
	return werk(t, z...)
}

func TestVieleRegelnSchnell(t *testing.T) {
	t.Parallel()
	w := vieleRegeln(t)
	u, _ := url.Parse("https://www.zeitung.example/artikel/2026/12/pfad777/x/ad.js?a=1&b=2&c=lang")
	start := time.Now()
	const n = 2000
	for range n {
		if w.pruefe(neueAnfrage(u, tSkript, "seite.example")) == "" {
			t.Fatal("nicht gefunden")
		}
	}
	// Großzügig, damit der Test auf langsamen Rechnern nicht wackelt.
	if je := time.Since(start) / n; w.Zahl() != 100_000 || je > time.Millisecond {
		t.Errorf("%d Regeln, %v je Anfrage", w.Zahl(), je)
	}
}

func BenchmarkRegeln(b *testing.B) {
	w := vieleRegeln(b)
	u, _ := url.Parse("https://www.zeitung.example/artikel/2026/12/bild.jpg?a=1&b=2&c=lang")
	b.ReportAllocs()
	for b.Loop() {
		w.pruefe(neueAnfrage(u, tBild, "www.zeitung.example"))
	}
}
