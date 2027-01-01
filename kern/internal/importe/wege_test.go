package importe

import (
	"slices"
	"testing"

	"dnsblocker/internal/einstellungen"
)

// Verschlüsselte Anbieter behalten beim Umzug Protokoll, Port und Pfad.
func TestAnbieterWege(t *testing.T) {
	for _, f := range []struct {
		ein, adresse, protokoll, pfad string
		hinweise                      int
	}{
		{"tls://dns.google", "8.8.8.8:853", "", "", 0},
		{"https://dns.google/dns-query", "8.8.8.8:443", "https", "", 0},
		{"https://dns.google:8443/eigen?x=1", "8.8.8.8:8443", "https", "/eigen", 0},
		{"h3://dns.google/dns-query", "8.8.8.8:443", "h3", "", 0},
		{"quic://dns.google", "8.8.8.8:853", "quic", "", 0},
		{"quic://dns.google:784", "8.8.8.8:784", "quic", "", 0},
		{"8.8.8.8", "8.8.8.8:853", "", "", 1},
		{"udp://dns.google:53", "8.8.8.8:853", "", "", 1},
	} {
		s := &sammler{Ergebnis: &Ergebnis{}}
		s.anbieter(f.ein)
		i := slices.IndexFunc(s.Anbieter, func(a einstellungen.Anbieter) bool { return a.Adresse == f.adresse })
		if i < 0 {
			t.Errorf("%s: %+v", f.ein, s.Anbieter)
			continue
		}
		if a := s.Anbieter[i]; a.Protokoll != f.protokoll || a.Pfad != f.pfad || a.TLSName != "dns.google" || len(s.gruende) != f.hinweise {
			t.Errorf("%s: %+v, %d Hinweise", f.ein, a, len(s.gruende))
		}
	}
}
