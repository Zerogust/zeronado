package dnsdienst

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/middleware"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/regeln"
)

const eigeneTTL = 60

// eigeneAdresse macht aus ":53" eine Adresse, die der Server selbst erreicht.
func eigeneAdresse(s string) string {
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return s
	}
	if ip, err := netip.ParseAddr(host); host == "" || err == nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// gibAb ist im schnellen Durchgang wahr, siehe middleware.InlineBarrier. Der
// läuft auf der Goroutine, die den Port liest, und darf nicht auf das Netz
// warten. sdns wiederholt die Anfrage dann auf einer eigenen.
func gibAb(ch *middleware.Chain) bool {
	if !ch.InlineOnly() {
		return false
	}
	ch.MarkHandoff()
	return true
}

// eigene beantwortet, was nicht aus dem Internet kommen soll: eigene Namen und
// Weiterleitungen ins Heimnetz. Ohne Zuständigkeit liefert sie nil. Danach ist
// ch.Handoff zu prüfen, das gilt auch für umwege.
func (w *Wache) eigene(ctx context.Context, ch *middleware.Chain, z *regeln.Zustand, req *dns.Msg, name string) (*dns.Msg, string) {
	q := req.Question[0]
	if m := w.eigenerName(ctx, ch, z, req, name); m != nil {
		return m, "Eigener Name"
	}
	if m := geraetename(z.Einstellungen(), req, name); m != nil {
		return m, "Gerät im Heimnetz"
	}
	an := z.Weiterleitung(name)
	if an == "" || gibAb(ch) {
		return nil, ""
	}
	m, err := frage(ctx, an, q.Name, q.Qtype)
	if err != nil {
		m = new(dns.Msg)
		m.SetRcode(req, dns.RcodeServerFailure)
		return m, "Weitergeleitet an " + an + ", keine Antwort"
	}
	aus := new(dns.Msg)
	aus.SetReply(req)
	aus.RecursionAvailable, aus.Rcode, aus.Answer, aus.Ns = true, m.Rcode, m.Answer, m.Ns
	return aus, "Weitergeleitet an " + an
}

// umwege ändert erlaubte Anfragen ab: SafeSearch und abgeschaltetes IPv6.
func (w *Wache) umwege(ctx context.Context, ch *middleware.Chain, d *einstellungen.DNS, wer regeln.Wer, req *dns.Msg, name string) (*dns.Msg, string) {
	q := req.Question[0]
	if q.Qtype == dns.TypeAAAA && d.OhneIPv6 {
		return leer(req), "IPv6 ist ausgeschaltet"
	}
	if len(d.SafeSearch) > 0 && regeln.Betrifft(d.SafeSearch, wer) {
		if ziel := sicher(name, d.YouTube); ziel != "" {
			switch q.Qtype {
			case dns.TypeA, dns.TypeAAAA:
				return w.verweise(ctx, ch, req, ziel), "SafeSearch"
			case dns.TypeHTTPS, dns.TypeSVCB:
				return leer(req), "SafeSearch" // sonst ginge der Browser am Umweg vorbei
			}
		}
	}
	return nil, ""
}

func leer(req *dns.Msg) *dns.Msg {
	m := new(dns.Msg)
	m.SetReply(req)
	m.RecursionAvailable = true
	return m
}

func unter(name, domain string) bool {
	return name == domain || strings.HasSuffix(name, "."+domain)
}

func (w *Wache) eigenerName(ctx context.Context, ch *middleware.Chain, z *regeln.Zustand, req *dns.Msg, name string) *dns.Msg {
	q := req.Question[0]
	kopf := dns.RR_Header{Name: q.Name, Rrtype: q.Qtype, Class: dns.ClassINET, Ttl: eigeneTTL}
	if q.Qtype == dns.TypePTR {
		if n := z.Umkehr(name); n != "" {
			m := leer(req)
			m.Answer = []dns.RR{&dns.PTR{Hdr: kopf, Ptr: dns.Fqdn(n)}}
			return m
		}
	}
	l := z.EigenerName(name)
	if len(l) == 0 {
		return nil
	}
	m := leer(req)
	for _, x := range l {
		switch {
		case !x.IP.IsValid():
			return w.verweise(ctx, ch, req, x.Name)
		case x.IP.Is4() && q.Qtype == dns.TypeA:
			m.Answer = append(m.Answer, &dns.A{Hdr: kopf, A: x.IP.AsSlice()})
		case x.IP.Is6() && q.Qtype == dns.TypeAAAA:
			m.Answer = append(m.Answer, &dns.AAAA{Hdr: kopf, AAAA: x.IP.AsSlice()})
		}
	}
	return m
}

// verweise antwortet mit einem CNAME auf ziel und dessen Adressen. Die holt
// der Server bei sich selbst, dort hilft auch der Zwischenspeicher.
func (w *Wache) verweise(ctx context.Context, ch *middleware.Chain, req *dns.Msg, ziel string) *dns.Msg {
	q := req.Question[0]
	m := leer(req)
	if unter(strings.ToLower(strings.TrimSuffix(q.Name, ".")), ziel) {
		return m // Ein Name, der auf sich selbst zeigt, liefe im Kreis.
	}
	m.Answer = []dns.RR{&dns.CNAME{Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: eigeneTTL}, Target: dns.Fqdn(ziel)}}
	if q.Qtype == dns.TypeCNAME {
		return m
	}
	if gibAb(ch) {
		return nil
	}
	a, err := frage(ctx, w.selbst, dns.Fqdn(ziel), q.Qtype)
	if err != nil {
		m.Answer, m.Rcode = nil, dns.RcodeServerFailure
		return m
	}
	m.Answer, m.Rcode = append(m.Answer, a.Answer...), a.Rcode
	return m
}

func frage(ctx context.Context, adresse, name string, typ uint16) (*dns.Msg, error) {
	ctx, stopp := context.WithTimeout(ctx, 3*time.Second)
	defer stopp()
	f := new(dns.Msg)
	f.SetQuestion(dns.Fqdn(name), typ)
	m, _, err := (&dns.Client{Net: "udp"}).ExchangeContext(ctx, f, adresse)
	if err == nil && m.Truncated {
		m, _, err = (&dns.Client{Net: "tcp"}).ExchangeContext(ctx, f, adresse)
	}
	return m, err
}

// sicher nennt die Adresse, unter der ein Dienst nur jugendfreie Ergebnisse
// liefert. Die Betreiber bieten diese Adressen genau dafür an.
func sicher(name, youtube string) string {
	switch name {
	case "www.bing.com", "bing.com":
		return "strict.bing.com"
	case "duckduckgo.com", "www.duckduckgo.com", "start.duckduckgo.com":
		return "safe.duckduckgo.com"
	case "search.brave.com":
		return "safe.search.brave.com"
	case "www.youtube.com", "m.youtube.com", "youtubei.googleapis.com", "youtube.googleapis.com", "www.youtube-nocookie.com":
		return map[string]string{"streng": "restrict.youtube.com", "mittel": "restrictmoderate.youtube.com"}[youtube]
	}
	// www.google.de, www.google.co.uk und so weiter
	if rest, ok := strings.CutPrefix(strings.TrimPrefix(name, "www."), "google."); ok {
		t := strings.Split(rest, ".")
		if len(t) == 1 && (rest == "com" || len(rest) == 2) || len(t) == 2 && (t[0] == "co" || t[0] == "com") && len(t[1]) == 2 {
			return "forcesafesearch.google.com"
		}
	}
	return ""
}
