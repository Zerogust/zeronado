package dnsdienst

import (
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

type immer struct{}

func (immer) Laeuft(string, time.Time) bool { return true }

// TestProbelauf: Listen melden nur, auch bei Weiterleitungen.
func TestProbelauf(t *testing.T) {
	z := zustand(t)
	z.Load().Probe = immer{}
	umweg := &dns.CNAME{Hdr: dns.RR_Header{Name: "seite.example.", Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: 900}, Target: "x.werbung.example."}
	for name, rrs := range map[string][]dns.RR{"werbung.example.": nil, "seite.example.": {umweg}} {
		l, e := stelle(z, new(Reserve), name, dns.TypeA, antworte(dns.RcodeSuccess, rrs...))
		if e.Weg == WegBlockiert || !strings.HasPrefix(e.Grund, "Probelauf: Liste: ") || len(l.antwort.Answer) != len(rrs) {
			t.Errorf("%s: %+v %v", name, e, l.antwort)
		}
		for _, x := range l.antwort.Answer {
			if x.Header().Ttl > 60 {
				t.Errorf("%s gilt %d s", name, x.Header().Ttl)
			}
		}
	}
	z.Load().Einstellungen().Kinder.NurErlaubt = []string{"alle"}
	if _, e := stelle(z, new(Reserve), "x.example.", dns.TypeA, antworte(dns.RcodeSuccess)); e.Weg != WegBlockiert {
		t.Errorf("Probelauf hebelt den Kinderschutz aus: %+v", e)
	}
}
