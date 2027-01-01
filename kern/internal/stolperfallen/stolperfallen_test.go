package stolperfallen

import (
	"slices"
	"strings"
	"testing"

	"dnsblocker/internal/einstellungen"
)

func TestKatalog(t *testing.T) {
	t.Parallel()
	listen, ids := map[string]bool{}, map[string]bool{}
	for _, a := range einstellungen.Katalog() {
		listen[a.ID] = true
	}
	for _, e := range Katalog() {
		if ids[e.ID] || e.ID == "" || e.Name == "" || e.Ohne == "" || e.Tracking == "" || len(e.Domains) == 0 || len(e.Quellen) == 0 {
			t.Errorf("%q doppelt oder unvollständig", e.ID)
		}
		ids[e.ID] = true
		for _, d := range e.Domains {
			if einstellungen.Domain(d) != d || !strings.Contains(d, ".") {
				t.Errorf("%s: Domain %q", e.ID, d)
			}
		}
		for _, q := range e.Quellen {
			if !strings.HasPrefix(q, "https://") {
				t.Errorf("%s: Quelle %q", e.ID, q)
			}
		}
		// Die Liste „Soziale Netzwerke“ sperrt mit Absicht, das ist kein Fehltreffer.
		if !slices.ContainsFunc(e.Listen, func(l string) bool { return l != "sozial" }) {
			t.Errorf("%s: keine Liste, die daneben trifft", e.ID)
		}
		for _, l := range e.Listen {
			if !listen[l] {
				t.Errorf("%s: Liste %q gibt es nicht", e.ID, l)
			}
		}
	}
}

func TestVorschlaege(t *testing.T) {
	t.Parallel()
	namen := func(d ...string) (aus []string) {
		for _, v := range Vorschlaege(d) {
			aus = append(aus, v.ID)
		}
		return aus
	}
	for _, f := range []struct{ gesperrt, soll []string }{
		{nil, nil},
		{[]string{"werbung.example", "nichthtml-load.com", "com"}, nil},
		{[]string{"a.b.HTML-Load.com.", "0.html-load.com"}, []string{"ad-shield"}},
		// Breites steht hinten, sonst entscheidet die Zahl der Treffer.
		{[]string{"www.googletagmanager.com", "tags.tiqcdn.com", "graph.facebook.com", "graph.instagram.com"}, []string{"instagram", "facebook", "bild", "dmax", "paramount"}},
	} {
		if ist := namen(f.gesperrt...); !slices.Equal(ist, f.soll) {
			t.Errorf("%v: %v statt %v", f.gesperrt, ist, f.soll)
		}
	}
	if v := Vorschlaege([]string{"t.co", "T.co.", "x.example"}); len(v) != 1 || !slices.Equal(v[0].Treffer, []string{"t.co"}) {
		t.Errorf("%+v", v)
	}
	if Vorschlaege(nil) == nil {
		t.Error("nil statt leerer Aufzählung, das ergäbe null im JSON")
	}
}
