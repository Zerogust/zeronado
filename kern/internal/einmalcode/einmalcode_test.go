package einmalcode

import (
	"bytes"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

var rfc = []byte("12345678901234567890")

// Testwerte aus RFC 4226, Anhang D.
func TestRFC4226(t *testing.T) {
	t.Parallel()
	for i, soll := range []string{"755224", "287082", "359152", "969429", "338314", "254676", "287922", "162583", "399871", "520489"} {
		if ist := hotp(rfc, uint64(i), 6); ist != soll {
			t.Errorf("Zähler %d: %s statt %s", i, ist, soll)
		}
	}
}

// Testwerte aus RFC 6238, Anhang B, für SHA-1.
func TestRFC6238(t *testing.T) {
	t.Parallel()
	for _, f := range []struct {
		zeit int64
		code string
	}{{59, "94287082"}, {1111111109, "07081804"}, {1111111111, "14050471"}, {1234567890, "89005924"}, {2000000000, "69279037"}, {20000000000, "65353130"}} {
		jetzt := time.Unix(f.zeit, 0)
		if ist := hotp(rfc, uint64(zaehler(jetzt)), 8); ist != f.code {
			t.Errorf("%d: %s statt %s", f.zeit, ist, f.code)
		}
		// Sechs Stellen sind die letzten sechs.
		if z, ok := Pruefe(base.EncodeToString(rfc), f.code[2:], jetzt, 0); !ok || z != f.zeit/30 {
			t.Errorf("%d: nicht angenommen", f.zeit)
		}
	}
}

func TestFensterUndEinmal(t *testing.T) {
	t.Parallel()
	g := Geheimnis()
	schluessel, err := base.DecodeString(g)
	if err != nil || len(schluessel) != 20 {
		t.Fatal(g, err)
	}
	jetzt := time.Unix(1_800_000_015, 0)
	z := zaehler(jetzt)
	for ab, soll := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		if n, ok := Pruefe(g, hotp(schluessel, uint64(z+ab), 6), jetzt, 0); ok != soll || ok && n != z+ab {
			t.Errorf("%d Schritte daneben: %v", ab, ok)
		}
	}
	code := hotp(schluessel, uint64(z), 6)
	if n, ok := Pruefe(g, " "+code[:3]+" "+code[3:], jetzt, z-1); !ok || n != z {
		t.Error("mit Leerzeichen abgelehnt")
	}
	if _, ok := Pruefe(g, code, jetzt, z); ok {
		t.Error("zweimal angenommen")
	}
	for _, c := range []string{"", "12345", "1234567", "abcdef", code + "0"} {
		if _, ok := Pruefe(g, c, jetzt, 0); ok {
			t.Errorf("%q angenommen", c)
		}
	}
	if _, ok := Pruefe("", hotp(nil, uint64(z), 6), jetzt, 0); ok {
		t.Error("leeres Geheimnis angenommen")
	}
}

func TestNotfallcodes(t *testing.T) {
	t.Parallel()
	c := Notfallcodes()
	if len(c) != 10 || len(c[0]) != 19 {
		t.Fatal(c)
	}
	alle := slices.Clone(c)
	slices.Sort(alle)
	if len(slices.Compact(alle)) != 10 {
		t.Error("doppelt")
	}
	if NotfallHash(c[0]) != NotfallHash(" "+strings.ToLower(strings.ReplaceAll(c[0], "-", " "))) || NotfallHash(c[0]) == NotfallHash(c[1]) {
		t.Error("Hash passt nicht zur Schreibweise")
	}
}

func TestAdresse(t *testing.T) {
	t.Parallel()
	a := Adresse("DNS-Blocker", "Jörg: Müller & Co@dns.home", "ABC")
	u, err := url.Parse(a)
	if err != nil || u.Scheme != "otpauth" || u.Host != "totp" || u.Path != "/DNS-Blocker:Jörg  Müller & Co@dns.home" || u.Query().Get("secret") != "ABC" || u.Query().Get("issuer") != "DNS-Blocker" {
		t.Errorf("%s: %v", a, err)
	}
	if a := Adresse("DNS-Blocker", strings.Repeat("😀", 100), Geheimnis()); len(a) > maxAdresse {
		t.Errorf("%d Zeichen", len(a))
	} else if _, err := QR(a); err != nil {
		t.Error(err)
	}
}

// Beispiel aus ISO/IEC 18004, Anhang I: Prüfbytes für "01234567", Version 1-M.
func TestPruefbytes(t *testing.T) {
	t.Parallel()
	d := []byte{0x10, 0x20, 0x0c, 0x56, 0x61, 0x80, 0xec, 0x11, 0xec, 0x11, 0xec, 0x11, 0xec, 0x11, 0xec, 0x11}
	if p := pruefung(d, 10); !bytes.Equal(p, []byte{0xa5, 0x24, 0xd4, 0xc1, 0xed, 0x36, 0xc7, 0x87, 0x2c, 0x55}) {
		t.Errorf("% x", p)
	}
}

