package web

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"time"

	"dnsblocker/internal/ausfall"
	"dnsblocker/internal/verbund"
)

// Zwei Server: Zustand, Kopplung und gemeinsame Adresse.

// So lange gilt ein Server nach dem letzten Abgleich noch als erreichbar.
const abgleichFrist = 20 * time.Second

type haServer struct {
	Hier        bool      `json:"hier"`
	ID          string    `json:"id"` // Kennung der Kopplung, leer für diesen Server
	Name        string    `json:"name"`
	Adresse     string    `json:"adresse"`
	Rolle       string    `json:"rolle"` // haupt, neben oder leer
	Erreichbar  bool      `json:"erreichbar"`
	DNS         string    `json:"dns"` // gesund, begrenzt, stumm, unbekannt
	Haelt       bool      `json:"haelt"`
	Seit        time.Time `json:"seit"`
	Zuletzt     time.Time `json:"zuletzt"`
	Anfragen    uint32    `json:"anfragen"`
	Blockiert   uint32    `json:"blockiert"`
	System      string    `json:"system"`
	Programm    string    `json:"programm"`
	Oberflaeche string    `json:"oberflaeche"`
	// Nur beim Nebenserver, vom Hauptserver aus gesehen
	Gleich     bool      `json:"gleich"`
	GleichSeit time.Time `json:"gleich_seit"`
	Abgelehnt  string    `json:"abgelehnt"`
}

type haWechsel struct {
	Zeit  time.Time `json:"zeit"`
	Name  string    `json:"name"`
	Hier  bool      `json:"hier"`
	Grund string    `json:"grund"`
}

func guete(g ausfall.Guete) string {
	return map[ausfall.Guete]string{ausfall.Stumm: "stumm", ausfall.Begrenzt: "begrenzt", ausfall.Gesund: "gesund"}[g]
}

// ueber ist die Adresse dieses Servers, unter der die Anfrage ankam.
func ueber(r *http.Request) netip.Addr {
	a, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if a == nil {
		return netip.Addr{}
	}
	p, _ := netip.ParseAddrPort(a.String())
	return p.Addr().Unmap().WithZone("")
}

func (s *Server) ha(a *anfrage) (any, error) {
	e, z, jetzt := s.Kern.Einstellungen(), s.Ausfall.Zustand(), time.Now()
	folgt, neben := s.Verbund.Folgt(), s.Verbund.Nebenserver()
	hier := ueber(a.Request)
	gemeinsam := e.Ausfall.An && hier.IsValid() && (hier == e.Ausfall.Adresse || hier == e.Ausfall.Adresse6)

	seite := func(m verbund.Meldung, ip netip.Addr) haServer {
		x := haServer{Name: m.Name, Seit: m.Seit, Anfragen: m.Anfragen, Blockiert: m.Blockiert, System: m.System, Programm: m.Programm}
		if ip.IsValid() {
			x.Adresse = ip.String()
			if m.Port != "" {
				x.Oberflaeche = "http://" + net.JoinHostPort(ip.String(), m.Port)
			}
		}
		return x
	}
	eigene := hier
	if gemeinsam {
		eigene = eigeneAdresse(e.Ausfall)
	}
	ich := seite(s.Meldung(), eigene)
	ich.Hier, ich.Erreichbar, ich.Haelt, ich.Zuletzt, ich.DNS = true, true, z.Haelt, jetzt, guete(z.Guete)
	if z.Stufe == "aus" || z.Stufe == "fehler" {
		// Ohne gemeinsame Adresse prüft der Dienst nicht von selbst.
		ich.DNS = guete(s.Ausfall.Gesund(a.Context()))
	}
	if folgt != nil {
		ich.Rolle = "neben"
	} else if len(neben) > 0 {
		ich.Rolle = "haupt"
	}
	server := []haServer{ich}
	fern := func(m verbund.Meldung, id, rolle string, ip netip.Addr, zuletzt time.Time) {
		x := seite(m, ip)
		x.ID, x.Rolle, x.Zuletzt = id, rolle, zuletzt
		x.Erreichbar = !zuletzt.IsZero() && jetzt.Sub(zuletzt) < abgleichFrist
		if x.Name == "" {
			x.Name = "Anderer Server"
		}
		x.DNS = "unbekannt"
		if x.Erreichbar && !m.Seit.IsZero() {
			x.DNS = map[bool]string{true: "begrenzt", false: "gesund"}[m.Gestoert]
		}
		// Der Herzschlag ist schneller und genauer als der Abgleich.
		if e.Ausfall.An && e.Ausfall.Partner == id && z.Stufe != "aus" && z.Stufe != "fehler" {
			x.Erreichbar = x.Erreichbar || z.PartnerDa
			x.Haelt = z.PartnerDa && !z.Haelt && z.Stufe == "bereit"
			if z.PartnerDa {
				x.DNS = guete(z.Partner)
			}
		}
		server = append(server, x)
	}
	abgleich := map[string]any{"zuletzt": time.Time{}, "fehler": ""}
	if folgt != nil {
		fern(folgt.Meldung, folgt.ID, "haupt", folgt.IP, folgt.Zuletzt)
		abgleich["zuletzt"], abgleich["fehler"] = folgt.Zuletzt, folgt.Fehler
		abgleich["gleich"], abgleich["gleich_seit"] = folgt.Gleich, folgt.GleichSeit
	}
	for _, n := range neben {
		fern(n.Meldung, n.ID, "neben", n.IP, n.Zuletzt)
		x := &server[len(server)-1]
		x.Gleich, x.GleichSeit, x.Abgelehnt = n.Gleich, n.GleichSeit, n.Meldung.Abgelehnt
	}
	wechsel := []haWechsel{}
	for _, w := range s.Ausfall.Verlauf() {
		wechsel = append(wechsel, haWechsel{w.Zeit, w.Halter, w.Hier, w.Grund})
	}
	return map[string]any{
		"gekoppelt": folgt != nil || len(neben) > 0, "hier": ich.Name, "jetzt": jetzt,
		"ueber":     map[string]any{"adresse": hier, "gemeinsam": gemeinsam},
		"server":    server,
		"gemeinsam": map[string]any{"einstellungen": e.Ausfall, "stufe": z.Stufe, "text": z.Text, "haelt": z.Haelt, "adressen": z.Adressen, "seit": z.Seit, "hinweise": z.Hinweise},
		"wechsel":   wechsel, "abgleich": abgleich, "pruefungen": s.Verbund.Pruefungen(),
		"moeglich": runtime.GOOS == "linux",
	}, nil
}

