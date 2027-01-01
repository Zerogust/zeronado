package main

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
)

// listenNetz lädt Blocklisten und löst ihre Namen auf Wunsch über einen
// Anbieter auf. Solche Fragen laufen nicht durch die eigenen Listen und stehen
// nicht im Protokoll.
type listenNetz struct {
	einst   func() *einstellungen.Einstellungen
	reserve atomic.Pointer[dnsdienst.Reserve] // erst da, wenn DNS läuft
}

// client nimmt ohne Anbieter, oder wenn der nicht antwortet, den Weg von client.
func (l *listenNetz) client(dnsAdresse string) *http.Client {
	c := client(dnsAdresse)
	t := c.Transport.(*http.Transport)
	sonst := t.DialContext
	t.DialContext = func(ctx context.Context, netz, adresse string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(adresse)
		if err != nil {
			return nil, err
		}
		for _, ip := range l.loese(ctx, host) {
			w := net.Dialer{Timeout: 5 * time.Second}
			if c, err := w.DialContext(ctx, netz, net.JoinHostPort(ip.String(), port)); err == nil {
				return c, nil
			}
		}
		return sonst(ctx, netz, adresse)
	}
	return c
}

// loese fragt den gewählten Anbieter. Leer heißt: Der übliche Weg gilt.
func (l *listenNetz) loese(ctx context.Context, host string) (aus []netip.Addr) {
	e, r := l.einst().Aufloesung, l.reserve.Load()
	if _, err := netip.ParseAddr(host); err == nil || r == nil || e.ListenDNS == "" {
		return nil
	}
	i := slices.IndexFunc(e.Anbieter, func(x einstellungen.Anbieter) bool { return x.Adresse == e.ListenDNS })
	if i < 0 {
		return nil
	}
	x := e.Anbieter[i]
	for _, typ := range []uint16{dns.TypeA, dns.TypeAAAA} {
		m, _, err := r.Nachfrage(ctx, &x, host, typ)
		if err != nil {
			return aus
		}
		for _, rr := range m.Answer {
			var ip net.IP
			switch y := rr.(type) {
			case *dns.A:
				ip = y.A
			case *dns.AAAA:
				ip = y.AAAA
			}
			if a, ok := netip.AddrFromSlice(ip); ok {
				aus = append(aus, a.Unmap())
			}
		}
	}
	return aus
}