// Feste Werte aus den Tabellen der Norm.
func TestTabellen(t *testing.T) {
	t.Parallel()
	if formatBits(5) != 0b100000011001110 || versionBits(7) != 0b000111110010010100 {
		t.Errorf("Format %015b, Version %018b", formatBits(5), versionBits(7))
	}
	for v, soll := range map[int][]int{1: nil, 2: {6, 18}, 6: {6, 34}, 7: {6, 22, 38}, 10: {6, 28, 50}, 14: {6, 26, 46, 66}, 15: {6, 26, 48, 70}} {
		if ist := ausrichtung(v); !slices.Equal(ist, soll) {
			t.Errorf("Ausrichtung %d: %v", v, ist)
		}
	}
	// Höchste Zahl von Bytes je Version bei Fehlerkorrektur M.
	for i, soll := range []int{14, 26, 42, 62, 84, 106, 122, 152, 180, 213, 251, 287, 331, 362, 412} {
		if ist := (8*datenBytes(i+1) - 4 - laengenBits(i+1)) / 8; ist != soll {
			t.Errorf("Version %d: %d Bytes statt %d", i+1, ist, soll)
		}
	}
}

// lies liest ein Bild so, wie es ein Lesegerät täte: Maske aus den
// Formatangaben, Blöcke entflechten, Prüfsummen nachrechnen.
func lies(t *testing.T, q *bild) string {
	t.Helper()
	b := 0
	for i := range 8 {
		if q.an[8][q.n-1-i] {
			b |= 1 << i
		}
	}
	for i := 8; i < 15; i++ {
		if q.an[q.n-15+i][8] {
			b |= 1 << i
		}
	}
	maske := slices.IndexFunc([]int{0, 1, 2, 3, 4, 5, 6, 7}, func(m int) bool { return formatBits(m) == b })
	if maske < 0 {
		t.Fatalf("Formatangabe %015b unbekannt", b)
	}
	v := (q.n - 17) / 4
	roh := make([]byte, alleBytes(v)+1)
	i := 0
	q.felder(func(x, y int) {
		if q.an[y][x] != masken[maske](x, y) {
			roh[i/8] |= 1 << (7 - i%8)
		}
		i++
	})
	if i/8 != alleBytes(v) {
		t.Fatalf("Version %d: Platz für %d Bytes statt %d", v, i/8, alleBytes(v))
	}
	zahl, kurz := bloecke[v], datenBytes(v)/bloecke[v]
	lange := datenBytes(v) % zahl
	d := make([][]byte, zahl)
	n := 0
	for s := range kurz + 1 {
		for k := range zahl {
			if s < kurz || k >= zahl-lange {
				d[k] = append(d[k], roh[n])
				n++
			}
		}
	}
	var daten []byte
	for k := range zahl {
		daten = append(daten, d[k]...)
		block := slices.Clone(d[k])
		for s := range pruefBytes[v] {
			block = append(block, roh[n+s*zahl+k])
		}
		// Ein gültiger Block hat Nullstellen bei allen Potenzen von 2.
		for p, w := 0, byte(1); p < pruefBytes[v]; p, w = p+1, mal(w, 2) {
			summe := byte(0)
			for _, x := range block {
				summe = mal(summe, w) ^ x
			}
			if summe != 0 {
				t.Fatalf("Version %d, Block %d: Prüfbytes falsch", v, k)
			}
		}
	}
	hole := func(ab, bits int) (w int) {
		for i := ab; i < ab+bits; i++ {
			w = w<<1 | int(daten[i/8]>>(7-i%8)&1)
		}
		return w
	}
	if hole(0, 4) != 4 {
		t.Fatal("falsche Kennung")
	}
	l := laengenBits(v)
	aus := make([]byte, hole(4, l))
	for i := range aus {
		aus[i] = byte(hole(4+l+8*i, 8))
	}
	return string(aus)
}

func TestQRLesbar(t *testing.T) {
	t.Parallel()
	versionen := map[int]bool{}
	for n := 1; n <= 412; n++ {
		text := strings.Repeat("otpauth://totp/ä?x=0987654321&", 14)[:n]
		q, err := kodiere([]byte(text))
		if err != nil {
			t.Fatal(n, err)
		}
		versionen[q.version] = true
		if ist := lies(t, q); ist != text {
			t.Fatalf("%d Bytes: %q", n, ist)
		}
	}
	if len(versionen) != maxVersion {
		t.Errorf("nur %d Versionen geprüft", len(versionen))
	}
	if _, err := QR(strings.Repeat("x", 413)); err == nil {
		t.Error("zu langer Text angenommen")
	}
	s, err := QR(`<script>"&`)
	if err != nil || strings.Contains(s, "script") || !strings.HasPrefix(s, "<svg ") {
		t.Errorf("%.80s %v", s, err)
	}
}
