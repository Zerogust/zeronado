package web

import "dnsblocker/internal/router"

// router nennt den Router, über den dieser Server ins Internet geht, und alle
// Anleitungen. Die passenden stehen in der Oberfläche vorn.
func (s *Server) router(*anfrage) (any, error) {
	ip, hersteller := "", ""
	if s.Erkennung != nil {
		if a, h := s.Erkennung.Ausgang(); a.IsValid() {
			ip, hersteller = a.String(), h
		}
	}
	return map[string]any{"adresse": ip, "hersteller": hersteller, "passend": router.Passend(hersteller), "anleitungen": router.Alle}, nil
}
