package web

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/meldungen"
	arten "dnsblocker/internal/meldungen/vorgaben"
	"dnsblocker/internal/regeln"
	"dnsblocker/internal/waechter"
)

// Meldungen

func (s *Server) meldungen(*anfrage) (any, error) {
	return map[string]any{"ereignisse": s.Meldungen.Letzte(200), "wege": s.Meldungen.Wege(), "arten": arten.Arten, "einstellungen": s.Kern.Einstellungen().Meldungen}, nil
}

func (s *Server) meldungenSetzen(a *anfrage) (any, error) {
	x := s.Kern.Einstellungen().Kopie().Meldungen
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	return nil, s.aendere(a, func(e *einst) error { e.Meldungen = x; return nil })
}

func (s *Server) meldungenGelesen(a *anfrage) (any, error) {
	var x struct {
		IDs []string `json:"ids"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	s.Meldungen.Gelesen(x.IDs...)
	return nil, nil
}

func (s *Server) meldungenLeeren(*anfrage) (any, error) { s.Meldungen.Leere(); return nil, nil }

func pruefeWeg(w string) error {
	if !slices.Contains(arten.Wege, w) && !strings.HasPrefix(w, arten.Kind) {
		return errUnbekannt
	}
	return nil
}

func (s *Server) meldungenTesten(a *anfrage) (any, error) {
	w := a.PathValue("weg")
	if err := pruefeWeg(w); err != nil {
		return nil, err
	}
	ctx, stopp := context.WithTimeout(a.Context(), 30*time.Second)
	defer stopp()
	return nil, s.Meldungen.Teste(ctx, w)
}

func (s *Server) meldungenGeheimnis(a *anfrage) (any, error) {
	var x struct {
		Wert string `json:"wert"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	w := a.PathValue("weg")
	if err := pruefeWeg(w); err != nil {
		return nil, err
	}
	return nil, s.Meldungen.SetzeGeheimnis(w, x.Wert)
}

// VerbindeMeldungen gibt dem Dienst, was er über Geräte und Woche wissen muss.
func (s *Server) VerbindeMeldungen(m *meldungen.Dienst) {
	s.Meldungen = m
	m.Kennung = func(ip netip.Addr) (string, string) {
		k := s.Erkennung.Zu(ip)
		return k.MAC, k.Name
	}
	m.Protokolliert = s.protokolliert
	m.Regeln = s.Kern.Jetzt
	m.Bericht = s.wochenbericht
	for _, g := range s.Kern.Einstellungen().Geraete {
		m.Kenne(append(append([]string{g.ID}, g.IPs...), g.AlleMACs()...)...)
	}
	// Wer in den letzten Wochen schon da war, ist nach einem Update nicht neu.
	for id := range s.Statistik.Werte(30).Geraete {
		m.Kenne(id)
	}
}

// protokolliert ist falsch, wenn zu einem Gerät keine Domains stehen sollen.
func (s *Server) protokolliert(geraet string) bool {
	l := s.Kern.Einstellungen().Log
	return l.Umfang == einstellungen.LogVoll && !slices.Contains(l.Ohne, geraet)
}

// Beobachte meldet Störungen, bis ctx endet.
func (s *Server) Beobachte(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.Meldungen.Zustand(arten.Aufloesung, "", "", s.Reserve.Gestoert())
		if h := s.Verbund.Folgt(); h != nil {
			s.Meldungen.Zustand(arten.Server, h.ID, h.Meldung.Name, !h.Zuletzt.IsZero() && time.Since(h.Zuletzt) > 2*time.Minute)
		}
		for _, n := range s.Verbund.Nebenserver() {
			s.Meldungen.Zustand(arten.Server, n.ID, n.Meldung.Name, !n.Zuletzt.IsZero() && time.Since(n.Zuletzt) > 2*time.Minute)
		}
		staende := s.Kern.Listen()
		for i, l := range s.Kern.Einstellungen().Listen {
			if i < len(staende) {
				s.Meldungen.Zustand(arten.Liste, l.ID, l.Name, l.An && staende[i].Fehler != "")
			}
		}
	}
}

func (s *Server) wochenbericht(jetzt time.Time) (meldungen.Nachricht, bool) {
	z := s.Kern.Jetzt()
	e := z.Einstellungen()
	ziele := e.Meldungen.Bericht.Ziele
	zu := func(id string) (aus []string) {
		w, da := z.WerID(kennung(z, id))
		if !da {
			return nil
		}
		for _, x := range ziele {
			if regeln.Betrifft([]string{x}, w) {
				aus = append(aus, x)
			}
		}
		return aus
	}
	woche, vorwoche := meldungen.Zaehle(s.Statistik.Werte(meldungen.BerichtTage), zu)
	l := []meldungen.Person{}
	for _, x := range ziele {
		p := meldungen.Person{Name: zielName(e, x), Woche: woche[x], Vorwoche: vorwoche[x]}
		for _, g := range e.Geraete {
			w, _ := z.WerID(g.ID)
			if !regeln.Betrifft([]string{x}, w) {
				continue
			}
			for _, k := range e.Kinder.Zeiten {
				if !k.An || !regeln.Betrifft(k.Fuer, w) {
					continue
				}
				name := k.Name
				if strings.HasPrefix(x, "g:") {
					name += " (" + g.Name + ")"
				}
				p.Konten = append(p.Konten, meldungen.Konto{Name: name,
					Woche:    s.Zeiten.Verlauf(k.ID, w.Schluessel(), jetzt.AddDate(0, 0, -1)),
					Vorwoche: s.Zeiten.Verlauf(k.ID, w.Schluessel(), jetzt.AddDate(0, 0, -8))})
			}
		}
		l = append(l, p)
	}
	if len(l) == 0 {
		return meldungen.Nachricht{}, false
	}
	n, err := meldungen.Wochenbericht(jetzt, l)
	return n, err == nil
}

