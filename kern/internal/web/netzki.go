package web

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"dnsblocker/internal/dhcp"
	"dnsblocker/internal/einstellungen"
)

// Netze und DHCP

func (s *Server) netzwerk(*anfrage) (any, error) {
	aktiv, fehler := s.DHCP.Stand()
	return map[string]any{"schnittstellen": dhcp.Schnittstellen(), "vergaben": s.DHCP.Vergaben(), "moeglich": dhcp.Moeglich, "aktiv": aktiv, "fehler": fehler}, nil
}

func (s *Server) dhcpSuche(a *anfrage) (any, error) {
	if !dhcp.Moeglich {
		return nil, falsch("Den DHCP-Server gibt es nur, wenn Zeronado auf Linux läuft.")
	}
	f, err := dhcp.Suche(a.Context())
	if err != nil {
		return nil, falsch("Die Suche hat nicht geklappt: " + err.Error())
	}
	return map[string]any{"funde": f}, nil
}

func (s *Server) netzSetzen(a *anfrage) (any, error) {
	var x struct {
		einstellungen.Netz
		// Trotzdem schaltet DHCP auch ein, wenn ein anderer Server antwortet.
		Trotzdem bool `json:"trotzdem"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	n := x.Netz
	if err := pruefeName(&n.Name); err != nil {
		return nil, err
	}
	p, err := netip.ParsePrefix(strings.TrimSpace(n.Bereich))
	if err != nil {
		return nil, falsch("Der Bereich ist ungültig. Erwartet wird zum Beispiel 192.168.20.0/24.")
	}
	n.Bereich = p.Masked().String()

	an := func(l []einstellungen.Netz, id string) bool {
		return slices.ContainsFunc(l, func(y einstellungen.Netz) bool { return (id == "" || y.ID == id) && y.DHCP != nil && y.DHCP.An })
	}
	if n.DHCP != nil && n.DHCP.An && !an(s.Kern.Einstellungen().Netze, n.ID) {
		// Erst prüfen, ob die Angaben überhaupt stimmen, dann suchen.
		probe := einstellungen.Vorgabe()
		probe.Netze = []einstellungen.Netz{{ID: "probe", Name: n.Name, Bereich: n.Bereich, VLAN: n.VLAN, DHCP: n.DHCP}}
		if err := probe.Pruefe(); err != nil {
			return nil, falsch(err.Error())
		}
		if !dhcp.Moeglich {
			return nil, falsch("Den DHCP-Server gibt es nur, wenn Zeronado auf Linux läuft.")
		}
		if !x.Trotzdem {
			if f, _ := dhcp.Suche(a.Context()); len(f) > 0 {
				l := []string{}
				for _, y := range f {
					l = append(l, y.Server+" an "+y.Schnittstelle)
				}
				return nil, fehler{http.StatusConflict, "Es verteilt schon jemand Adressen: " + strings.Join(l, ", ") + ". Schalte DHCP dort zuerst aus, meist im Router. Zwei DHCP-Server im selben Netz stören sich."}
			}
		}
	}
	err = s.aendere(a, func(e *einst) error {
		if slices.ContainsFunc(e.Netze, func(y einstellungen.Netz) bool { return y.ID != n.ID && y.Bereich == n.Bereich }) {
			return falsch("Dieses Netz gibt es schon.")
		}
		if i := slices.IndexFunc(e.Netze, func(y einstellungen.Netz) bool { return y.ID == n.ID }); i >= 0 {
			e.Netze[i] = n
			return nil
		}
		n.ID = einstellungen.NeueID()
		e.Netze = append(e.Netze, n)
		return nil
	})
	return n, err
}

// Ersteinrichtung

func (s *Server) eingerichtet(a *anfrage) (any, error) {
	var x struct {
		Fertig bool `json:"fertig"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	return nil, s.aendere(a, func(e *einst) error { e.Eingerichtet = x.Fertig; return nil })
}

func (s *Server) dienstBild(w http.ResponseWriter, r *http.Request) {
	b := s.Kern.DienstBild(r.PathValue("name"))
	if b == nil {
		http.NotFound(w, r)
		return
	}
	// Die Zeichen stammen aus dem Netz. Als Bild führt der Browser nichts
	// darin aus, direkt aufgerufen verhindert es diese Vorgabe.
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Content-Type", "image/svg+xml")
	h.Set("Cache-Control", "max-age=86400")
	_, _ = w.Write(b)
}
