package web

import "net"

// serverRolle steht auf jeder Seite im Kopf. Sie nennt, wo eingestellt wird und
// wer gerade die gemeinsame Adresse beantwortet. Das kann auch der Nebenserver sein.
type serverRolle struct {
	Rolle       string `json:"rolle"` // haupt, neben oder leer
	Name        string `json:"name"`
	Haupt       string `json:"haupt"`
	Oberflaeche string `json:"oberflaeche"` // des Hauptservers, nur beim Nebenserver
	Halter      string `json:"halter"`      // leer ohne gemeinsame Adresse
}

func (s *Server) serverRolle() serverRolle {
	x, anderer := serverRolle{Name: rechnername()}, ""
	if f := s.Verbund.Folgt(); f != nil {
		x.Rolle, x.Haupt, anderer = "neben", f.Meldung.Name, f.Meldung.Name
		if x.Haupt == "" {
			x.Haupt = f.Adresse
		}
		if f.IP.IsValid() && f.Meldung.Port != "" {
			x.Oberflaeche = "http://" + net.JoinHostPort(f.IP.String(), f.Meldung.Port)
		}
	} else {
		for _, n := range s.Verbund.Nebenserver() {
			if !n.Zuletzt.IsZero() { // sonst ist nur ein Code erzeugt
				x.Rolle, x.Haupt, anderer = "haupt", x.Name, n.Meldung.Name
				break
			}
		}
	}
	if s.Kern.Einstellungen().Ausfall.An {
		switch z := s.Ausfall.Zustand(); {
		case z.Haelt:
			x.Halter = x.Name
		case z.Stufe == "bereit" && z.PartnerDa:
			x.Halter = anderer
		}
	}
	return x
}
