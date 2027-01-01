package web

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"testing"

	"github.com/miekg/dns"

	"dnsblocker/internal/proxy"
)

// Der Webfilter fragt im Namen des Geräts, nicht in dem des Servers.
func TestWebfilterFragtFuerGeraet(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	type f struct{ ip, name, typ string }
	gefragt := map[f]int{}
	wf := new(proxy.Dienst)
	p.s.VerbindeWebfilter(wf, func(_ context.Context, ip netip.Addr, _ string, m *dns.Msg) (*dns.Msg, error) {
		q := m.Question[0]
		gefragt[f{ip.String(), q.Name, dns.TypeToString[q.Qtype]}]++
		a := new(dns.Msg).SetReply(m)
		switch {
		case q.Name == "umweg.example.":
			a.SetEdns0(1232, false)
			a.IsEdns0().Option = []dns.EDNS0{&dns.EDNS0_EDE{InfoCode: dns.ExtendedErrorCodeBlocked, ExtraText: "L2 Liste: Tracker"}}
		case q.Name == "kaputt.example.":
			a.Rcode = dns.RcodeServerFailure
		case q.Name == "sechs.example." && q.Qtype == dns.TypeAAAA:
			a.Answer = []dns.RR{&dns.AAAA{Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeAAAA, Class: dns.ClassINET}, AAAA: net.ParseIP("2001:db8::1")}}
		case q.Name != "sechs.example." && q.Qtype == dns.TypeA:
			a.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET}, A: net.IPv4(93, 184, 216, 34)}}
		}
		return a, nil
	})
	eins, zwei := netip.MustParseAddr("192.168.1.71"), netip.MustParseAddr("192.168.1.72")
	pruefe := func(ip netip.Addr, host string) (bool, string) {
		x, _, code := wf.Pruefe(ip, &url.URL{Scheme: "https", Host: host, Path: "/"})
		return x, code
	}
	for range 3 {
		if x, _ := pruefe(eins, "frei.example"); x {
			t.Error("gesperrt")
		}
		if l, err := wf.Aufloesen(t.Context(), eins, "frei.example"); err != nil || len(l) != 1 || l[0].String() != "93.184.216.34" {
			t.Errorf("%v %v", l, err)
		}
	}
	pruefe(zwei, "frei.example")
	for _, ip := range []netip.Addr{eins, zwei} {
		if n := gefragt[f{ip.String(), "frei.example.", "A"}]; n != 1 {
			t.Errorf("%s fragt %d mal", ip, n)
		}
	}
	// Tracker hinter einer Weiterleitung kennt nur der DNS-Dienst.
	if x, code := pruefe(eins, "umweg.example"); !x || code != "L2" {
		t.Errorf("Umweg: %v %q", x, code)
	}
	if l, err := wf.Aufloesen(t.Context(), eins, "sechs.example"); err != nil || len(l) != 1 || !l[0].Is6() {
		t.Errorf("IPv6: %v %v", l, err)
	}
	for range 2 {
		if _, err := wf.Aufloesen(t.Context(), eins, "kaputt.example"); err == nil {
			t.Error("Fehler verschluckt")
		}
	}
	if n := gefragt[f{eins.String(), "kaputt.example.", "A"}]; n != 2 {
		t.Errorf("Fehler gemerkt: %d", n)
	}
	// Eine Sperre steht im Protokoll und endet sofort, wenn die Regel weg ist.
	p.will("admin", "PUT", "regeln", map[string]any{"domain": "spaeter.example", "fuer": []string{"alle"}, "an": true}, 200, nil)
	if x, _ := pruefe(eins, "spaeter.example"); !x || gefragt[f{eins.String(), "spaeter.example.", "A"}] != 1 {
		t.Error("Sperre fehlt im Protokoll")
	}
	for _, r := range p.s.Kern.Einstellungen().Regeln {
		if r.Domain == "spaeter.example" {
			p.will("admin", "DELETE", "regeln/"+r.ID, nil, 200, nil)
		}
	}
	if x, _ := pruefe(eins, "spaeter.example"); x {
		t.Error("Sperre bleibt nach dem Löschen")
	}
}
