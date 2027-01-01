package dnsdienst

import (
	"net"
	"net/netip"

	"github.com/miekg/dns"

	"dnsblocker/internal/regeln"
)

const kurzeTTL = 60

// Umleitbar: Bei Werbung aus den Listen wäre die Anfrageseite nur im Weg.
func Umleitbar(code string) bool {
	return code != "" && code != regeln.CodeListe && code != regeln.CodeUmweg
}

// serverAdresse sucht die eigene Adresse, unter der client diesen Server
// erreicht.
func serverAdresse(client netip.Addr, fest string) netip.Addr {
	if a, err := netip.ParseAddr(fest); err == nil {
		return a
	}
	client = client.Unmap()
	if client.IsLoopback() {
		return netip.AddrFrom4([4]byte{127, 0, 0, 1})
	}
	var sonst netip.Addr
	l, _ := net.InterfaceAddrs()
	for _, x := range l {
		p, err := netip.ParsePrefix(x.String())
		if err != nil || !p.Addr().Is4() || p.Addr().IsLoopback() || p.Addr().IsLinkLocalUnicast() {
			continue
		}
		if p.Contains(client) {
			return p.Addr()
		}
		if !sonst.IsValid() {
			sonst = p.Addr()
		}
	}
	return sonst
}

func mitAdresse(req *dns.Msg, a netip.Addr) *dns.Msg {
	m := leer(req)
	if q := req.Question[0]; q.Qtype == dns.TypeA && a.IsValid() {
		m.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: kurzeTTL}, A: a.AsSlice()}}
	}
	return m
}

// kuerze begrenzt die Gültigkeit. m kann dem Zwischenspeicher gehören, deshalb
// arbeitet sie auf einer Kopie.
func kuerze(m *dns.Msg) *dns.Msg {
	m = m.Copy()
	for _, l := range [][]dns.RR{m.Answer, m.Ns} {
		for _, rr := range l {
			rr.Header().Ttl = min(rr.Header().Ttl, kurzeTTL)
		}
	}
	return m
}

// begruende hängt den Grund an, wie RFC 8914 es vorsieht. Werkzeuge wie dig
// und manche Programme zeigen ihn an.
func begruende(req, m *dns.Msg, code, grund string) {
	if req.IsEdns0() == nil || code == "" {
		return
	}
	o := &dns.OPT{Hdr: dns.RR_Header{Name: ".", Rrtype: dns.TypeOPT}}
	o.SetUDPSize(1232)
	info := dns.ExtendedErrorCodeFiltered
	if !Umleitbar(code) {
		info = dns.ExtendedErrorCodeBlocked
	}
	o.Option = []dns.EDNS0{&dns.EDNS0_EDE{InfoCode: info, ExtraText: code + " " + grund}}
	m.Extra = append(m.Extra, o)
}
