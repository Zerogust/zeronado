package dnsdienst

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/miekg/dns"

	"dnsblocker/internal/einstellungen"
)

// heimadresse nennt die erste Adresse einer Antwort, die ins eigene Netz
// führt. Damit könnte eine fremde Webseite Geräte im Heimnetz ansprechen, etwa
// den Router (DNS-Rebinding). 0.0.0.0 und :: bleiben, so antworten Anbieter
// auf Namen, die sie selbst sperren.
func heimadresse(m *dns.Msg) string {
	for _, rr := range m.Answer {
		var roh []byte
		switch x := rr.(type) {
		case *dns.A:
			roh = x.A
		case *dns.AAAA:
			roh = x.AAAA
		default:
			continue
		}
		if a, ok := netip.AddrFromSlice(roh); ok && heim(a) {
			return a.Unmap().String()
		}
	}
	return ""
}

func heim(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast()
}

var umlaute = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")

// Rufname macht aus "Handy Mia" den Namen "handy-mia", sonst "".
func Rufname(s string) string {
	var b strings.Builder
	for _, r := range umlaute.Replace(strings.ToLower(s)) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if t := b.String(); t != "" && t[len(t)-1] != '-' {
			b.WriteByte('-')
		}
	}
	t := b.String()
	return strings.Trim(t[:min(len(t), 63)], "-")
}

// geraetename beantwortet drucker.home mit den Adressen des Geräts „Drucker“
// und die umgekehrte Frage. Heißen zwei Geräte gleich, zählen beide.
func geraetename(e *einstellungen.Einstellungen, req *dns.Msg, name string) *dns.Msg {
	ende := e.DNS.Heimname
	if ende == "" {
		return nil
	}
	q := req.Question[0]
	kopf := dns.RR_Header{Name: q.Name, Rrtype: q.Qtype, Class: dns.ClassINET, Ttl: eigeneTTL}
	m := leer(req)
	if q.Qtype == dns.TypePTR {
		for i := range e.Geraete {
			g := &e.Geraete[i]
			ruf := Rufname(g.Name)
			if ruf != "" && slices.ContainsFunc(g.IPs, func(ip string) bool {
				r, err := dns.ReverseAddr(ip)
				return err == nil && strings.EqualFold(r, q.Name)
			}) {
				m.Answer = []dns.RR{&dns.PTR{Hdr: kopf, Ptr: dns.Fqdn(ruf + "." + ende)}}
				return m
			}
		}
		return nil
	}
	ruf, ok := strings.CutSuffix(name, "."+ende)
	if !ok || ruf == "" {
		return nil
	}
	da := false
	for i := range e.Geraete {
		g := &e.Geraete[i]
		if Rufname(g.Name) != ruf {
			continue
		}
		for _, s := range g.IPs {
			ip, err := netip.ParseAddr(s)
			if err != nil {
				continue
			}
			da = true
			if ip.Is4() && q.Qtype == dns.TypeA {
				m.Answer = append(m.Answer, &dns.A{Hdr: kopf, A: ip.AsSlice()})
			} else if ip.Is6() && q.Qtype == dns.TypeAAAA {
				m.Answer = append(m.Answer, &dns.AAAA{Hdr: kopf, AAAA: ip.AsSlice()})
			}
		}
	}
	if !da {
		return nil
	}
	return m
}
