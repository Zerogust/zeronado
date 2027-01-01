package importe

import (
	"encoding/binary"
	"errors"
	"math"
	"strings"
)

// Kleiner Leser für SQLite-Dateien: nur ganze Tabellen mit Zeilennummer, keine
// Indizes, kein Journal, kein SQL. Mehr braucht die gravity.db einer Sicherung
// nicht, denn Pi-hole legt dort alle Tabellen mit "CREATE TABLE … AS SELECT" an.
// Aufbau: https://www.sqlite.org/fileformat2.html
type sqlite struct {
	roh   []byte
	seite int // Seitengröße
	nutz  int // davon nutzbar
	// rest begrenzt, wie viel alle Zeilen zusammen ergeben dürfen. Eine echte
	// Tabelle ist nie größer als ihre Datei, eine präparierte könnte dieselben
	// Seiten beliebig oft nennen.
	rest int
}

type tabelle struct {
	wurzel  int
	spalten []string
}

var errSQLite = errors.New("die Datenbank ist beschädigt oder hat ein unbekanntes Format")

func oeffneSQLite(roh []byte) (*sqlite, error) {
	if len(roh) < 512 || string(roh[:16]) != "SQLite format 3\x00" {
		return nil, errSQLite
	}
	s := &sqlite{roh: roh, seite: int(binary.BigEndian.Uint16(roh[16:]))}
	if s.seite == 1 {
		s.seite = 65536
	}
	s.nutz = s.seite - int(roh[20])
	// 56: Zeichensatz, 1 ist UTF-8. Eine leere Datenbank hat dort 0.
	if s.seite < 512 || s.seite&(s.seite-1) != 0 || s.nutz < 480 || binary.BigEndian.Uint32(roh[56:]) > 1 {
		return nil, errSQLite
	}
	return s, nil
}

// tabellen liest das Verzeichnis (sqlite_schema: type, name, tbl_name,
// rootpage, sql) auf der ersten Seite.
func (s *sqlite) tabellen() (map[string]tabelle, error) {
	t := map[string]tabelle{}
	err := s.zeilen(1, func(_ int64, w []any) bool {
		if len(w) < 5 || w[0] != "table" {
			return true
		}
		name, _ := w[1].(string)
		wurzel, _ := w[3].(int64)
		sql, _ := w[4].(string)
		if wurzel > 0 && wurzel <= math.MaxInt32 {
			t[name] = tabelle{int(wurzel), spalten(sql)}
		}
		return len(t) < 1000
	})
	return t, err
}

// spalten holt die Spaltennamen aus CREATE TABLE.
func spalten(sql string) (namen []string) {
	i, j := strings.IndexByte(sql, '('), strings.LastIndexByte(sql, ')')
	if i < 0 || j < i {
		return nil
	}
	sql = sql[i+1 : j]
	tiefe, start := 0, 0
	nimm := func(teil string) {
		f := strings.Fields(teil)
		if len(f) == 0 {
			return
		}
		switch n := strings.ToLower(strings.Trim(f[0], "\"`[]")); {
		case strings.HasPrefix(n, "unique("), strings.HasPrefix(n, "check("), n == "unique", n == "primary", n == "foreign", n == "check", n == "constraint":
		default:
			namen = append(namen, n)
		}
	}
	for k := range len(sql) {
		switch sql[k] {
		case '(':
			tiefe++
		case ')':
			tiefe--
		case ',':
			if tiefe == 0 {
				nimm(sql[start:k])
				start = k + 1
			}
		}
	}
	nimm(sql[start:])
	return namen
}

// zeilen ruft f für jede Zeile der Tabelle auf, bis f false liefert.
func (s *sqlite) zeilen(wurzel int, f func(nr int64, werte []any) bool) error {
	s.rest = len(s.roh)
	_, err := s.baum(wurzel, map[int]bool{}, 0, f)
	return err
}

func (s *sqlite) blatt(nr int) ([]byte, error) {
	if nr < 1 || nr > len(s.roh)/s.seite {
		return nil, errSQLite
	}
	return s.roh[(nr-1)*s.seite : nr*s.seite], nil
}

