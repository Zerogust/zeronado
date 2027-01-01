package web

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

// webGilt ist so kurz wie die Gültigkeit einer gesperrten Antwort.
const webGilt = time.Minute

// webfragen stellt die Anfragen des Webfilters im Namen des Geräts an den
// eigenen DNS-Dienst. Damit gelten dieselben Regeln, und Protokoll, Statistik
// und Zeitkonten sehen das Gerät und nicht den Server.
type webfragen struct {
	frage func(context.Context, netip.Addr, string, *dns.Msg) (*dns.Msg, error)
	mu    sync.Mutex
	l     map[webfrage]*webantwort
}

type webfrage struct {
	ip   netip.Addr
	name string
	// gesperrt ist die Entscheidung der Regeln. Ändert sie sich, gilt die
	// gemerkte Antwort nicht mehr.
	gesperrt bool
}

type webantwort struct {
	einmal      sync.Once
	bis         time.Time
	ips         []netip.Addr
	code, grund string // gesetzt, wenn der DNS-Dienst gesperrt hat
	err         error
}

// hole fragt höchstens einmal je Minute, wie es auch ein Gerät täte.
func (w *webfragen) hole(f webfrage) *webantwort {
	jetzt := time.Now()
	w.mu.Lock()
	a := w.l[f]
	if a == nil || jetzt.After(a.bis) {
		if len(w.l) >= 5000 {
			for k, x := range w.l {
				if jetzt.After(x.bis) {
					delete(w.l, k)
				}
			}
			if len(w.l) >= 5000 {
				clear(w.l)
			}
		}
		a = &webantwort{bis: jetzt.Add(webGilt)}
		w.l[f] = a
	}
	w.mu.Unlock()
	a.einmal.Do(func() {
		ctx, stopp := context.WithTimeout(context.Background(), 10*time.Second)
		defer stopp()
		a.frage(ctx, w, f, dns.TypeA)
		if a.err == nil && a.code == "" && len(a.ips) == 0 {
			a.frage(ctx, w, f, dns.TypeAAAA)
		}
		if a.err != nil {
			w.mu.Lock()
			if w.l[f] == a {
				delete(w.l, f)
			}
			w.mu.Unlock()
		}
	})
	return a
}

func (a *webantwort) frage(ctx context.Context, w *webfragen, f webfrage, typ uint16) {
	m := new(dns.Msg).SetQuestion(dns.Fqdn(f.name), typ)
	m.SetEdns0(1232, false) // sonst fehlt der Grund einer Sperre
	r, err := w.frage(ctx, f.ip, "", m)
	if err != nil || r == nil {
		a.err = errors.Join(errors.New("keine Antwort vom DNS"), err)
		return
	}
	if r.Rcode != dns.RcodeSuccess && r.Rcode != dns.RcodeNameError {
		a.err = errors.New("DNS meldet " + dns.RcodeToString[r.Rcode])
		return
	}
	if o := r.IsEdns0(); o != nil {
		for _, x := range o.Option {
			if e, ok := x.(*dns.EDNS0_EDE); ok && (e.InfoCode == dns.ExtendedErrorCodeBlocked || e.InfoCode == dns.ExtendedErrorCodeFiltered) {
				a.code, a.grund, _ = strings.Cut(e.ExtraText, " ")
				return
			}
		}
	}
	for _, rr := range r.Answer {
		var ip netip.Addr
		switch x := rr.(type) {
		case *dns.A:
			ip, _ = netip.AddrFromSlice(x.A)
		case *dns.AAAA:
			ip, _ = netip.AddrFromSlice(x.AAAA)
		}
		if ip.IsValid() {
			a.ips = append(a.ips, ip.Unmap())
		}
	}
}
