package web

import "log"

// Updates betreffen immer nur diesen Server. Ein Nebenserver holt sie selbst.

func (s *Server) updatePruefen(a *anfrage) (any, error) {
	if s.Aktuell == nil {
		return nil, errUnbekannt
	}
	if err := s.Aktuell.Pruefe(a.Context()); err != nil {
		log.Printf("Neue Version suchen: %v", err)
		return nil, falsch("GitHub antwortet gerade nicht. Versuche es später noch einmal.")
	}
	return s.Aktuell.Stand(), nil
}

func (s *Server) updateSetzen(a *anfrage) (any, error) {
	var x struct {
		Taeglich bool `json:"taeglich"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	if s.Aktuell == nil {
		return nil, errUnbekannt
	}
	return nil, s.Aktuell.SetzeTaeglich(x.Taeglich)
}

func (s *Server) updateStarten(*anfrage) (any, error) {
	if s.Aktuell == nil {
		return nil, errUnbekannt
	}
	if err := s.Aktuell.Starte(); err != nil {
		return nil, falsch(err.Error())
	}
	return nil, nil
}
