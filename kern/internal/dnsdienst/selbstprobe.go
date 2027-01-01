package dnsdienst

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/middleware"
)

// Der Server prüft selbst, ob er noch auflösen kann. An den Anfragen der Geräte
// lässt es sich nicht ablesen: Manche fragen immer nur nach einer kaputten
// Domain, und nachts fragt womöglich niemand.
const (
	probeTakt     = 15 * time.Second
	probeGestoert = 5 * time.Second
	probeWarten   = 3 * time.Second
	probeAbstand  = time.Second // so schnell folgt eine Probe höchstens auf die andere
)

const (
	lageOffen int32 = iota
	lageGut
	lageGestoert
)

// probeNamen sind Endungen verschiedener Betreiber, immer zwei je Probe. Sie
// verraten nichts über den Haushalt, und den Betreibern fällt die Last nicht auf.
var probeNamen = [][2]string{{"com.", "de."}, {"org.", "eu."}, {"net.", "ch."}}

type eigeneProbe struct {
	kette    middleware.Queryer
	lage     atomic.Int32
	verdacht atomic.Bool
	wecke    chan struct{}
}

// SetPrefetchQueryer bekommt beim Start die Kette ohne Zwischenspeicher und ohne
// Wache. Eine Probe misst damit das Netz und steht weder im Protokoll noch in
// der Statistik.
func (r *Reserve) SetPrefetchQueryer(q middleware.Queryer) { r.probe.kette = q }

// PruefeBald zieht die nächste Probe vor, wenn etwas für eine Störung spricht.
// Scheitert sie, gilt das sofort als Störung. Kehrt gleich zurück.
func (r *Reserve) PruefeBald() {
	r.probe.verdacht.Store(true)
	select {
	case r.probe.wecke <- struct{}{}:
	default:
	}
}

// laufeProbe setzt und löscht die Störung, bis ctx endet.
func (r *Reserve) laufeProbe(ctx context.Context) {
	schlecht := 0
	for i := 0; ; i++ {
		verdacht := r.probe.verdacht.Swap(false)
		gut := r.probiere(ctx, probeNamen[i%len(probeNamen)])
		if ctx.Err() != nil {
			return
		}
		takt := probeTakt
		if gut {
			schlecht = 0
			r.gelingt()
			r.probe.lage.Store(lageGut)
		} else {
			takt = probeGestoert
			// Ohne weiteren Anhaltspunkt könnten auch zwei Pakete verloren sein.
			if schlecht++; schlecht > 1 || verdacht {
				r.probe.lage.Store(lageGestoert)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(probeAbstand):
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(takt - probeAbstand):
		case <-r.probe.wecke:
		}
	}
}

// probiere ist wahr, sobald eine der Endungen antwortet.
func (r *Reserve) probiere(ctx context.Context, namen [2]string) bool {
	ctx, stopp := context.WithTimeout(ctx, probeWarten)
	erg := make(chan bool, len(namen))
	// Die langsamere Frage darf zu Ende laufen. Abgebrochen meldet sdns sie als
	// Fehler bei DNSSEC.
	var offen sync.WaitGroup
	defer func() { go func() { offen.Wait(); stopp() }() }()
	for _, n := range namen {
		offen.Go(func() {
			m, err := r.probe.kette.Query(ctx, new(dns.Msg).SetQuestion(n, dns.TypeSOA))
			erg <- err == nil && m != nil && (m.Rcode == dns.RcodeSuccess || m.Rcode == dns.RcodeNameError)
		})
	}
	for range namen {
		select {
		case gut := <-erg:
			if gut {
				return true
			}
		case <-ctx.Done():
			return false
		}
	}
	return false
}
