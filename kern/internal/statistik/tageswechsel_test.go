package statistik

import (
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dnsblocker/internal/dnsdienst"
)

func anfragen(a *Auswertung, id string) (n uint32) {
	if a == nil || a.Geraete[id] == nil {
		return 0
	}
	for _, z := range a.Geraete[id].Abschnitte {
		for _, w := range z.W {
			n += w
		}
	}
	return n
}

// Eine Anfrage beginnt vor Mitternacht und ist erst danach beantwortet. Der
// fertige Vortag darf dabei nicht verloren gehen.
func TestSpaeteAntwort(t *testing.T) {
	uhr := time.Date(2026, 12, 30, 23, 59, 59, 0, time.Local)
	s, err := Oeffne(t.TempDir(), func() time.Time { return uhr })
	if err != nil {
		t.Fatal(err)
	}
	e := func(z time.Time) dnsdienst.Eintrag {
		return dnsdienst.Eintrag{Zeit: z, ID: "a", Domain: "x.example", Typ: "A", Weg: dnsdienst.WegSelbst}
	}
	for range 1000 {
		s.Nimm(e(uhr))
	}
	spaet := e(uhr.Add(900 * time.Millisecond))
	uhr = uhr.Add(1100 * time.Millisecond)
	s.Nimm(e(uhr))
	s.Nimm(spaet)
	s.Nimm(e(uhr))
	h := s.Werte(1)
	if n := anfragen(h, "a"); h.Datum != "2026-12-31" || n != 3 {
		t.Errorf("heute %s: %d statt 3", h.Datum, n)
	}
	if w := h.Geraete["a"].Abschnitte; w[0].W[2] != 3 {
		t.Errorf("späte Antwort steht in einer Stunde, die noch kommt: %+v", w)
	}
	if n := anfragen(s.lies("2026-12-30"), "a"); n != 1000 {
		t.Errorf("gestern: %d statt 1000", n)
	}
	if w := s.Werte(7).Geraete["a"].Abschnitte; w[5].W[2] != 1000 || w[6].W[2] != 3 {
		t.Errorf("7 Tage: %+v", w)
	}

	// Ging die Uhr vor und wird gestellt, zählt der richtige Tag weiter.
	uhr = uhr.AddDate(0, 0, 5)
	s.Nimm(e(uhr))
	uhr = uhr.AddDate(0, 0, -5)
	s.Nimm(e(uhr))
	if h := s.Werte(1); h.Datum != "2026-12-31" || anfragen(h, "a") != 4 {
		t.Errorf("nach dem Stellen der Uhr: %s %d", h.Datum, anfragen(h, "a"))
	}
}

// Erfundene oder ständig neue Adressen dürfen den Speicher nicht füllen.
func TestObergrenzeGeraete(t *testing.T) {
	jetzt := time.Now()
	s, err := Oeffne(t.TempDir(), func() time.Time { return jetzt })
	if err != nil {
		t.Fatal(err)
	}
	nimm := func(id string) {
		s.Nimm(dnsdienst.Eintrag{Zeit: jetzt, ID: id, Domain: "x.example", Typ: "A", Weg: dnsdienst.WegBlockiert})
	}
	for i := range maxGeraete + 500 {
		nimm(fmt.Sprintf("fd00::%x", i+1))
	}
	nimm("mia") // angelegte Geräte zählen immer einzeln
	h := s.Heute()
	if len(h) != maxGeraete+2 || h[Sonstige] != (Summe{500, 500}) || h["mia"] != (Summe{1, 1}) {
		t.Errorf("%d Geräte, sonstige %+v, mia %+v", len(h), h[Sonstige], h["mia"])
	}
}