func zielName(e *einst, ziel string) string {
	art, id, _ := strings.Cut(ziel, ":")
	for _, g := range e.Gruppen {
		if art == "g" && g.ID == id {
			return g.Name
		}
	}
	for _, g := range e.Geraete {
		if art == "d" && g.ID == id {
			return g.Name
		}
	}
	return ziel
}

// Wächter

// VerbindeWaechter bindet die Beobachtung der Geräte ein.
func (s *Server) VerbindeWaechter(w *waechter.Dienst) {
	s.Waechter = w
	w.Art = s.geraeteart
	w.Protokolliert = s.protokolliert
	w.Auffaellig = func(f waechter.Fund) {
		n := ""
		if x, da := s.Kern.Jetzt().WerID(f.Geraet); da {
			n = x.Name
		}
		s.Meldungen.Melde(meldungen.Ereignis{Art: arten.Auffaellig, Geraet: f.Geraet, Name: n, Titel: f.Titel, Text: f.Text})
	}
}

// geraeteart nimmt das von Hand gewählte Symbol, sonst die Schätzung.
func (s *Server) geraeteart(id string, ip netip.Addr) string {
	for _, g := range s.Kern.Einstellungen().Geraete {
		if g.ID == id && g.Symbol != "" && g.Symbol != "globe" {
			return g.Symbol
		}
	}
	return s.Erkennung.Art(ip)
}

func (s *Server) waechterStand(*anfrage) (any, error) {
	e := s.Kern.Einstellungen()
	l := []waechter.Stand{}
	for _, g := range e.Geraete {
		if x, da := s.Waechter.Stand(g.ID); da {
			x.Ziele = nil // nur in der Einzelansicht
			l = append(l, x)
		}
	}
	return map[string]any{"einstellungen": e.Waechter, "offen": s.Waechter.Offene(), "geraete": l}, nil
}

func (s *Server) waechterGeraet(a *anfrage) (any, error) {
	x, da := s.Waechter.Stand(a.PathValue("geraet"))
	if !da {
		return nil, errUnbekannt
	}
	return x, nil
}

func (s *Server) waechterSetzen(a *anfrage) (any, error) {
	x := s.Kern.Einstellungen().Kopie().Waechter
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	return nil, s.aendere(a, func(e *einst) error { e.Waechter = x; return nil })
}

func (s *Server) waechterTun(a *anfrage) (any, error) {
	var x struct {
		Aktion string `json:"aktion"`
		Fund   string `json:"fund"`
		Domain string `json:"domain"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	id, da := a.PathValue("geraet"), false
	switch x.Aktion {
	case "in_ordnung":
		da = s.Waechter.InOrdnung(id, x.Fund)
	case "verwerfen":
		da = s.Waechter.Verwirf(id, x.Fund)
	case "erlauben":
		da = s.Waechter.Erlaube(id, x.Domain)
	case "vergessen":
		da = s.Waechter.Vergiss(id, x.Domain)
	case "neu_lernen":
		da = s.Waechter.LerneNeu(id)
	default:
		return nil, falsch("Diese Aktion gibt es nicht.")
	}
	if !da {
		return nil, errUnbekannt
	}
	return nil, nil
}

// waechterErklaeren fragt die KI. Gerät und Netz bleiben dabei immer ungenannt.
func (s *Server) waechterErklaeren(a *anfrage) (any, error) {
	var x struct {
		Fund string `json:"fund"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	e := s.Kern.Einstellungen()
	if !e.KI.Waechter {
		return nil, falsch("Auffällige Geräte darf die KI nach deinen Einstellungen nicht erklären.")
	}
	id := a.PathValue("geraet")
	for _, f := range s.Waechter.Offene() {
		if f.ID != x.Fund || f.Geraet != id {
			continue
		}
		namen := eigeneDomains(e)
		for _, g := range e.Geraete {
			namen = append(namen, g.Name)
		}
		for _, b := range s.Konten.Alle() {
			namen = append(namen, b.Name)
		}
		system, frage := waechter.KIText(f, s.geraeteart(id, netip.Addr{}), namen...)
		t, err := s.frageKI(a.Context(), inSprache(a.Request, system), frage)
		return map[string]string{"antwort": t}, err
	}
	return nil, errUnbekannt
}

// Betrugsschutz

func (s *Server) betrugStand(*anfrage) (any, error) {
	return map[string]any{"einstellungen": s.Kern.Einstellungen().Betrug, "quellen": s.Betrug.Quellen()}, nil
}

func (s *Server) betrugSetzen(a *anfrage) (any, error) {
	x := s.Kern.Einstellungen().Kopie().Betrug
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	return nil, s.aendere(a, func(e *einst) error { e.Betrug = x; return nil })
}
