package web

import (
	"context"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/importe"
	"dnsblocker/internal/schutzcheck"
	sicherungen "dnsblocker/internal/sicherung"
	"dnsblocker/internal/stolperfallen"
)

// Schutz-Check: Fragt ein Gerät wirklich den Blocker?

func (s *Server) checkBeginnen(a *anfrage) (any, error) { return s.Check.Beginne(adresse(a.Request)) }

func (s *Server) checkErgebnis(a *anfrage) (any, error) {
	x, da := s.Check.Ergebnis(a.PathValue("token"), a.FormValue("abgerufen") == "1")
	if !da {
		return nil, errUnbekannt
	}
	return x, nil
}

func (s *Server) checkStand(*anfrage) (any, error) {
	l := []schutzcheck.Geraet{}
	for _, g := range s.Kern.Einstellungen().Geraete {
		x := schutzcheck.Geraet{Kennung: g.ID, Art: g.Symbol, MACs: g.AlleMACs()}
		for _, t := range g.IPs {
			if ip, err := netip.ParseAddr(t); err == nil {
				x.IPs = append(x.IPs, ip)
			}
		}
		l = append(l, x)
	}
	aus := map[string]schutzcheck.Urteil{}
	for i, u := range s.Check.Urteile(l) {
		aus[l[i].Kennung] = u
	}
	return map[string]any{"geraete": aus, "hinweis": schutzcheck.Hinweis}, nil
}

// Ein Gerät bleibt ein Gerät: Zufällige Adressen dem richtigen zuordnen.

func (s *Server) geraetVorschlaege(*anfrage) (any, error) {
	return map[string]any{"vorschlaege": s.Erkennung.Vorschlaege()}, nil
}

func (s *Server) geraetMAC(a *anfrage) (any, error) {
	var x struct {
		MAC     string `json:"mac"`
		Gehoert bool   `json:"gehoert"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	id, mac := a.PathValue("id"), einstellungen.MAC(x.MAC)
	if mac == "" {
		return nil, falsch("Die MAC-Adresse ist ungültig. Erwartet wird zum Beispiel aa:bb:cc:00:11:22.")
	}
	if !x.Gehoert {
		if !s.Erkennung.Lehne(mac, id) {
			return nil, errUnbekannt
		}
		return nil, nil
	}
	err := s.aendere(a, func(e *einst) error {
		i := slices.IndexFunc(e.Geraete, func(g einstellungen.Geraet) bool { return g.ID == id })
		if i < 0 {
			return errUnbekannt
		}
		g := &e.Geraete[i]
		switch {
		case slices.Contains(g.AlleMACs(), mac):
		case g.MAC == "":
			g.MAC = mac
		default:
			g.MACs = append(slices.Clone(g.MACs), mac)
		}
		return nil
	})
	if err == nil {
		s.Meldungen.Kenne(mac)
	}
	return nil, err
}

// IPv6

func (s *Server) ipv6Stand(*anfrage) (any, error) {
	return map[string]any{"einstellungen": s.Kern.Einstellungen().IPv6, "stand": s.IPv6.Zustand()}, nil
}

func (s *Server) ipv6Setzen(a *anfrage) (any, error) {
	x := s.Kern.Einstellungen().IPv6
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	if ip := x.Adresse; ip.IsValid() && (!ip.Is6() || ip.Is4In6()) {
		return nil, falsch("Gib eine IPv6-Adresse an oder lass das Feld leer.")
	}
	return nil, s.aendere(a, func(e *einst) error { e.IPv6 = x; return nil })
}

func (s *Server) ipv6Pruefen(*anfrage) (any, error) { s.IPv6.Pruefe(); return nil, nil }

// Bekannte Stolperfallen: Diese Dienste gehen mit Blocklisten oft nicht.

func (s *Server) stolperfallen(a *anfrage) (any, error) {
	id := a.FormValue("geraet")
	if id == "" {
		return map[string]any{"katalog": stolperfallen.Katalog()}, nil
	}
	if !a.sichtb.sieht(id) {
		return nil, errRecht
	}
	seit := time.Now().Add(-30 * time.Minute)
	gesperrt := []string{}
	for _, e := range s.Protokoll.Letzte(2000, 0, func(e *dnsdienst.Eintrag) bool {
		return e.ID == id && e.Weg == dnsdienst.WegBlockiert && strings.HasPrefix(e.Code, "L") && e.Zeit.After(seit)
	}) {
		if !slices.Contains(gesperrt, e.Domain) {
			gesperrt = append(gesperrt, e.Domain)
		}
	}
	return map[string]any{"vorschlaege": stolperfallen.Vorschlaege(gesperrt)}, nil
}

// Automatische Sicherung

func (s *Server) autoSicherung(*anfrage) (any, error) {
	return map[string]any{"einstellungen": s.Kern.Einstellungen().Sicherung, "stand": s.Sicherung.Stand()}, nil
}

func (s *Server) autoSicherungSetzen(a *anfrage) (any, error) {
	x := s.Kern.Einstellungen().Sicherung
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	return nil, s.aendere(a, func(e *einst) error { e.Sicherung = x; return nil })
}

func (s *Server) autoSicherungTun(f func(*sicherungen.Dienst, context.Context) error) handler {
	return func(a *anfrage) (any, error) {
		// Etwas kürzer als die Frist der Oberfläche, sonst fehlt die Antwort.
		ctx, stopp := context.WithTimeout(context.WithoutCancel(a.Context()), 100*time.Second)
		defer stopp()
		return nil, f(s.Sicherung, ctx)
	}
}

func (s *Server) autoSicherungGeheimnis(a *anfrage) (any, error) {
	var x struct {
		Wert string `json:"wert"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	return nil, s.Sicherung.SetzeGeheimnis(a.PathValue("art"), x.Wert)
}

// oeffneSicherung entschlüsselt, falls nötig. Das Kennwort steht im Kopf der
// Anfrage, in der Adresse landete es in Verläufen.
func oeffneSicherung(a *anfrage, roh []byte) ([]byte, error) {
	if !sicherungen.Verschluesselt(roh) {
		return roh, nil
	}
	k, err := url.PathUnescape(a.Header.Get("X-Kennwort"))
	if err != nil || k == "" {
		return nil, fehler{http.StatusPreconditionRequired, "Diese Sicherung ist verschlüsselt. Gib das Kennwort dazu ein."}
	}
	return sicherungen.Entschluessle(roh, k)
}

// Umzug von AdGuard Home oder Pi-hole. Ohne uebernehmen=1 ist es nur eine Vorschau.
func (s *Server) einfuhr(a *anfrage) (any, error) {
	roh, err := io.ReadAll(http.MaxBytesReader(a.w, a.Body, 16<<20))
	if err != nil {
		return nil, falsch("Die Datei ist zu groß oder kam nicht vollständig an.")
	}
	x, err := importe.Lies(a.FormValue("name"), strings.NewReader(string(roh)))
	if err != nil {
		return nil, falsch(err.Error())
	}
	_, hinweise, err := importe.Mische(s.Kern.Einstellungen(), x)
	if err != nil {
		return nil, falsch(err.Error())
	}
	uebernommen := a.FormValue("uebernehmen") == "1"
	if uebernommen {
		err = s.aendere(a, func(e *einst) error {
			neu, h, err := importe.Mische(e, x)
			if err != nil {
				return falsch(err.Error())
			}
			*e, hinweise = *neu, h
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{"inhalt": x, "hinweise": append(slices.Clone(x.Hinweise), hinweise...), "uebernommen": uebernommen}, nil
}
