package einmalcode

import (
	"errors"
	"fmt"
	"strings"
)

// Der QR-Code folgt ISO/IEC 18004: Bytes als Inhalt, Fehlerkorrektur M,
// Version 1 bis 15. Das reicht für 412 Bytes.
const maxVersion = 15

// Je Version: Prüfbytes je Block und Zahl der Blöcke bei Fehlerkorrektur M.
var (
	pruefBytes = [maxVersion + 1]int{0, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24}
	bloecke    = [maxVersion + 1]int{0, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10}
)

// bild ist das Muster. fest sind die Felder, die keine Daten tragen.
type bild struct {
	version, n int
	an, fest   [][]bool
}

// QR zeichnet den Text als SVG zum Einsetzen in die Seite, mit weißem Rand,
// damit er auch auf dunklem Grund lesbar ist.
func QR(text string) (string, error) {
	q, err := kodiere([]byte(text))
	if err != nil {
		return "", err
	}
	var p strings.Builder
	for y := range q.n {
		for x := 0; x < q.n; x++ {
			ab := x
			for x < q.n && q.an[y][x] {
				x++
			}
			if x > ab {
				fmt.Fprintf(&p, "M%d %dh%dv1h-%dz", ab+4, y+4, x-ab, x-ab)
			}
		}
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges" role="img" aria-label="QR-Code"><path fill="#fff" d="M0 0h%dv%dH0z"/><path fill="#000" d="%s"/></svg>`, q.n+8, q.n+8, q.n+8, q.n+8, p.String()), nil
}

// alleBytes ist der Platz für Daten und Prüfbytes zusammen.
func alleBytes(v int) int {
	r := (16*v+128)*v + 64
	if v >= 2 {
		a := v/7 + 2
		r -= (25*a-10)*a - 55
		if v >= 7 {
			r -= 36
		}
	}
	return r / 8
}

func datenBytes(v int) int { return alleBytes(v) - pruefBytes[v]*bloecke[v] }

func laengenBits(v int) int {
	if v < 10 {
		return 8
	}
	return 16
}

func kodiere(text []byte) (*bild, error) {
	for v := 1; v <= maxVersion; v++ {
		if 4+laengenBits(v)+8*len(text) > 8*datenBytes(v) {
			continue
		}
		q := neuesBild(v)
		q.lege(mitPruefung(v, packe(v, text)))
		q.waehleMaske()
		return q, nil
	}
	return nil, errors.New("Text zu lang für den QR-Code")
}

// packe schreibt Kennung, Länge und Inhalt und füllt den Rest auf.
func packe(v int, text []byte) []byte {
	aus := make([]byte, datenBytes(v))
	n := 0
	schreibe := func(wert, bits int) {
		for i := bits - 1; i >= 0; i-- {
			aus[n/8] |= byte(wert>>i&1) << (7 - n%8)
			n++
		}
	}
	schreibe(4, 4)
	schreibe(len(text), laengenBits(v))
	for _, b := range text {
		schreibe(int(b), 8)
	}
	// Bis zu vier Nullen beenden den Text, danach geht es am Byte weiter.
	n = min(n+4, 8*len(aus))
	for i, f := (n+7)/8, byte(0xec); i < len(aus); i, f = i+1, f^0xec^0x11 {
		aus[i] = f
	}
	return aus
}

// mal rechnet im Körper GF(2^8) mit dem Polynom 0x11d.
func mal(a, b byte) byte {
	r := 0
	for i := 7; i >= 0; i-- {
		r = r<<1 ^ r>>7*0x11d
		r ^= int(b>>i&1) * int(a)
	}
	return byte(r)
}

// pruefung liefert n Prüfbytes nach Reed-Solomon.
func pruefung(daten []byte, n int) []byte {
	g := make([]byte, n) // Generatorpolynom ohne die führende 1
	g[n-1] = 1
	w := byte(1)
	for range n {
		for j := range g {
			g[j] = mal(g[j], w)
			if j+1 < n {
				g[j] ^= g[j+1]
			}
		}
		w = mal(w, 2)
	}
	rest := make([]byte, n)
	for _, b := range daten {
		f := b ^ rest[0]
		copy(rest, rest[1:])
		rest[n-1] = 0
		for i := range rest {
			rest[i] ^= mal(g[i], f)
		}
	}
	return rest
}

// mitPruefung teilt in Blöcke und verschränkt sie. Die hinteren Blöcke sind,
// wenn es nicht aufgeht, ein Byte länger.
func mitPruefung(v int, daten []byte) []byte {
	zahl, kurz := bloecke[v], len(daten)/bloecke[v]
	kurze := zahl - len(daten)%zahl
	var d, p [][]byte
	for i := range zahl {
		n := kurz
		if i >= kurze {
			n++
		}
		d, p = append(d, daten[:n]), append(p, pruefung(daten[:n], pruefBytes[v]))
		daten = daten[n:]
	}
	aus := make([]byte, 0, alleBytes(v))
	for _, teil := range [][][]byte{d, p} {
		for i := range kurz + pruefBytes[v] {
			for _, b := range teil {
				if i < len(b) {
					aus = append(aus, b[i])
				}
			}
		}
	}
	return aus
}

func neuesBild(v int) *bild {
	q := &bild{version: v, n: 17 + 4*v}
	for range q.n {
		q.an, q.fest = append(q.an, make([]bool, q.n)), append(q.fest, make([]bool, q.n))
	}
	for i := range q.n {
		q.setze(6, i, i%2 == 0)
		q.setze(i, 6, i%2 == 0)
	}
	quadrat := func(x, y, r int, dunkel func(abstand int) bool) {
		for dy := -r; dy <= r; dy++ {
			for dx := -r; dx <= r; dx++ {
				if x+dx >= 0 && x+dx < q.n && y+dy >= 0 && y+dy < q.n {
					q.setze(x+dx, y+dy, dunkel(max(dx, -dx, dy, -dy)))
				}
			}
		}
	}
	for _, e := range [][2]int{{3, 3}, {q.n - 4, 3}, {3, q.n - 4}} {
		quadrat(e[0], e[1], 4, func(a int) bool { return a != 2 && a != 4 })
	}
	orte := ausrichtung(v)
	for i, x := range orte {
		for j, y := range orte {
			letzte := len(orte) - 1
			if i == 0 && j == 0 || i == 0 && j == letzte || i == letzte && j == 0 {
				continue // dort sitzen die großen Ecken
			}
			quadrat(x, y, 2, func(a int) bool { return a != 1 })
		}
	}
	q.format(0) // Plätze vormerken
	if v >= 7 {
		b := versionBits(v)
		for i := range 18 {
			an, x, y := b>>i&1 == 1, q.n-11+i%3, i/3
			q.setze(x, y, an)
			q.setze(y, x, an)
		}
	}
	return q
}

func ausrichtung(v int) []int {
	if v == 1 {
		return nil
	}
	zahl := v/7 + 2
	weite := (v*4 + zahl*2 + 1) / (zahl*2 - 2) * 2
	aus := make([]int, zahl)
	aus[0] = 6
	for i, p := zahl-1, 4*v+10; i > 0; i, p = i-1, p-weite {
		aus[i] = p
	}
	return aus
}

func (q *bild) setze(x, y int, an bool) { q.an[y][x], q.fest[y][x] = an, true }

func formatBits(maske int) int {
	d := maske // Fehlerkorrektur M hat die Kennung 00
	r := d
	for range 10 {
		r = r<<1 ^ r>>9*0x537
	}
	return (d<<10 | r) ^ 0x5412
}

func versionBits(v int) int {
	r := v
	for range 12 {
		r = r<<1 ^ r>>11*0x1f25
	}
	return v<<12 | r
}

// format schreibt die Angaben zur Maske an beide Stellen.
func (q *bild) format(maske int) {
	b := formatBits(maske)
	an := func(i int) bool { return b>>i&1 == 1 }
	for i := range 6 {
		q.setze(8, i, an(i))
	}
	q.setze(8, 7, an(6))
	q.setze(8, 8, an(7))
	q.setze(7, 8, an(8))
	for i := 9; i < 15; i++ {
		q.setze(14-i, 8, an(i))
	}
	for i := range 8 {
		q.setze(q.n-1-i, 8, an(i))
	}
	for i := 8; i < 15; i++ {
		q.setze(8, q.n-15+i, an(i))
	}
	q.setze(8, q.n-8, true)
}

// felder besucht die Datenfelder in ihrer Reihenfolge: in Doppelspalten von
// rechts nach links, abwechselnd hoch und runter.
func (q *bild) felder(f func(x, y int)) {
	hoch := true
	for rechts := q.n - 1; rechts > 0; rechts -= 2 {
		if rechts == 6 {
			rechts-- // die Taktlinie zählt nicht mit
		}
		for i := range q.n {
			y := i
			if hoch {
				y = q.n - 1 - i
			}
			for x := rechts; x > rechts-2; x-- {
				if !q.fest[y][x] {
					f(x, y)
				}
			}
		}
		hoch = !hoch
	}
}

func (q *bild) lege(daten []byte) {
	i := 0
	q.felder(func(x, y int) {
		if i < 8*len(daten) {
			q.an[y][x] = daten[i/8]>>(7-i%8)&1 == 1
		}
		i++
	})
}

var masken = [8]func(x, y int) bool{
	func(x, y int) bool { return (x+y)%2 == 0 },
	func(_, y int) bool { return y%2 == 0 },
	func(x, _ int) bool { return x%3 == 0 },
	func(x, y int) bool { return (x+y)%3 == 0 },
	func(x, y int) bool { return (x/3+y/2)%2 == 0 },
	func(x, y int) bool { return x*y%2+x*y%3 == 0 },
	func(x, y int) bool { return (x*y%2+x*y%3)%2 == 0 },
	func(x, y int) bool { return ((x+y)%2+x*y%3)%2 == 0 },
}

// maskiere kehrt Felder um. Zweimal angewendet hebt es sich auf.
func (q *bild) maskiere(m int) {
	q.felder(func(x, y int) { q.an[y][x] = q.an[y][x] != masken[m](x, y) })
}

func (q *bild) waehleMaske() {
	beste, wenigste := 0, -1
	for m := range masken {
		q.maskiere(m)
		q.format(m)
		if s := q.strafe(); wenigste < 0 || s < wenigste {
			beste, wenigste = m, s
		}
		q.maskiere(m)
	}
	q.maskiere(beste)
	q.format(beste)
}

// strafe bewertet, wie schwer sich das Bild lesen lässt.
func (q *bild) strafe() (s int) {
	dunkel := 0
	for a := range q.n {
		for _, feld := range []func(i int) bool{
			func(i int) bool { return q.an[a][i] },
			func(i int) bool { return q.an[i][a] },
		} {
			lang, letzte := 0, 0
			for i := range q.n {
				if i > 0 && feld(i) == feld(i-1) {
					lang++
				} else {
					lang = 1
				}
				if lang == 5 {
					s += 3
				} else if lang > 5 {
					s++
				}
				// Sieht aus wie eine der großen Ecken, mit vier hellen daneben.
				letzte = letzte << 1 & 0x7ff
				if feld(i) {
					letzte |= 1
				}
				if i >= 10 && (letzte == 0x5d0 || letzte == 0x05d) {
					s += 40
				}
			}
		}
		for b := range q.n {
			if q.an[a][b] {
				dunkel++
			}
			if a > 0 && b > 0 && q.an[a][b] == q.an[a-1][b] && q.an[a][b] == q.an[a][b-1] && q.an[a][b] == q.an[a-1][b-1] {
				s += 3
			}
		}
	}
	schief := dunkel*20 - q.n*q.n*10
	return s + max(schief, -schief)/(q.n*q.n)*10
}
