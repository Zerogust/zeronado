package web

import (
	"slices"
	"strings"

	"github.com/miekg/dns"

	"dnsblocker/internal/einstellungen"
)

// frageTypen sind die Eintragsarten, die bei der Fehlersuche helfen.
var frageTypen = []string{"A", "AAAA", "CNAME", "HTTPS", "MX", "NS", "SOA", "SRV", "TXT"}

type dnsEintrag struct {
	Name string `json:"name"`
	Typ  string `json:"typ"`
	TTL  uint32 `json:"ttl"`
	Wert string `json:"wert"`
}

// dnsFrage fragt einen eingerichteten DNS-Server direkt nach einer Domain. Ohne
// Adresse löst dieser Server selbst auf.
func (s *Server) dnsFrage(a *anfrage) (any, error) {
	var x struct {
		Domain    string `json:"domain"`
		Typ       string `json:"typ"`
		Adresse   string `json:"adresse"`
		Protokoll string `json:"protokoll"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	name := einstellungen.Domain(x.Domain)
	if name == "" {
		return nil, falsch("Gib eine gültige Domain ein, zum Beispiel beispiel.de.")
	}
	if !slices.Contains(frageTypen, x.Typ) {
		return nil, falsch("Diese Eintragsart lässt sich hier nicht abfragen.")
	}
	// Gefragt wird nur, wer in den Einstellungen steht.
	var ziel *einstellungen.Anbieter
	if x.Adresse != "" {
		l := s.Kern.Einstellungen().Aufloesung.Anbieter
		i := slices.IndexFunc(l, func(y einstellungen.Anbieter) bool { return y.Adresse == x.Adresse && y.Protokoll == x.Protokoll })
		if i < 0 {
			return nil, falsch("Dieser DNS-Server ist nicht mehr eingerichtet.")
		}
		y := l[i]
		ziel = &y
	}
	m, dauer, err := s.Reserve.Nachfrage(a.Context(), ziel, name, dns.StringToType[x.Typ])
	if err != nil {
		return map[string]any{"ok": false, "text": warumNicht(err), "antworten": []dnsEintrag{}, "roh": ""}, nil
	}
	l := []dnsEintrag{}
	for _, r := range m.Answer {
		h := r.Header()
		if h.Rrtype == dns.TypeRRSIG {
			continue // steht in den Rohdaten
		}
		l = append(l, dnsEintrag{strings.TrimSuffix(h.Name, "."), dns.Type(h.Rrtype).String(), h.Ttl, strings.TrimPrefix(r.String(), h.String())})
	}
	return map[string]any{"ok": true, "ms": float64(dauer.Microseconds()) / 1000, "ergebnis": dns.RcodeToString[m.Rcode], "antworten": l, "roh": m.String()}, nil
}
