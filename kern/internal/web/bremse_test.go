package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Gleichzeitige Versuche dürfen die Bremse nicht umgehen.
func TestBremseGleichzeitig(t *testing.T) {
	p := aufbau(t)
	var falsch, gebremst atomic.Int32
	var alle sync.WaitGroup
	for i := range 40 {
		alle.Go(func() {
			roh, _ := json.Marshal(map[string]any{"name": "Robin", "passwort": fmt.Sprint("falsch", i)})
			r, err := http.Post(p.url+"/api/anmelden", "application/json", bytes.NewReader(roh))
			if err != nil {
				t.Error(err)
				return
			}
			_ = r.Body.Close()
			switch r.StatusCode {
			case http.StatusUnauthorized:
				falsch.Add(1)
			case http.StatusTooManyRequests:
				gebremst.Add(1)
			default:
				t.Error(r.Status)
			}
		})
	}
	alle.Wait()
	if falsch.Load() > maxFehlversuche || falsch.Load()+gebremst.Load() != 40 {
		t.Errorf("%d geprüft, %d gebremst", falsch.Load(), gebremst.Load())
	}
	// Was gerade nur nicht an die Reihe kam, zählt nicht als Fehlversuch.
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	if p.s.pruefend != 0 || len(p.s.fehlschlag) != 1 {
		t.Errorf("%d Prüfungen offen, %v", p.s.pruefend, p.s.fehlschlag)
	}
	for _, v := range p.s.fehlschlag {
		if v.zahl != int(falsch.Load()) {
			t.Errorf("%d gemerkt, %d geprüft", v.zahl, falsch.Load())
		}
	}
}

func TestBremseRaeumtAuf(t *testing.T) {
	s := &Server{fehlschlag: map[netip.Addr]versuche{}}
	alt := time.Now().Add(-time.Second)
	ip := netip.MustParseAddr("fd00::")
	for range maxGemerkt {
		ip = ip.Next()
		s.fehlschlag[ip] = versuche{3, alt}
	}
	if !s.beginnePruefung(netip.MustParseAddr("192.168.1.9")) || len(s.fehlschlag) != 1 {
		t.Errorf("%d Adressen gemerkt", len(s.fehlschlag))
	}
	// Ein Erfolg löscht frühere Fehlversuche.
	s.beendePruefung(netip.MustParseAddr("192.168.1.9"), true)
	if len(s.fehlschlag) != 0 || s.pruefend != 0 {
		t.Errorf("%v, %d offen", s.fehlschlag, s.pruefend)
	}
}