// eigeneAdresse sucht die feste Adresse dieses Servers im Netz der gemeinsamen.
func eigeneAdresse(e ausfall.Einstellungen) netip.Addr {
	l, _ := net.InterfaceAddrs()
	for _, x := range l {
		p, err := netip.ParsePrefix(x.String())
		if err == nil && p.Addr() != e.Adresse && p.Addr() != e.Adresse6 && p.Bits() < p.Addr().BitLen() && p.Contains(e.Adresse) {
			return p.Addr()
		}
	}
	return netip.Addr{}
}

type haAntrag struct {
	Einstellungen ausfall.Einstellungen `json:"einstellungen"`
}

// haPruefen geht die Voraussetzungen durch, ändert aber nichts.
func (s *Server) haPruefen(a *anfrage) (any, error) {
	var x haAntrag
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	ctx, stopp := context.WithTimeout(a.Context(), 30*time.Second)
	defer stopp()
	return map[string]any{"schritte": s.Ausfall.Pruefe(ctx, x.Einstellungen)}, nil
}

func (s *Server) haSetzen(a *anfrage) (any, error) {
	var x haAntrag
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	n, alt := x.Einstellungen, s.Kern.Einstellungen().Ausfall
	if s.Verbund.Folgt() != nil {
		// Alles andere käme beim nächsten Abgleich vom Hauptserver zurück.
		erlaubt := alt
		erlaubt.Schnittstelle = n.Schnittstelle
		if n != erlaubt {
			return nil, falsch("Die gemeinsame Adresse stellst du am Hauptserver ein. Hier geht nur der Netzwerkanschluss.")
		}
	}
	if n.An && !slices.ContainsFunc(s.Verbund.Nebenserver(), func(y verbund.Neben) bool { return y.ID == n.Partner }) && s.Verbund.Folgt() == nil {
		return nil, falsch("Kopple zuerst den zweiten Server.")
	}
	if n.An && n != alt {
		ctx, stopp := context.WithTimeout(a.Context(), 30*time.Second)
		defer stopp()
		for _, p := range s.Ausfall.Pruefe(ctx, n) {
			if p.Stand == "fehler" {
				return nil, falsch(p.Titel + ": " + p.Text)
			}
		}
	}
	return nil, s.aendere(a, func(e *einst) error { e.Ausfall = n; return nil })
}

// haUebergeben lässt den anderen Server übernehmen, etwa vor Wartungsarbeiten.
func (s *Server) haUebergeben(a *anfrage) (any, error) {
	ctx, stopp := context.WithTimeout(context.WithoutCancel(a.Context()), 10*time.Second)
	defer stopp()
	return nil, s.Ausfall.Uebergib(ctx)
}

func (s *Server) verbundPruefen(a *anfrage) (any, error) {
	var x struct {
		Fingerabdruck string `json:"fingerabdruck"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	return nil, s.Verbund.Bestaetige(context.WithoutCancel(a.Context()), a.PathValue("id"), x.Fingerabdruck)
}

// verbundErneut gleicht sofort ab und überträgt dabei alles noch einmal.
func (s *Server) verbundErneut(a *anfrage) (any, error) {
	ctx, stopp := context.WithTimeout(context.WithoutCancel(a.Context()), 20*time.Second)
	defer stopp()
	return nil, s.Verbund.Erneut(ctx)
}

func (s *Server) verbundVerwerfen(a *anfrage) (any, error) {
	s.Verbund.Verwirf(a.PathValue("id"))
	return nil, nil
}

// rechnername ist leer, wenn das System keinen nennt.
func rechnername() string {
	n, _ := os.Hostname()
	return n
}
