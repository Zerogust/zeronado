package zeiten

import (
	"sync"
	"testing"
	"time"
)

// Eine Anfrage beginnt vor Mitternacht und ist erst danach beantwortet.
func TestSpaeteAntwort(t *testing.T) {
	t.Parallel()
	b := buch(t, t.TempDir())
	j := time.Now()
	mitternacht := time.Date(j.Year(), j.Month(), j.Day(), 0, 0, 0, 0, time.Local)
	gestern := mitternacht.AddDate(0, 0, -1)
	mia := func(z time.Time) { b.Nimm(frage("192.168.1.21", "mia", "Streaming", z)) }
	for i := range 90 {
		mia(gestern.Add(time.Duration(i) * time.Minute))
	}
	if err := b.Gib("v", "mia", 15, time.Time{}, gestern.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	mia(mitternacht.Add(time.Second))
	mia(mitternacht.Add(-time.Second))
	mia(mitternacht.Add(time.Minute))
	if n, bon := b.Am("v", "mia", gestern); n != 90 || bon != 15 {
		t.Errorf("gestern: %d Minuten, %d geschenkt", n, bon)
	}
	if n, _, _ := b.Stand("v", "mia", mitternacht); n != 2 {
		t.Errorf("heute: %d statt 2", n)
	}

	// Ging die Uhr vor und wird gestellt, zählt das Konto wieder für heute.
	mia(mitternacht.AddDate(0, 0, 40))
	b.pflege()
	mia(mitternacht.Add(2 * time.Minute))
	if n, _, _ := b.Stand("v", "mia", mitternacht); n == 0 {
		t.Error("nach dem Stellen der Uhr zählt das Konto nicht mehr")
	}
}

// Ist die Platte langsam, laufen die Anfragen trotzdem weiter.
func TestPlatteBremstNicht(t *testing.T) {
	t.Parallel()
	b := buch(t, t.TempDir())
	b.platte.Lock() // Jemand schreibt gerade.
	var gabe sync.WaitGroup
	defer gabe.Wait()
	defer b.platte.Unlock()
	gabe.Go(func() { _ = b.Gib("v", "mia", 15, time.Time{}, time.Now()) })
	fertig := make(chan struct{})
	go func() {
		defer close(fertig)
		for range 1000 {
			b.Nimm(frage("192.168.1.21", "mia", "Streaming", time.Now()))
			b.Stand("v", "mia", time.Now())
			b.Am("v", "mia", time.Now())
		}
	}()
	select {
	case <-fertig:
	case <-time.After(5 * time.Second):
		t.Fatal("Anfragen warten auf die Platte")
	}
}
