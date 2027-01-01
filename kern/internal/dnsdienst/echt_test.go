package dnsdienst

import (
	"net"
	"os"
	"strings"
	"testing"

	"dnsblocker/internal/einstellungen"
)

// Fragt die Anbieter aus dem Katalog wirklich, deshalb nur auf Wunsch:
// ECHTE_ANBIETER=1 go test -run TestEchteAnbieter -v ./internal/dnsdienst
func TestEchteAnbieter(t *testing.T) {
	if os.Getenv("ECHTE_ANBIETER") == "" {
		t.Skip("braucht das Internet")
	}
	for _, k := range einstellungen.AnbieterKatalog {
		t.Run(k.Name, func(t *testing.T) {
			t.Parallel()
			for _, p := range []string{einstellungen.ProtTLS, einstellungen.ProtQUIC, einstellungen.ProtHTTPS, einstellungen.ProtHTTP3} {
				x := k.Anbieter
				x.Protokoll = p
				if p == einstellungen.ProtHTTPS || p == einstellungen.ProtHTTP3 {
					ip, _, _ := net.SplitHostPort(x.Adresse)
					x.Adresse = net.JoinHostPort(ip, "443")
				}
				r := &Reserve{}
				d, err := r.Teste(t.Context(), x)
				t.Logf("%-14s %-6s ersatzweise TCP: %-5v %v %v", k.Name, strings.ToUpper(p+"."), r.OhneUDP(x), d.Round(1e5), err)
			}
		})
	}
}
