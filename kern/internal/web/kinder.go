package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/meldungen"
	arten "dnsblocker/internal/meldungen/vorgaben"
	"dnsblocker/internal/regeln"
	"dnsblocker/internal/verbund"
)

// Sehzeiten und Kinderschutz

func (s *Server) zeitSetzen(a *anfrage) (any, error) {
	var k einstellungen.Zeitkonto
	if err := a.lies(&k); err != nil {
		return nil, err
	}
	if err := pruefeName(&k.Name); err != nil {
		return nil, err
	}
	if !a.sichtb.darf(k.Fuer) {
		return nil, fehler{http.StatusForbidden, "Du darfst nur Zeiten für deine Gruppen und deren Geräte festlegen."}
	}
	k.Seit = time.Now().Format(time.DateOnly)
	err := s.aendere(a, func(e *einst) error {
		l := e.Kinder.Zeiten
		i := slices.IndexFunc(l, func(x einstellungen.Zeitkonto) bool { return x.ID == k.ID })
		if i < 0 {
			k.ID = einstellungen.NeueID()
			e.Kinder.Zeiten = append(l, k)
			return nil
		}
		if !a.sichtb.darf(l[i].Fuer) {
			return errRecht
		}
		// Kleine Änderungen lassen Erspartes und Verbrauchtes stehen.
		if alt := l[i]; alt.Seit != "" && (alt.Mitnehmen > 0 || k.Mitnehmen == 0) {
			k.Seit = alt.Seit
		}
		l[i] = k
		return nil
	})
	return k, err
}

func (s *Server) zeitLoeschen(a *anfrage) (any, error) {
	id := a.PathValue("id")
	err := s.aendere(a, func(e *einst) error {
		l := e.Kinder.Zeiten
		i := slices.IndexFunc(l, func(x einstellungen.Zeitkonto) bool { return x.ID == id })
		if i < 0 {
			return errUnbekannt
		}
		if !a.sichtb.darf(l[i].Fuer) {
			return errRecht
		}
		e.Kinder.Zeiten = slices.Delete(l, i, i+1)
		return nil
	})
	if err == nil {
		err = s.Anfragen.Entferne(func(w Wunsch) bool { return w.Konto == id })
	}
	return nil, err
}