func (s *sqlite) baum(nr int, besucht map[int]bool, tiefe int, f func(int64, []any) bool) (weiter bool, err error) {
	b, err := s.blatt(nr)
	if err != nil || besucht[nr] || tiefe > 30 {
		return false, errSQLite
	}
	besucht[nr] = true
	kopf := 0
	if nr == 1 {
		kopf = 100 // davor steht der Dateikopf
	}
	art, zahl := b[kopf], int(binary.BigEndian.Uint16(b[kopf+3:]))
	innen := art == 0x05
	if !innen && art != 0x0d {
		return false, errSQLite // ein Index oder eine Tabelle ohne Zeilennummern
	}
	zeiger := kopf + 8
	if innen {
		zeiger += 4
	}
	if zeiger+2*zahl > s.nutz {
		return false, errSQLite
	}
	for i := range zahl {
		p := int(binary.BigEndian.Uint16(b[zeiger+2*i:]))
		if p+4 > s.nutz {
			return false, errSQLite
		}
		if innen {
			if weiter, err := s.baum(int(binary.BigEndian.Uint32(b[p:])), besucht, tiefe+1, f); err != nil || !weiter {
				return false, err
			}
			continue
		}
		id, inhalt, err := s.zelle(b[p:s.nutz])
		if err != nil {
			return false, err
		}
		werte, err := satz(inhalt)
		if err != nil {
			return false, err
		}
		if !f(id, werte) {
			return false, nil
		}
	}
	if innen {
		return s.baum(int(binary.BigEndian.Uint32(b[kopf+8:])), besucht, tiefe+1, f)
	}
	return true, nil
}

// zelle liefert Nummer und Inhalt einer Zeile, auch wenn der auf Folgeseiten
// weitergeht.
func (s *sqlite) zelle(b []byte) (int64, []byte, error) {
	laenge, n := varint(b)
	id, m := varint(b[n:])
	b = b[n+m:]
	if n == 0 || m == 0 || laenge > uint64(s.rest) {
		return 0, nil, errSQLite
	}
	p := int(laenge)
	s.rest -= p
	lokal := p
	if p > s.nutz-35 {
		klein := (s.nutz-12)*32/255 - 23
		if lokal = klein + (p-klein)%(s.nutz-4); lokal > s.nutz-35 {
			lokal = klein
		}
	}
	if lokal == p {
		if p > len(b) {
			return 0, nil, errSQLite
		}
		return int64(id), b[:p], nil
	}
	if lokal+4 > len(b) {
		return 0, nil, errSQLite
	}
	aus, naechste := append(make([]byte, 0, p), b[:lokal]...), binary.BigEndian.Uint32(b[lokal:])
	for len(aus) < p {
		x, err := s.blatt(int(naechste))
		if err != nil {
			return 0, nil, err
		}
		naechste = binary.BigEndian.Uint32(x)
		aus = append(aus, x[4:4+min(p-len(aus), s.nutz-4)]...)
	}
	return int64(id), aus, nil
}

// satz zerlegt eine Zeile in nil, int64, float64, string und []byte.
func satz(b []byte) ([]any, error) {
	kopf, n := varint(b)
	if n == 0 || kopf > uint64(len(b)) || kopf < uint64(n) {
		return nil, errSQLite
	}
	arten, daten := b[n:kopf], b[kopf:]
	var werte []any
	for len(arten) > 0 {
		art, n := varint(arten)
		if n == 0 || len(werte) >= 100 {
			return nil, errSQLite
		}
		arten = arten[n:]
		laenge := uint64(0)
		switch {
		case art <= 4:
			laenge = art
		case art == 5:
			laenge = 6
		case art == 6, art == 7:
			laenge = 8
		case art == 10, art == 11:
			return nil, errSQLite
		case art >= 12:
			laenge = (art - 12) / 2
		}
		if laenge > uint64(len(daten)) {
			return nil, errSQLite
		}
		roh := daten[:laenge]
		daten = daten[laenge:]
		switch {
		case art == 0:
			werte = append(werte, nil)
		case art == 7:
			werte = append(werte, math.Float64frombits(binary.BigEndian.Uint64(roh)))
		case art == 8, art == 9:
			werte = append(werte, int64(art-8))
		case art < 7:
			z := int64(int8(roh[0])) // das Vorzeichen steckt im ersten Byte
			for _, c := range roh[1:] {
				z = z<<8 | int64(c)
			}
			werte = append(werte, z)
		case art%2 == 1:
			werte = append(werte, string(roh))
		default:
			werte = append(werte, roh)
		}
	}
	return werte, nil
}

// varint liest eine Zahl mit 1 bis 9 Bytes, das höchste Bit zeigt "geht
// weiter". Ist b zu kurz, liefert sie 0 Bytes.
func varint(b []byte) (w uint64, n int) {
	for i := range min(len(b), 9) {
		if i == 8 {
			return w<<8 | uint64(b[i]), 9
		}
		w = w<<7 | uint64(b[i]&0x7f)
		if b[i] < 0x80 {
			return w, i + 1
		}
	}
	return 0, 0
}
