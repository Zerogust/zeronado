package betrug

import (
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/text/unicode/norm"
)

// zwillinge sind fremde Schriftzeichen, die wie lateinische aussehen. Akzente
// entfernt norm.NFKD, sie stehen deshalb nicht hier.
var zwillinge = func() map[rune]byte {
	m := map[rune]byte{}
	for ziel, z := range map[byte]string{
		'a': "аαɑ", 'b': "Ььβ", 'c': "сϲ", 'd': "ԁɗđ", 'e': "еєε", 'f': "ƒ", 'g': "ɡԍ", 'h': "һհ",
		'i': "іıɩι", 'j': "јϳ", 'k': "кκ", 'l': "ӏłⅼ", 'm': "мⅿ", 'n': "пոη", 'o': "оοօøσ", 'p': "рρ",
		'q': "ԛ", 'r': "гɾ", 's': "ѕʂ", 't': "тτŧ", 'u': "υսц", 'v': "νѵ", 'w': "ԝωш", 'x': "хχ", 'y': "уүγ", 'z': "ʐƶ",
	} {
		for _, r := range z {
			m[r] = ziel
		}
	}
	return m
}()

// klar führt vom Schein eines Reizworts zurück zum lesbaren Wort.
var klar = func() map[string]string {
	m := map[string]string{}
	for _, r := range reizworte {
		for _, w := range strings.Fields(r.worte) {
			m[schein(w)] = w
		}
	}
	return m
}()

// lesbar löst Punycode auf. Was sich nicht auflösen lässt, bleibt stehen.
func lesbar(s string) string {
	if u, err := idna.Punycode.ToUnicode(s); err == nil {
		return u
	}
	return s
}

// schein führt gleich aussehende Zeichen auf eines zurück. Zwei Namen mit
// demselben Schein sind auf den ersten Blick kaum zu unterscheiden.
func schein(s string) string {
	ascii := true
	for i := range len(s) {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if !ascii {
		s = norm.NFKD.String(s)
	}
	var fest [64]byte
	b := fest[:0]
	for _, r := range s {
		c := byte(r)
		if r >= 0x80 {
			if r >= 0x300 && r <= 0x36f {
				continue // Akzent
			}
			var da bool
			if c, da = zwillinge[r]; !da {
				c = '?'
			}
		}
		switch c {
		case '0':
			c = 'o'
		case '1', 'i', '|':
			c = 'l'
		case '3':
			c = 'e'
		case '4':
			c = 'a'
		case '5':
			c = 's'
		case 'n':
			if n := len(b); n > 0 && b[n-1] == 'r' {
				b[n-1] = 'm'
				continue
			}
		case 'v':
			if n := len(b); n > 0 && b[n-1] == 'v' {
				b[n-1] = 'w'
				continue
			}
		}
		b = append(b, c)
	}
	return string(b)
}

// einFehler meldet, ob sich a und b um genau ein eingefügtes, fehlendes,
// ersetztes oder mit dem Nachbarn vertauschtes Zeichen unterscheiden.
func einFehler(a, b string) bool {
	// Der erste Buchstabe stimmt bei Tippfehlern fast immer, bei fremden Namen nicht.
	if d := len(a) - len(b); d < -1 || d > 1 || a == "" || b == "" || a[0] != b[0] {
		return false
	}
	for a != "" && b != "" && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for a != "" && b != "" && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	switch {
	case len(a)+len(b) == 1, len(a) == 1 && len(b) == 1:
		return true
	case len(a) == 2 && len(b) == 2:
		return a[0] == b[1] && a[1] == b[0]
	}
	return false
}
