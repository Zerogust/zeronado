package betrug

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"testing"
	"time"
)

// Messung von Hand: BETRUG_LISTE=datei BETRUG_TEIL=0|1|"" go test -run Messung -v
func TestMessung(t *testing.T) {
	d := os.Getenv("BETRUG_LISTE")
	if d == "" {
		t.Skip("nur von Hand")
	}
	f, err := os.Open(d)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	teil := os.Getenv("BETRUG_TEIL")
	n, zeile, h, b := 0, 0, 0, 0
	aus, _ := os.Create(d + ".treffer" + teil)
	defer aus.Close()
	for s := bufio.NewScanner(f); s.Scan(); {
		if s.Text() == "" || s.Text()[0] == '#' {
			continue
		}
		if zeile++; teil != "" && fmt.Sprint(zeile%2) != teil {
			continue
		}
		n++
		if x, ok := Pruefe(s.Text()); ok {
			if x.Stufe == StufeHinweis {
				h++
			} else {
				b++
			}
			fmt.Fprintf(aus, "%d\t%s\t%d\t%s\t%s\t%v\n", zeile, s.Text(), x.Punkte, x.Stufe, x.Marke, x.Merkmale)
		}
	}
	t.Logf("%d Domains, %d Hinweise, %d blockiert", n, h, b)
}

// Lädt einmal wirklich von HaGeZi: BETRUG_NETZ=1 go test -run EchteQuelle -v
func TestEchteQuelle(t *testing.T) {
	if os.Getenv("BETRUG_NETZ") == "" {
		t.Skip("nur von Hand")
	}
	x, err := NeuerSchutz(t.TempDir(), http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	if err := x.Setze(Vorgabe()); err != nil {
		t.Fatal(err)
	}
	var m runtime.MemStats
	for i := range 2 { // beim zweiten Mal antwortet der Server mit 304
		x.neue.jetzt = func() time.Time { return time.Now().Add(time.Duration(i) * 25 * time.Hour) }
		start := time.Now()
		if err := x.Erneuere(context.Background()); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&m)
		t.Logf("%v, %+v, vom System geholt %d MB", time.Since(start).Round(time.Millisecond), x.Quellen()[0], m.Sys>>20)
	}
}
