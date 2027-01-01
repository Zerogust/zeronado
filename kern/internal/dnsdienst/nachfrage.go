package dnsdienst

import (
	"context"
	"time"

	"github.com/miekg/dns"

	"dnsblocker/internal/einstellungen"
)

// Nachfrage stellt eine einzelne Frage zur Fehlersuche, an einen Anbieter oder
// ohne x über das eigene Auflösen. Sie geht an Listen, Regeln, Zwischenspeicher
// und Protokoll vorbei. Anders als sonst kommt auch eine Absage unverändert zurück.
func (r *Reserve) Nachfrage(ctx context.Context, x *einstellungen.Anbieter, name string, typ uint16) (m *dns.Msg, dauer time.Duration, err error) {
	ctx, stopp := context.WithTimeout(ctx, anbieterWarten)
	defer stopp()
	f := new(dns.Msg).SetQuestion(dns.Fqdn(name), typ)
	f.SetEdns0(maxUDPAntwort, true)
	start := time.Now()
	switch {
	case x == nil && r.probe.kette == nil:
		err = errKeineKette
	case x == nil:
		m, err = r.probe.kette.Query(ctx, f)
	case x.Klartext:
		m, _, err = (&dns.Client{Net: "udp", UDPSize: maxUDPAntwort}).ExchangeContext(ctx, f, x.Adresse)
		if err == nil && m.Truncated {
			m, _, err = (&dns.Client{Net: "tcp"}).ExchangeContext(ctx, f, x.Adresse)
		}
	default:
		m, err = r.verschluesselt(ctx, *x, f)
	}
	if err == nil && m == nil {
		err = errAnbieter
	}
	return m, time.Since(start), err
}
