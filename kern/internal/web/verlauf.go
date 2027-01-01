package web

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"dnsblocker/internal/einstellungen"
)

// Was sich hinter einem Weg verbirgt, für den Verlauf.
var bereiche = map[string]string{
	"regeln": "Regeln", "zeiten": "Zeitkonten", "kinder": "Kinderschutz", "geraete": "Geräte", "gruppen": "Gruppen", "netze": "Netze",
	"frei": "Freigaben", "probe": "Freigabe nach „Seite geht nicht“", "listen": "Blocklisten", "aufloesung": "Auflösung", "einstellungen": "Einstellungen", "sicherung": "Sicherung eingespielt",
	"verlauf": "Früherer Stand geholt", "anfragen": "Bitte um Freigabe erfüllt", "ki": "KI", "pflege": "KI-Liste", "eingerichtet": "Einrichtung", "ha": "Gemeinsame Adresse", "meldungen": "Meldungen", "waechter": "Geräte-Wächter", "betrug": "Betrugsschutz", "ipv6": "IPv6", "autosicherung": "Automatische Sicherung", "import": "Umzug", "unterwegs": "Zugang von unterwegs", "webfilter": "Webfilter",
}

// aendere ändert die Einstellungen im Namen des Angemeldeten.
func (s *Server) aendere(a *anfrage, f func(*einst) error) error {
	teil, _, _ := strings.Cut(strings.TrimPrefix(a.URL.Path, "/api/"), "/")
	was, da := bereiche[teil]
	if !da {
		// Pausen und Ähnliches enden von selbst und würden den Verlauf füllen.
		return s.Kern.Aendere(f)
	}
	if a.Method == http.MethodDelete {
		was += ": entfernt"
	}
	return s.Kern.AendereAls(a.b.Name, was, f)
}

func (s *Server) verlauf(*anfrage) (any, error) { return s.Kern.Verlauf(), nil }

// verlaufZurueck holt den Stand vor einer Änderung zurück. Auch das steht
// danach im Verlauf und lässt sich zurücknehmen.
func (s *Server) verlaufZurueck(a *anfrage) (any, error) {
	_, e, err := s.Kern.Vor(a.PathValue("id"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, errUnbekannt
	}
	if err != nil {
		return nil, err
	}
	return s.spieleEin(a, e)
}

// Probelauf für „Seite geht nicht“

func (s *Server) probeSchluessel(a *anfrage) (string, error) {
	id := a.PathValue("geraet")
	if !a.sichtb.sieht(id) {
		return "", errRecht
	}
	w, da := a.sichtb.z.WerID(id)
	if !da {
		return "", errUnbekannt
	}
	return w.Schluessel(), nil
}

func (s *Server) probeStand(a *anfrage) (any, error) {
	k, err := s.probeSchluessel(a)
	if err != nil {
		return nil, err
	}
	x, da := s.Probe.Stand(k, time.Now())
	if !da {
		return map[string]any{"laeuft": false, "funde": []any{}}, nil
	}
	return x, nil
}

func (s *Server) probeStarten(a *anfrage) (any, error) {
	var x struct {
		Minuten int `json:"minuten"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	k, err := s.probeSchluessel(a)
	if err != nil {
		return nil, err
	}
	if x.Minuten < 0 || x.Minuten > 30 {
		return nil, falsch("Ein Probelauf dauert höchstens 30 Minuten.")
	}
	// Der Hauptserver gibt den Lauf weiter, ein Nebenserver ebenso.
	if x.Minuten == 0 {
		s.Probe.Beende(k, time.Now())
	} else {
		s.Probe.Starte(k, time.Duration(x.Minuten)*time.Minute, time.Now())
	}
	return nil, nil
}

// probeFrei erlaubt die gefundenen Domains, für das Gerät oder für alle.
func (s *Server) probeFrei(a *anfrage) (any, error) {
	var x struct {
		Domains []string `json:"domains"`
		Alle    bool     `json:"alle"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	k, err := s.probeSchluessel(a)
	if err != nil {
		return nil, err
	}
	fuer := []string{"d:" + a.PathValue("geraet")}
	if x.Alle {
		fuer = []string{"alle"}
	} else if a.sichtb.geraet(a.PathValue("geraet")) == nil {
		return nil, falsch("Gib dem Gerät zuerst einen Namen oder gib die Domains für alle frei.")
	}
	if !a.sichtb.darf(fuer) {
		return nil, errRecht
	}
	if len(x.Domains) == 0 || len(x.Domains) > 50 {
		return nil, falsch("Wähle 1 bis 50 Domains aus.")
	}
	err = s.aendere(a, func(e *einst) error {
		for _, d := range x.Domains {
			if d = einstellungen.Domain(d); d == "" {
				return falsch("Eine der Domains ist ungültig.")
			}
			e.Regeln = append(e.Regeln, einstellungen.Regel{ID: einstellungen.NeueID(), Erlauben: true, Domain: d, Fuer: fuer, An: true})
		}
		return nil
	})
	if err == nil {
		s.Probe.Beende(k, time.Now())
	}
	return nil, err
}