func (s *Server) zeitBonus(a *anfrage) (any, error) {
	var x struct {
		Geraet  string `json:"geraet"`
		Minuten int    `json:"minuten"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	return nil, s.gibZeit(a.sichtb, a.PathValue("id"), x.Geraet, x.Minuten)
}

// gibZeit bucht Bonuszeit. Außerhalb der erlaubten Uhrzeit öffnet sie das
// Internet für genau diese Dauer.
func (s *Server) gibZeit(b sicht, konto, geraet string, min int) error {
	if min == 0 || min < -regeln.OhneGrenze || min > regeln.OhneGrenze {
		return falsch("Diese Dauer ist nicht möglich.")
	}
	jetzt := time.Now()
	k, da := b.z.Kontostand(konto, geraet, jetzt)
	if !da {
		return errUnbekannt
	}
	if k.Konto.Gemeinsam {
		if !b.darf(k.Konto.Fuer) {
			return errRecht
		}
		geraet = regeln.Alle
	} else {
		if !b.sieht(geraet) {
			return errRecht
		}
		w, da := b.z.WerID(geraet)
		if !da || !regeln.Betrifft(k.Konto.Fuer, w) {
			return errUnbekannt
		}
	}
	var offen time.Time
	if min >= regeln.OhneGrenze {
		offen = time.Date(jetzt.Year(), jetzt.Month(), jetzt.Day()+1, 0, 0, 0, 0, time.Local)
	} else if min > 0 && draussen(k, jetzt) {
		offen = jetzt.Add(time.Duration(min) * time.Minute)
	}
	return s.Zeiten.Gib(konto, geraet, min, offen, jetzt)
}

// draussen: Die Uhrzeit liegt außerhalb, auch wenn schon die Dauer sperrt.
func draussen(k regeln.Kontostand, jetzt time.Time) bool {
	t := jetzt.Format("15:04")
	return k.Von != "" && t < k.Von || k.Bis != "" && t >= k.Bis
}

// befristet setzt oder beendet Hausaufgabenzeit und Internet-Pause.
func (s *Server) befristet(feld func(*einstellungen.Kinder) *[]einstellungen.Lernzeit) func(*anfrage) (any, error) {
	return func(a *anfrage) (any, error) { return s.setzeBefristet(a, feld) }
}

func (s *Server) setzeBefristet(a *anfrage, feld func(*einstellungen.Kinder) *[]einstellungen.Lernzeit) (any, error) {
	var x struct {
		Ziel    string `json:"ziel"`
		Minuten int    `json:"minuten"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	if !a.sichtb.darf([]string{x.Ziel}) {
		return nil, errRecht
	}
	if x.Minuten < 0 || x.Minuten > 600 {
		return nil, falsch("Diese Dauer ist nicht möglich.")
	}
	return nil, s.aendere(a, func(e *einst) error {
		jetzt := time.Now()
		l := feld(&e.Kinder)
		*l = slices.DeleteFunc(*l, func(l einstellungen.Lernzeit) bool { return l.Ziel == x.Ziel || jetzt.After(l.Bis) })
		if x.Minuten > 0 {
			*l = append(*l, einstellungen.Lernzeit{Ziel: x.Ziel, Bis: jetzt.Add(time.Duration(x.Minuten) * time.Minute)})
		}
		return nil
	})
}

func (s *Server) kinderSetzen(a *anfrage) (any, error) {
	var x struct {
		Ziel       string `json:"ziel"`
		SafeSearch *bool  `json:"safesearch"`
		NurErlaubt *bool  `json:"nur_erlaubt"`
		LernWahl   *struct {
			einstellungen.Lernwahl
			Weg bool `json:"weg"` // wieder wie die Gruppe oder wie voreingestellt
		} `json:"lern_wahl"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	if !a.sichtb.darf([]string{x.Ziel}) {
		return nil, errRecht
	}
	return nil, s.aendere(a, func(e *einst) error {
		schalte := func(l *[]string, an *bool) {
			if an == nil {
				return
			}
			*l = slices.DeleteFunc(*l, func(y string) bool { return y == x.Ziel })
			if *an {
				*l = append(*l, x.Ziel)
			}
		}
		schalte(&e.DNS.SafeSearch, x.SafeSearch)
		schalte(&e.Kinder.NurErlaubt, x.NurErlaubt)
		if l := x.LernWahl; l != nil {
			k := &e.Kinder
			k.LernWahl = slices.DeleteFunc(k.LernWahl, func(y einstellungen.Lernwahl) bool { return y.Ziel == x.Ziel })
			if l.Ziel = x.Ziel; !l.Weg {
				k.LernWahl = append(k.LernWahl, l.Lernwahl)
			}
		}
		return nil
	})
}

type kontoZeile struct {
	Geraet  string `json:"geraet"`
	Name    string `json:"name"`
	Genutzt int    `json:"genutzt"`
	Erlaubt int    `json:"erlaubt"`
	Rest    int    `json:"rest"`
	Bonus   int    `json:"bonus"`
	// Aus den Vortagen und im Kontingent der Woche oder des Monats.
	Angespart  int    `json:"angespart"`
	GesamtRest int    `json:"gesamt_rest"`
	Grund      string `json:"grund"`
	Code       string `json:"code"`
	Verlauf    [7]int `json:"verlauf"`
}

type kontoAus struct {
	einstellungen.Zeitkonto
	Aenderbar bool         `json:"aenderbar"`
	Andere    bool         `json:"andere"`
	Stand     []kontoZeile `json:"stand"`
}

// kinder ist der Teil von stand für den Kinderschutz.
func (s *Server) kinder(a *anfrage, geraete []geraetAus, betrifft func(string) bool) map[string]any {
	z, jetzt := a.sichtb.z, time.Now()
	k := z.Einstellungen().Kinder
	zeilen := map[string][]kontoZeile{}
	for _, g := range geraete {
		w, _ := z.WerID(g.ID)
		for _, x := range z.Konten(w, jetzt) {
			id := x.Konto.ID
			if slices.ContainsFunc(zeilen[id], func(y kontoZeile) bool { return y.Geraet == x.Schluessel }) {
				continue
			}
			y := kontoZeile{Geraet: x.Schluessel, Name: g.Name, Genutzt: x.Genutzt, Erlaubt: x.Erlaubt, Rest: x.Rest, Bonus: x.Bonus, Angespart: x.Angespart, GesamtRest: x.GesamtRest, Grund: x.Grund, Code: x.Code, Verlauf: s.Zeiten.Verlauf(id, x.Schluessel, jetzt)}
			if x.Schluessel == regeln.Alle {
				y.Name = "Alle zusammen"
			}
			zeilen[id] = append(zeilen[id], y)
		}
	}
	sichtbar := func(l []string) []string {
		return slices.DeleteFunc(slices.Clone(l), func(f string) bool { return !betrifft(f) })
	}
	konten := []kontoAus{}
	for _, x := range k.Zeiten {
		y := kontoAus{Zeitkonto: x, Aenderbar: a.sichtb.darf(x.Fuer), Stand: zeilen[x.ID]}
		y.Fuer = sichtbar(x.Fuer)
		y.Andere = len(y.Fuer) < len(x.Fuer)
		if y.Stand == nil {
			y.Stand = []kontoZeile{}
		}
		if len(y.Fuer) > 0 {
			konten = append(konten, y)
		}
	}
	laufend := func(l []einstellungen.Lernzeit) []einstellungen.Lernzeit {
		return slices.DeleteFunc(append([]einstellungen.Lernzeit{}, l...), func(l einstellungen.Lernzeit) bool { return jetzt.After(l.Bis) || !betrifft(l.Ziel) })
	}
	wahl := slices.DeleteFunc(append([]einstellungen.Lernwahl{}, k.LernWahl...), func(l einstellungen.Lernwahl) bool { return !betrifft(l.Ziel) })
	nur, safe := sichtbar(k.NurErlaubt), sichtbar(z.Einstellungen().DNS.SafeSearch)
	return map[string]any{"zeiten": konten, "nur_erlaubt": append([]string{}, nur...), "lernen": laufend(k.Lernen), "lern_wahl": wahl, "ruhe": laufend(k.Ruhe), "safesearch": append([]string{}, safe...), "seite_url": s.seiteURL()}
}

// Anfrageseite

func (s *Server) seiteURL() string {
	x := s.Kern.Einstellungen()
	if !x.Kinder.Seite.An {
		return ""
	}
	_, port, _ := net.SplitHostPort(x.Web.Adresse)
	if port == "80" || s.port80.Load() {
		return "http://" + x.Kinder.Seite.Name
	}
	return "http://" + net.JoinHostPort(x.Kinder.Seite.Name, port)
}

// fuerSeite meldet, ob eine Anfrage zur Anfrageseite gehört: Sie nennt deren
// Namen oder den einer gesperrten Domain, die hierher umgeleitet wurde.
func (s *Server) fuerSeite(r *http.Request) bool {
	x := s.Kern.Einstellungen().Kinder.Seite
	if !x.An {
		return false
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = einstellungen.Domain(host)
	if host == "" {
		return false
	}
	if host == x.Name {
		return true
	}
	if !x.Umleiten {
		return false
	}
	z := s.Kern.Jetzt()
	d := z.Entscheide(z.Wer(adresse(r)), host, time.Now())
	return d.Blockiert && dnsdienst.Umleitbar(d.Code)
}

// seite liefert die Anfrageseite aus und lässt von allem anderen nur das durch,
// was sie selbst braucht.
func (s *Server) seite(m http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := r.URL.Path; p == "/api/hier" || strings.HasPrefix(p, "/api/hier/") || strings.HasPrefix(p, "/sperre/") || p == "/sprache.js" {
			m.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Diese Seite ist gesperrt.", http.StatusForbidden)
			return
		}
		http.ServeFileFS(w, r, ui, "ui/sperre/index.html")
	})
}

// pruefeHost hält fremde Webseiten draußen, die sich über ihren DNS-Namen auf
// diese Adresse umleiten, um etwas über das Gerät zu erfahren.
func (s *Server) pruefeHost(r *http.Request) error {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if _, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil || !strings.Contains(host, ".") || s.fuerSeite(r) {
		return nil
	}
	return errRecht
}

func (s *Server) hier(a *anfrage) (any, error) {
	if err := s.pruefeHost(a.Request); err != nil {
		return nil, err
	}
	ip, z, jetzt := adresse(a.Request), a.sichtb.z, time.Now()
	w := z.Wer(ip)
	aus := map[string]any{
		"geraet": map[string]any{"id": w.Geraet, "name": w.Name, "bekannt": w.Geraet != "", "ip": ip.String()},
		"domain": nil, "jetzt": jetzt, "gesperrt": w.Gesperrt(), "lernen_bis": z.LernenBis(w, jetzt), "ruhe_bis": z.RuheBis(w, jetzt),
	}
	if l := z.LernWahl(w); l != nil && l.Sperren {
		aus["lernen_sperrt"] = append(append([]string{}, l.Zu.Kategorien...), l.Zu.Dienste...)
	}
	if d := einstellungen.Domain(a.FormValue("domain")); d != "" && d != z.Einstellungen().Kinder.Seite.Name {
		x := z.Entscheide(w, d, jetzt)
		aus["domain"] = map[string]any{"domain": d, "blockiert": x.Blockiert, "grund": x.Grund, "code": x.Code}
	}
	konten := []map[string]any{}
	for _, k := range z.Konten(w, jetzt) {
		konten = append(konten, map[string]any{"id": k.Konto.ID, "name": k.Konto.Name, "genutzt": k.Genutzt, "erlaubt": k.Erlaubt, "rest": k.Rest, "angespart": k.Angespart, "gesamt_rest": k.GesamtRest, "zeitraum": k.Konto.Zeitraum, "von": k.Von, "bis": k.Bis, "fenster": k.Fenster, "grund": k.Grund, "code": k.Code})
	}
	aus["zeiten"] = konten

	// Eigene Sperren zuerst, Werbung aus den Listen interessiert hier selten.
	var eigene, listen []map[string]any
	gesehen := map[string]bool{}
	for _, e := range s.Protokoll.Letzte(500, 0, func(e *dnsdienst.Eintrag) bool {
		return e.IP == ip && e.Weg == dnsdienst.WegBlockiert && jetzt.Sub(e.Zeit) < time.Hour
	}) {
		if gesehen[e.Domain] {
			continue
		}
		gesehen[e.Domain] = true
		l := &eigene
		if strings.HasPrefix(e.Code, "L") {
			l = &listen
		}
		if len(*l) < 8 {
			*l = append(*l, map[string]any{"domain": e.Domain, "zeit": e.Zeit, "grund": e.Grund, "code": e.Code})
		}
	}
	aus["zuletzt"] = append(append([]map[string]any{}, eigene...), listen...)
	offen := []map[string]any{}
	for _, x := range s.Anfragen.Alle() {
		if w.Geraet != "" && x.Geraet == w.Geraet {
			offen = append(offen, map[string]any{"art": x.Art, "domain": x.Domain, "konto": x.Konto, "minuten": x.Minuten, "zeit": x.Zeit})
		}
	}
	aus["offen"] = offen
	return aus, nil
}

func (s *Server) hierAnfragen(a *anfrage) (any, error) {
	if err := s.pruefeHost(a.Request); err != nil {
		return nil, err
	}
	w := a.sichtb.z.Wer(adresse(a.Request))
	if w.Geraet == "" {
		return nil, falsch("Dieses Gerät hat noch keinen Namen. Ein Admin muss es zuerst in der Oberfläche benennen.")
	}
	var x Wunsch
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	return nil, s.wuensche(a.sichtb.z, Benutzer{ID: "geraet:" + w.Geraet, Name: w.Name}, w, x)
}

// wuensche prüft eine Bitte um Freigabe oder Zeit und merkt sie vor.
func (s *Server) wuensche(z *regeln.Zustand, b Benutzer, w regeln.Wer, x Wunsch) error {
	jetzt := time.Now()
	n := Wunsch{Geraet: w.Geraet, Text: strings.TrimSpace(x.Text)}
	if len([]rune(n.Text)) > 200 {
		return falsch("Der Text ist zu lang.")
	}
	if x.Konto != "" {
		if !slices.ContainsFunc(z.Konten(w, jetzt), func(k regeln.Kontostand) bool { return k.Konto.ID == x.Konto }) {
			return errUnbekannt
		}
		if x.Minuten < 5 || x.Minuten > 240 {
			return falsch("Du kannst um 5 bis 240 Minuten bitten.")
		}
		n.Art, n.Konto, n.Minuten = "zeit", x.Konto, x.Minuten
		return s.stelleBitte(b, n, w.Name)
	}
	if n.Domain = einstellungen.Domain(x.Domain); n.Domain == "" {
		return falsch("Gib eine gültige Domain ein, zum Beispiel beispiel.de.")
	}
	switch d := z.Entscheide(w, n.Domain, jetzt); d.Code {
	case regeln.CodeGesperrt:
		return falsch("Das Internet ist für dieses Gerät ganz gesperrt. Frag am besten direkt nach.")
	case regeln.CodeRuhe:
		return falsch("Gerade ist Internet-Pause. Danach geht es von allein weiter.")
	case regeln.CodeZeit, regeln.CodeUhrzeit, regeln.CodeKontingent:
		return falsch("Dafür ist gerade keine Zeit frei. Bitte stattdessen um mehr Zeit.")
	}
	return s.stelleBitte(b, n, w.Name)
}

// stelleBitte legt die Bitte ab und sagt den Eltern Bescheid.
func (s *Server) stelleBitte(b Benutzer, n Wunsch, name string) error {
	if err := s.Anfragen.Stelle(b, n); err != nil {
		return err
	}
	text := "Bittet um eine Freigabe."
	if n.Art == "zeit" {
		text = fmt.Sprintf("Bittet um %d Minuten mehr Zeit.", n.Minuten)
	}
	s.Meldungen.Melde(meldungen.Ereignis{Art: arten.Wunsch, Geraet: n.Geraet, Name: name, Domain: n.Domain, Text: text})
	return nil
}

// LaufeSeite hält zusätzlich Port 80 offen, damit die Anfrageseite ohne
// Portangabe geht. Über ihn gibt es nur diese Seite.
func (s *Server) LaufeSeite(ctx context.Context) {
	var h *http.Server
	zu := func() {
		if h != nil {
			_ = h.Close()
			h = nil
			s.port80.Store(false)
		}
	}
	defer zu()
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		x := s.Kern.Einstellungen()
		host, port, _ := net.SplitHostPort(x.Web.Adresse)
		switch will := x.Kinder.Seite.An && port != "80"; {
		case !will:
			zu()
			s.seiteFehler.Store("")
		case h == nil:
			ln, err := net.Listen("tcp", net.JoinHostPort(host, "80"))
			if err != nil {
				if f, _ := s.seiteFehler.Load().(string); f == "" {
					log.Printf("Anfrageseite: Port 80 ist nicht frei: %v", err)
				}
				s.seiteFehler.Store("Port 80 ist auf diesem Server belegt oder nicht erlaubt. Die Seite ist deshalb nur mit Port erreichbar.")
				break
			}
			s.seiteFehler.Store("")
			s.port80.Store(true)
			h = &http.Server{Handler: s.nurSeite, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: time.Minute, IdleTimeout: time.Minute}
			go func(h *http.Server) {
				if err := h.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
					log.Printf("Anfrageseite beendet: %v", err)
				}
			}(h)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Abgleich mit anderen Servern: genutzte Zeit und offene Bitten.

type zusatz struct {
	Zeiten   json.RawMessage `json:"zeiten"`
	Probe    json.RawMessage `json:"probe"`
	Wuensche []Wunsch        `json:"wuensche"`
}

// VerbindeVerbund lässt Zeitkonten und Bitten auf allen Servern gleich sein.
func (s *Server) VerbindeVerbund(v *verbund.Verbund) {
	packe := func(w []Wunsch) []byte {
		z, err := s.Zeiten.Teile()
		if err != nil {
			return nil
		}
		p, err := s.Probe.Teile()
		if err != nil {
			return nil
		}
		roh, _ := json.Marshal(zusatz{z, p, w})
		return roh
	}
	lies := func(roh []byte) (x zusatz, ok bool) {
		if len(roh) == 0 || json.Unmarshal(roh, &x) != nil {
			return x, false
		}
		if err := s.Zeiten.Mische(x.Zeiten); err != nil {
			log.Printf("Abgleich der Zeiten: %v", err)
		}
		if len(x.Probe) > 0 {
			if err := s.Probe.Mische(x.Probe, time.Now()); err != nil {
				log.Printf("Abgleich der Probeläufe: %v", err)
			}
		}
		return x, true
	}
	v.Sende = func() []byte { return packe(s.Anfragen.Neue()) }
	v.Antworte = func(roh []byte) []byte {
		x, ok := lies(roh)
		if !ok {
			return nil
		}
		if err := s.Anfragen.Dazu(x.Wuensche); err != nil {
			log.Printf("Abgleich der Anfragen: %v", err)
		}
		return packe(s.Anfragen.Alle())
	}
	v.Empfange = func(gesendet, roh []byte) {
		x, ok := lies(roh)
		if !ok {
			return
		}
		var g zusatz
		_ = json.Unmarshal(gesendet, &g)
		if err := s.Anfragen.Gleiche(g.Wuensche, x.Wuensche); err != nil {
			log.Printf("Abgleich der Anfragen: %v", err)
		}
	}
}
