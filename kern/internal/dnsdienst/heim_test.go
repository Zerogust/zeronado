package dnsdienst

import (
	"net"
	"strings"
	"testing"

	"github.com/miekg/dns"

	"dnsblocker/internal/ausfall"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/listen"
	"dnsblocker/internal/regeln"
)

func a(name, ip string) dns.RR {
	k := dns.RR_Header{Name: name, Class: dns.ClassINET, Ttl: 300}
	if x := net.ParseIP(ip); x.To4() == nil {
		k.Rrtype = dns.TypeAAAA
		return &dns.AAAA{Hdr: k, AAAA: x}
	}
	k.Rrtype = dns.TypeA
	return &dns.A{Hdr: k, A: net.ParseIP(ip)}
}

func TestHeimschutz(t *testing.T) {
	z := zustand(t)
	e := z.Load().Einstellungen()
	e.DNS.Heimschutz = true
	frage := func(ip string) Eintrag {
		typ := uint16(dns.TypeA)
		if strings.Contains(ip, ":") {
			typ = dns.TypeAAAA
		}
		_, x := stelle(z, new(Reserve), "fremd.example.", typ, antworte(dns.RcodeSuccess, a("fremd.example.", ip)))
		return x
	}
	for ip, soll := range map[string]string{"192.168.1.1": WegBlockiert, "10.0.0.5": WegBlockiert, "127.0.0.1": WegBlockiert, "169.254.1.1": WegBlockiert, "fd00::1": WegBlockiert, "fe80::1": WegBlockiert, "::ffff:192.168.1.1": WegBlockiert, "93.184.216.34": "", "2001:db8::1": "", "0.0.0.0": "", "::": ""} {
		x := frage(ip)
		if (x.Weg == WegBlockiert) != (soll == WegBlockiert) {
			t.Errorf("%s: %+v", ip, x)
		}
		if x.Weg == WegBlockiert && (x.Code != regeln.CodeHeimweg || !strings.HasPrefix(x.Grund, regeln.Heimweg)) {
			t.Errorf("%s: %+v", ip, x)
		}
	}
	e.DNS.Heimschutz = false
	if x := frage("192.168.1.1"); x.Weg == WegBlockiert {
		t.Errorf("ausgeschaltet und trotzdem gesperrt: %+v", x)
	}
	// Eine ausdrücklich erlaubte Domain darf ins Heimnetz zeigen.
	e.DNS.Heimschutz = true
	e.Regeln = append(e.Regeln, einstellungen.Regel{ID: "eigene", Erlauben: true, Domain: "fremd.example", Fuer: []string{"alle"}, An: true})
	z.Store(regeln.Neu(e, listen.NeuerIndex(len(e.Listen)), nil))
	if x := frage("192.168.1.1"); x.Weg == WegBlockiert {
		t.Errorf("erlaubt und trotzdem gesperrt: %+v", x)
	}
}

func TestGeraetename(t *testing.T) {
	for n, soll := range map[string]string{"Handy Mia": "handy-mia", "Jörgs  PC!": "joergs-pc", "---": "", "Büro (alt)": "buero-alt", "日本": ""} {
		if x := Rufname(n); x != soll {
			t.Errorf("%s: %q", n, x)
		}
	}
	z := zustand(t)
	e := z.Load().Einstellungen()
	e.DNS.Heimname = "home"
	e.Geraete = append(e.Geraete, einstellungen.Geraet{ID: "druck", Name: "Büro Drucker", IPs: []string{"192.168.1.77", "fd00::77"}})
	nie := antworte(dns.RcodeNameError)
	l, x := stelle(z, new(Reserve), "Buero-Drucker.home.", dns.TypeA, nie)
	if x.Weg != WegEigen || len(l.antwort.Answer) != 1 || !strings.HasSuffix(l.antwort.Answer[0].String(), "192.168.1.77") {
		t.Errorf("%+v %v", x, l.antwort)
	}
	if l, _ = stelle(z, new(Reserve), "buero-drucker.home.", dns.TypeAAAA, nie); len(l.antwort.Answer) != 1 {
		t.Error(l.antwort)
	}
	r, _ := dns.ReverseAddr("192.168.1.77")
	if l, _ = stelle(z, new(Reserve), r, dns.TypePTR, nie); len(l.antwort.Answer) != 1 || !strings.Contains(l.antwort.Answer[0].String(), "buero-drucker.home.") {
		t.Error(l.antwort)
	}
	if _, x = stelle(z, new(Reserve), "gibtsnicht.home.", dns.TypeA, nie); x.Weg == WegEigen {
		t.Errorf("%+v", x)
	}
	e.DNS.Heimname = ""
	if _, x = stelle(z, new(Reserve), "buero-drucker.home.", dns.TypeA, nie); x.Weg == WegEigen {
		t.Errorf("%+v", x)
	}
}

// Die Gesundheitsprüfung bekommt sofort Antwort und steht nicht im Protokoll.
func TestPruefname(t *testing.T) {
	l, x := stelle(zustand(t), new(Reserve), ausfall.PruefName+".", dns.TypeA, antworte(dns.RcodeServerFailure))
	if l.antwort == nil || l.antwort.Rcode != dns.RcodeNameError || x.Domain != "" {
		t.Errorf("%v %+v", l.antwort, x)
	}
}
