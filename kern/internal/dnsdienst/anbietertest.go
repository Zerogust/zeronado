package dnsdienst

import (
	"context"
	"errors"
	"time"

	"github.com/miekg/dns"

	"dnsblocker/internal/einstellungen"
)

var errKeineKette = errors.New("der DNS-Dienst läuft noch nicht")

// Teste fragt einen Anbieter zweimal nach der Endung de. Die erste Anfrage darf
// länger dauern, weil dabei die Verbindung entsteht. Gemessen wird die zweite.
func (r *Reserve) Teste(ctx context.Context, x einstellungen.Anbieter) (dauer time.Duration, err error) {
	r.fern.merkeUDP(fernName(x), true) // Wer testet, will den eingestellten Weg wissen.
	for range 2 {
		start := time.Now()
		if _, err = r.frage(ctx, x, new(dns.Msg).SetQuestion("de.", dns.TypeSOA)); err != nil {
			return 0, err
		}
		dauer = time.Since(start)
	}
	return dauer, nil
}

// TesteSelbst löst ohne Anbieter und ohne Zwischenspeicher auf.
func (r *Reserve) TesteSelbst(ctx context.Context) (time.Duration, error) {
	if r.probe.kette == nil {
		return 0, errKeineKette
	}
	start := time.Now()
	if !r.probiere(ctx, probeNamen[0]) {
		return 0, errAnbieter
	}
	return time.Since(start), nil
}