// Während einer Auswertung und des Sicherns zählt es weiter, und um Mitternacht
// geht nichts verloren.
func TestGleichzeitig(t *testing.T) {
	var versatz atomic.Int64
	beginn := time.Date(2026, 12, 30, 23, 0, 0, 0, time.Local)
	s, err := Oeffne(t.TempDir(), func() time.Time { return beginn.Add(time.Duration(versatz.Load())) })
	if err != nil {
		t.Fatal(err)
	}
	ende := make(chan struct{})
	var neben, zaehler sync.WaitGroup
	for _, f := range []func(){func() { s.Werte(1) }, func() { s.Werte(7) }, s.Sichere, func() { s.Heute() }} {
		neben.Go(func() {
			for {
				select {
				case <-ende:
					return
				default:
					f()
				}
			}
		})
	}
	const je = 4000
	for g := range 4 {
		zaehler.Go(func() {
			for i := range je {
				if g == 0 && i == je/2 {
					versatz.Store(int64(2 * time.Hour))
				}
				s.Nimm(dnsdienst.Eintrag{Zeit: s.Jetzt(), ID: fmt.Sprint(g), Domain: fmt.Sprintf("n%d.example", i), Typ: "A", Weg: dnsdienst.WegSelbst})
			}
		})
	}
	zaehler.Wait()
	close(ende)
	neben.Wait()
	s.Sichere()
	n := uint32(0)
	for g := range 4 {
		n += anfragen(s.lies("2026-12-30"), fmt.Sprint(g)) + anfragen(s.lies("2026-12-31"), fmt.Sprint(g))
	}
	if n != 4*je {
		t.Errorf("%d statt %d Anfragen", n, 4*je)
	}
}

func gross(tb testing.TB) *Statistik {
	s, err := Oeffne(tb.TempDir(), time.Now)
	if err != nil {
		tb.Fatal(err)
	}
	jetzt := time.Now()
	for g := range 30 {
		for d := range 3000 {
			s.Nimm(dnsdienst.Eintrag{Zeit: jetzt, ID: fmt.Sprint("g", g), Domain: fmt.Sprintf("name%d.beispiel%d.example", d, d%500), Typ: "A", Weg: dnsdienst.WegSelbst, Kategorie: "Streaming", Dienst: "X"})
		}
	}
	return s
}

func BenchmarkWerteHeute(b *testing.B) {
	s := gross(b)
	b.ReportAllocs()
	for b.Loop() {
		s.Werte(1)
	}
}

func BenchmarkHeute(b *testing.B) {
	s := gross(b)
	b.ReportAllocs()
	for b.Loop() {
		s.Heute()
	}
}

// BenchmarkNimmDabei misst, wie lange eine Anfrage höchstens auf eine
// gleichzeitige Auswertung wartet.
func BenchmarkNimmDabei(b *testing.B) {
	for _, f := range []struct {
		name string
		tut  func(*Statistik)
	}{
		{"nichts", func(*Statistik) { time.Sleep(20 * time.Millisecond) }},
		{"Werte heute", func(s *Statistik) { s.Werte(1) }},
		{"Sichere", func(s *Statistik) { s.Sichere() }},
		{"Werte 30 Tage", func(s *Statistik) { s.Werte(30) }},
	} {
		b.Run(f.name, func(b *testing.B) {
			s := gross(b)
			s.Sichere()
			roh := s.datei(b)
			for i := 1; i < 30; i++ {
				s.schreibe(time.Now().AddDate(0, 0, -i).Format(datum), roh)
			}
			e := dnsdienst.Eintrag{Zeit: time.Now(), ID: "g1", Domain: "name5.beispiel5.example", Typ: "A", Weg: dnsdienst.WegSelbst, Kategorie: "Streaming"}
			var alle []time.Duration
			for b.Loop() {
				fertig := make(chan struct{})
				go func() { f.tut(s); close(fertig) }()
				for laeuft := true; laeuft; {
					select {
					case <-fertig:
						laeuft = false
					default:
						e.Zeit = time.Now()
						s.Nimm(e)
						alle = append(alle, time.Since(e.Zeit))
						time.Sleep(20 * time.Microsecond)
					}
				}
			}
			slices.Sort(alle)
			b.ReportMetric(float64(alle[len(alle)*99/100].Microseconds()), "µs-p99")
			b.ReportMetric(float64(alle[len(alle)-1].Microseconds()), "µs-längste-Wartezeit")
		})
	}
}
