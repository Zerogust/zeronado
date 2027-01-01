package web

import (
	"maps"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"dnsblocker/internal/einstellungen"
)

type einst = einstellungen.Einstellungen

func bis(minuten int) (time.Time, error) {
	if minuten < 0 || minuten > 7*24*60 {
		return time.Time{}, falsch("Diese Dauer ist nicht möglich.")
	}
	if minuten == 0 {
		return time.Time{}, nil
	}
	return time.Now().Add(time.Duration(minuten) * time.Minute), nil
}

func pruefeName(s *string) error {
	*s = strings.TrimSpace(*s)
	if n := len([]rune(*s)); n == 0 || n > 60 {
		return falsch("Der Name fehlt oder ist zu lang.")
	}
	return nil
}

func (s *Server) pause(a *anfrage) (any, error) {
	var x struct {
		Minuten int `json:"minuten"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	var t time.Time
	if x.Minuten == -1 {
		t = time.Now().AddDate(50, 0, 0) // bis jemand den Schutz wieder einschaltet
	} else {
		var err error
		if t, err = bis(x.Minuten); err != nil {
			return nil, err
		}
	}
	return nil, s.aendere(a, func(e *einst) error { e.PauseBis = t; return nil })
}

func (s *Server) freigeben(a *anfrage) (any, error) {
	var x struct {
		Domain  string `json:"domain"`
		Minuten int    `json:"minuten"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	d := einstellungen.Domain(x.Domain)
	if d == "" {
		return nil, falsch("Gib eine gültige Domain ein, zum Beispiel beispiel.de.")
	}
	t, err := bis(x.Minuten)
	if err != nil {
		return nil, err
	}
	return nil, s.aendere(a, func(e *einst) error {
		jetzt := time.Now()
		e.Frei = slices.DeleteFunc(e.Frei, func(f einstellungen.Frei) bool {
			return f.Domain == d || !f.Bis.IsZero() && jetzt.After(f.Bis)
		})
		e.Frei = append(e.Frei, einstellungen.Frei{Domain: d, Bis: t})
		return nil
	})
}

func (s *Server) freiZurueck(a *anfrage) (any, error) {
	d := a.PathValue("domain")
	return nil, s.aendere(a, func(e *einst) error {
		e.Frei = slices.DeleteFunc(e.Frei, func(f einstellungen.Frei) bool { return f.Domain == d })
		return nil
	})
}

// Regeln

func (s *Server) regelSetzen(a *anfrage) (any, error) {
	var r einstellungen.Regel
	if err := a.lies(&r); err != nil {
		return nil, err
	}
	if r.Domain != "" {
		if r.Domain = einstellungen.Domain(r.Domain); r.Domain == "" {
			return nil, falsch("Gib eine gültige Domain ein, zum Beispiel beispiel.de.")
		}
	}
	if !a.sichtb.darf(r.Fuer) {
		return nil, fehler{403, "Du darfst nur Regeln für deine Gruppen und deren Geräte anlegen."}
	}
	err := s.aendere(a, func(e *einst) error {
		i := slices.IndexFunc(e.Regeln, func(x einstellungen.Regel) bool { return x.ID == r.ID })
		if i < 0 {
			r.ID = einstellungen.NeueID()
			e.Regeln = append(e.Regeln, r)
			return nil
		}
		if !a.sichtb.darf(e.Regeln[i].Fuer) {
			return errRecht
		}
		e.Regeln[i] = r
		return nil
	})
	return r, err
}

func (s *Server) regelLoeschen(a *anfrage) (any, error) {
	id := a.PathValue("id")
	return nil, s.aendere(a, func(e *einst) error {
		i := slices.IndexFunc(e.Regeln, func(x einstellungen.Regel) bool { return x.ID == id })
		if i < 0 {
			return errUnbekannt
		}
		if !a.sichtb.darf(e.Regeln[i].Fuer) {
			return errRecht
		}
		e.Regeln = slices.Delete(e.Regeln, i, i+1)
		return nil
	})
}

// Geräte, Gruppen, Netze

func (s *Server) geraetSchutz(a *anfrage) (any, error) {
	var x struct {
		Minuten  *int  `json:"minuten"`
		Gesperrt *bool `json:"gesperrt"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	id := a.PathValue("id")
	if a.sichtb.geraet(id) == nil {
		return nil, falsch("Gib dem Gerät zuerst einen Namen.")
	}
	if !a.sichtb.sieht(id) {
		return nil, errRecht
	}
	return nil, s.aendere(a, func(e *einst) error {
		for i := range e.Geraete {
			g := &e.Geraete[i]
			if g.ID != id {
				continue
			}
			if x.Minuten != nil {
				t, err := bis(*x.Minuten)
				if err != nil {
					return err
				}
				g.PauseBis = t
			}
			if x.Gesperrt != nil {
				g.Gesperrt = *x.Gesperrt
			}
			return nil
		}
		return errUnbekannt
	})
}

// geraetSetzen legt auch neue Geräte an: Dann ist die Kennung im Weg "neu"
// oder die Adresse, unter der das Gerät bisher auftauchte.
func (s *Server) geraetSetzen(a *anfrage) (any, error) {
	var x struct {
		Name   string   `json:"name"`
		Symbol string   `json:"symbol"`
		Gruppe string   `json:"gruppe"`
		IPs    []string `json:"ips"`
		MAC    string   `json:"mac"`
		// MACs sind weitere Adressen. Fehlen sie, bleiben die bisherigen.
		MACs *[]string `json:"macs"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	if err := pruefeName(&x.Name); err != nil {
		return nil, err
	}
	if len(x.Symbol) > 20 {
		return nil, falsch("Dieses Symbol gibt es nicht.")
	}
	ips := []string{}
	for _, t := range x.IPs {
		ip, err := netip.ParseAddr(strings.TrimSpace(t))
		if err != nil {
			return nil, falsch("Die Adresse „" + t + "“ ist ungültig. Erwartet wird zum Beispiel 192.168.1.20.")
		}
		if k := ip.Unmap().WithZone("").String(); !slices.Contains(ips, k) {
			ips = append(ips, k)
		}
	}
	if len(ips) == 0 {
		return nil, falsch("Das Gerät braucht mindestens eine IP-Adresse, sonst wird es nicht erkannt.")
	}
	if x.MAC != "" {
		if x.MAC = einstellungen.MAC(x.MAC); x.MAC == "" {
			return nil, falsch("Die MAC-Adresse ist ungültig. Erwartet wird zum Beispiel aa:bb:cc:00:11:22.")
		}
	}
	id := a.PathValue("id")
	alt := id
	err := s.aendere(a, func(e *einst) error {
		i := slices.IndexFunc(e.Geraete, func(g einstellungen.Geraet) bool { return g.ID == id })
		if i < 0 {
			if _, err := netip.ParseAddr(id); err != nil && id != "neu" {
				return errUnbekannt
			}
			id = einstellungen.NeueID()
			e.Geraete = append(e.Geraete, einstellungen.Geraet{ID: id})
			i = len(e.Geraete) - 1
		}
		g := &e.Geraete[i]
		g.Name, g.Symbol, g.Gruppe, g.IPs, g.MAC = x.Name, x.Symbol, x.Gruppe, ips, x.MAC
		if x.MACs != nil {
			g.MACs = nil
			for _, t := range *x.MACs {
				if m := einstellungen.MAC(t); m == "" {
					return falsch("Die MAC-Adresse „" + t + "“ ist ungültig.")
				} else if m != g.MAC && !slices.Contains(g.MACs, m) {
					g.MACs = append(g.MACs, m)
				}
			}
		}
		g.MACs = slices.DeleteFunc(slices.Clone(g.MACs), func(m string) bool { return m == g.MAC })
		return nil
	})
	if err == nil {
		s.Meldungen.Kenne(append([]string{id}, ips...)...)
		if alt != id && alt != "neu" {
			s.Waechter.HaengeUm(alt, id)
		}
	}
	return map[string]string{"id": id}, err
}

func (s *Server) geraetLoeschen(a *anfrage) (any, error) {
	id := a.PathValue("id")
	err := s.aendere(a, func(e *einst) error {
		n := len(e.Geraete)
		e.Geraete = slices.DeleteFunc(e.Geraete, func(g einstellungen.Geraet) bool { return g.ID == id })
		if len(e.Geraete) == n {
			return errUnbekannt
		}
		e.EntferneZiel("d:" + id)
		return nil
	})
	if err == nil {
		s.Waechter.Loesche(id)
		err = s.Anfragen.Entferne(func(w Wunsch) bool { return w.Geraet == id })
	}
	return nil, err
}

func (s *Server) gruppeSetzen(a *anfrage) (any, error) {
	var x struct {
		einstellungen.Gruppe
		// Fehlt eine Liste, bleibt die Zuordnung, wie sie ist. Adressen
		// unbekannter Geräte legen diese Geräte an.
		Geraete *[]string `json:"geraete"`
		Netze   *[]string `json:"netze"`
		Arten   *[]string `json:"arten"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	g := x.Gruppe
	if err := pruefeName(&g.Name); err != nil {
		return nil, err
	}
	ordne := func(e *einst) error {
		if x.Geraete != nil {
			for i := range e.Geraete {
				y := &e.Geraete[i]
				if slices.Contains(*x.Geraete, y.ID) {
					y.Gruppe = g.ID
				} else if y.Gruppe == g.ID {
					y.Gruppe = ""
				}
			}
			for _, id := range *x.Geraete {
				if slices.ContainsFunc(e.Geraete, func(y einstellungen.Geraet) bool { return y.ID == id }) {
					continue
				}
				ip, err := netip.ParseAddr(id)
				if err != nil {
					return errUnbekannt
				}
				k := s.Erkennung.Zu(ip)
				neu := einstellungen.Geraet{ID: einstellungen.NeueID(), Name: k.Name, Symbol: k.Art, Gruppe: g.ID, IPs: []string{ip.String()}, MAC: k.MAC}
				if neu.Name == "" {
					neu.Name = ip.String()
				}
				e.Geraete = append(e.Geraete, neu)
			}
		}
		if x.Netze != nil {
			for i := range e.Netze {
				if y := &e.Netze[i]; slices.Contains(*x.Netze, y.ID) {
					y.Gruppe = g.ID
				} else if y.Gruppe == g.ID {
					y.Gruppe = ""
				}
			}
		}
		if x.Arten != nil {
			maps.DeleteFunc(e.Erkennung.Gruppen, func(_, y string) bool { return y == g.ID })
			if e.Erkennung.Gruppen == nil {
				e.Erkennung.Gruppen = map[string]string{}
			}
			for _, y := range *x.Arten {
				e.Erkennung.Gruppen[y] = g.ID
			}
		}
		return nil
	}
	err := s.aendere(a, func(e *einst) error {
		if slices.ContainsFunc(e.Gruppen, func(x einstellungen.Gruppe) bool { return x.ID != g.ID && strings.EqualFold(x.Name, g.Name) }) {
			return falsch("Diese Gruppe gibt es schon.")
		}
		if i := slices.IndexFunc(e.Gruppen, func(x einstellungen.Gruppe) bool { return x.ID == g.ID }); i >= 0 {
			e.Gruppen[i] = g
			return ordne(e)
		}
		g.ID = einstellungen.NeueID()
		e.Gruppen = append(e.Gruppen, g)
		return ordne(e)
	})
	return g, err
}

func (s *Server) gruppeLoeschen(a *anfrage) (any, error) {
	id := a.PathValue("id")
	return nil, s.aendere(a, func(e *einst) error {
		n := len(e.Gruppen)
		e.Gruppen = slices.DeleteFunc(e.Gruppen, func(g einstellungen.Gruppe) bool { return g.ID == id })
		if len(e.Gruppen) == n {
			return errUnbekannt
		}
		for i := range e.Geraete {
			if e.Geraete[i].Gruppe == id {
				e.Geraete[i].Gruppe = ""
			}
		}
		e.EntferneZiel("g:" + id)
		return nil
	})
}

func (s *Server) netzLoeschen(a *anfrage) (any, error) {
	id := a.PathValue("id")
	return nil, s.aendere(a, func(e *einst) error {
		n := len(e.Netze)
		e.Netze = slices.DeleteFunc(e.Netze, func(x einstellungen.Netz) bool { return x.ID == id })
		if len(e.Netze) == n {
			return errUnbekannt
		}
		e.EntferneZiel("n:" + id)
		return nil
	})
}

// Listen und Auflösung

func (s *Server) listeSetzen(a *anfrage) (any, error) {
	var x struct {
		ID      string   `json:"id"`      // vorhandene Liste ändern
		Katalog string   `json:"katalog"` // oder aus dem Katalog hinzufügen
		Adresse string   `json:"adresse"` // oder eine eigene
		Fuer    []string `json:"fuer"`
		An      *bool    `json:"an"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	var neu *einstellungen.Liste
	if x.Katalog != "" {
		for _, k := range einstellungen.Katalog() {
			if k.ID == x.Katalog {
				neu = &k.Liste
			}
		}
		if neu == nil {
			return nil, errUnbekannt
		}
	} else if x.ID == "" {
		u, err := url.Parse(strings.TrimSpace(x.Adresse))
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return nil, falsch("Gib eine vollständige Adresse ein, die mit https:// beginnt.")
		}
		neu = &einstellungen.Liste{ID: einstellungen.NeueID(), Name: u.Hostname(), Von: u.Hostname(), Ausgabe: "Eigene Liste", Text: "Von dir hinzugefügt.", Quelle: u.String(), Lizenz: "Unbekannt", Adressen: []string{u.String()}, Fuer: []string{"alle"}, An: true}
	}
	return nil, s.aendere(a, func(e *einst) error {
		if neu != nil {
			for _, l := range e.Listen {
				if l.ID == neu.ID || slices.Equal(l.Adressen, neu.Adressen) {
					return falsch("Diese Liste ist schon dabei.")
				}
			}
			e.Listen = append(e.Listen, *neu)
			return nil
		}
		for i := range e.Listen {
			l := &e.Listen[i]
			if l.ID != x.ID {
				continue
			}
			if x.Fuer != nil {
				l.Fuer = x.Fuer
			}
			if x.An != nil {
				l.An = *x.An
			}
			return nil
		}
		return errUnbekannt
	})
}

func (s *Server) listeLoeschen(a *anfrage) (any, error) {
	id := a.PathValue("id")
	return nil, s.aendere(a, func(e *einst) error {
		n := len(e.Listen)
		e.Listen = slices.DeleteFunc(e.Listen, func(l einstellungen.Liste) bool { return l.ID == id })
		if len(e.Listen) == n {
			return errUnbekannt
		}
		return nil
	})
}

func (s *Server) aufloesung(a *anfrage) (any, error) {
	var x einstellungen.Aufl
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	return nil, s.aendere(a, func(e *einst) error { e.Aufloesung = x; return nil })
}

// Benutzer und Freigabe-Anfragen

func (s *Server) benutzerSetzen(a *anfrage) (any, error) {
	var x struct {
		ID       string   `json:"id"`
		Name     string   `json:"name"`
		Rolle    string   `json:"rolle"`
		Gruppen  []string `json:"gruppen"`
		Geraete  []string `json:"geraete"`
		Passwort string   `json:"passwort"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	b, err := s.Konten.Setze(Benutzer{ID: x.ID, Name: x.Name, Rolle: x.Rolle, Gruppen: x.Gruppen, Geraete: x.Geraete}, x.Passwort, false)
	return b, err
}

func (s *Server) benutzerLoeschen(a *anfrage) (any, error) {
	id := a.PathValue("id")
	if id == a.b.ID {
		return nil, falsch("Dein eigenes Konto kannst du nicht entfernen.")
	}
	err := s.Konten.Entferne(id)
	if err == nil {
		err = s.Anfragen.Entferne(func(w Wunsch) bool { return w.Benutzer == id })
	}
	return nil, err
}

func (s *Server) anfrageStellen(a *anfrage) (any, error) {
	var x Wunsch
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	if x.Domain == "" && x.Konto == "" {
		return nil, falsch("Gib eine gültige Domain ein, zum Beispiel beispiel.de.")
	}
	if !a.sichtb.sieht(x.Geraet) {
		return nil, errRecht
	}
	w, _ := a.sichtb.z.WerID(x.Geraet)
	return nil, s.wuensche(a.sichtb.z, a.b, w, x)
}

func (s *Server) anfrageEntscheiden(a *anfrage) (any, error) {
	var x struct {
		Erlauben bool `json:"erlauben"`
		Minuten  int  `json:"minuten"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	if h := s.Verbund.Folgt(); h != nil {
		return nil, falsch("Beantworte das auf dem Hauptserver " + h.Adresse + ".")
	}
	id := a.PathValue("id")
	l := s.Anfragen.Alle()
	i := slices.IndexFunc(l, func(w Wunsch) bool { return w.ID == id })
	if i < 0 {
		return nil, errUnbekannt
	}
	w := l[i]
	if !a.sichtb.sieht(w.Geraet) {
		return nil, errRecht
	}
	if x.Erlauben && w.Art == "zeit" {
		if x.Minuten == 0 {
			x.Minuten = w.Minuten
		}
		if err := s.gibZeit(a.sichtb, w.Konto, w.Geraet, x.Minuten); err != nil {
			return nil, err
		}
	} else if x.Erlauben {
		err := s.aendere(a, func(e *einst) error {
			e.Regeln = append(e.Regeln, einstellungen.Regel{ID: einstellungen.NeueID(), Erlauben: true, Domain: w.Domain, Fuer: []string{"d:" + w.Geraet}, An: true})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return nil, s.Anfragen.Entferne(func(y Wunsch) bool { return y.ID == id })
}
