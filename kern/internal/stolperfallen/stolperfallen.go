// Package stolperfallen kennt Dienste, bei denen Blocklisten erfahrungsgemäß zu
// viel sperren, samt den Domains, deren Freigabe hilft.
package stolperfallen

import (
	"cmp"
	"slices"
	"strings"
)

// Eintrag ist eine bekannte Stolperfalle. Eine Freigabe muss Unterdomains
// einschließen.
type Eintrag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Ohne beschreibt, was ohne die Freigabe nicht geht.
	Ohne    string   `json:"ohne"`
	Domains []string `json:"domains"`
	// Listen sind die Kennungen aus einstellungen.Katalog, die mindestens eine
	// der Domains sperren, gemessen am 31.12.2026.
	Listen []string `json:"listen"`
	// Tracking sagt, was die Freigabe durchlässt.
	Tracking string   `json:"tracking"`
	Quellen  []string `json:"quellen"`
	// Hinweis nennt Zweifel, etwa wenn der Fehler nicht überall auftritt.
	Hinweis string `json:"hinweis,omitempty"`
	// Breit: Die Domains stecken in sehr vielen Seiten. Dass eine gesperrt
	// wurde, sagt deshalb wenig, und die Freigabe lässt überall Tracking zu.
	Breit bool `json:"breit"`
}

// Vorschlag ist ein Eintrag, der zu gesperrten Domains passt.
type Vorschlag struct {
	Eintrag
	// Treffer sind die übergebenen Domains, die zum Eintrag gehören.
	Treffer []string `json:"treffer"`
}

// Vorschlaege sucht zu gesperrten Domains die passenden Einträge. Zuerst kommen
// die mit eigenen Domains, dann die breiten, jeweils die mit mehr Treffern vorn.
func Vorschlaege(gesperrt []string) []Vorschlag {
	aus := []Vorschlag{}
	for _, e := range Katalog() {
		v := Vorschlag{Eintrag: e}
		for _, d := range gesperrt {
			d = strings.ToLower(strings.Trim(d, ". "))
			if !slices.Contains(v.Treffer, d) && slices.ContainsFunc(e.Domains, func(x string) bool { return d == x || strings.HasSuffix(d, "."+x) }) {
				v.Treffer = append(v.Treffer, d)
			}
		}
		if len(v.Treffer) > 0 {
			aus = append(aus, v)
		}
	}
	slices.SortStableFunc(aus, func(a, b Vorschlag) int {
		if a.Breit != b.Breit {
			if a.Breit {
				return 1
			}
			return -1
		}
		return cmp.Compare(len(b.Treffer), len(a.Treffer))
	})
	return aus
}
