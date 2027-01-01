package web

import (
	"runtime"
	"sync"
	"time"
)

// auslastung merkt sich zwei Messpunkte, damit der Wert einen Zeitraum von
// etwa einer Minute beschreibt und nicht nur den Augenblick.
type auslastung struct {
	mu       sync.Mutex
	alt, neu messpunkt
}

type messpunkt struct {
	zeit time.Time
	cpu  time.Duration
}

// prozent ist der Anteil an der ganzen Rechenleistung, -1 heißt unbekannt.
func (a *auslastung) prozent(start time.Time) float64 {
	c, ok := rechenzeit()
	if !ok {
		return -1
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	jetzt := messpunkt{time.Now(), c}
	if a.neu.zeit.IsZero() {
		a.alt, a.neu = messpunkt{zeit: start}, jetzt
	} else if jetzt.zeit.Sub(a.neu.zeit) > time.Minute {
		a.alt, a.neu = a.neu, jetzt
	}
	d := jetzt.zeit.Sub(a.alt.zeit)
	if d < time.Second {
		return -1
	}
	return float64(jetzt.cpu-a.alt.cpu) / float64(d) / float64(runtime.NumCPU()) * 100
}
