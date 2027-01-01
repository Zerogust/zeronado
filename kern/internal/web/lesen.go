package web

import (
	"cmp"
	"errors"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/erkennung"
	"dnsblocker/internal/regeln"
)

// sicht beantwortet, was ein Benutzer sehen und ändern darf.
type sicht struct {
	b Benutzer
	z *regeln.Zustand
}

func (s sicht) geraet(id string) *einstellungen.Geraet {
	e := s.z.Einstellungen()
	for i := range e.Geraete {
		if e.Geraete[i].ID == id {
			return &e.Geraete[i]
		}
	}
	return nil
}

// gruppe liefert die wirksame Gruppe eines benannten Geräts, auch wenn sie
// sich aus Netz oder Geräteart ergibt.
func (s sicht) gruppe(id string) string {
	if s.geraet(id) == nil {
		return ""
	}
	w, _ := s.z.WerID(id)
	return w.Gruppe
}

// sieht meldet, ob der Benutzer Daten dieses Geräts sehen darf. Unbekannte
// Adressen sieht nur der Admin.
func (s sicht) sieht(id string) bool {
	switch s.b.Rolle {
	case Admin:
		return true
	case Eltern:
		g := s.gruppe(id)
		return g != "" && slices.Contains(s.b.Gruppen, g)
	case Mitglied:
		return s.geraet(id) != nil && slices.Contains(s.b.Geraete, id)
	}
	return false
}

// darf meldet, ob der Benutzer Regeln für genau diese Ziele setzen darf.
func (s sicht) darf(fuer []string) bool {
	if s.b.Rolle == Admin {
		return true
	}
	if s.b.Rolle != Eltern || len(fuer) == 0 {
		return false
	}
	for _, f := range fuer {
		art, id, _ := strings.Cut(f, ":")
		if !(art == "g" && id != "" && slices.Contains(s.b.Gruppen, id) || art == "d" && s.sieht(id)) {
			return false
		}
	}
	return true
}

// kennung führt Zahlen einer Adresse beim später angelegten Gerät weiter.
func kennung(z *regeln.Zustand, id string) string {
	if ip, err := netip.ParseAddr(id); err == nil {
		if g := z.GeraetZu(ip); g != "" {
			return g
		}
	}
	return id
}

type geraetAus struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Symbol   string    `json:"symbol"`
	Gruppe   string    `json:"gruppe"`
	Netz     string    `json:"netz"`
	IPs      []string  `json:"ips"`
	Gesperrt bool      `json:"gesperrt"`
	PauseBis time.Time `json:"pause_bis"`
	Neu      bool      `json:"neu"`
	MAC      string    `json:"mac"`
	MACs     []string  `json:"macs,omitempty"` // weitere
	// GruppeFest ist die von Hand gewählte Gruppe, leer heißt automatisch.
	GruppeFest  string              `json:"gruppe_fest"`
	Automatisch bool                `json:"automatisch"`
	Erkannt     *erkennung.Ergebnis `json:"erkannt,omitempty"`
}

type regelAus struct {
	einstellungen.Regel
	Aenderbar bool `json:"aenderbar"`
	// Andere heißt: die Regel gilt auch für Ziele, die hier nicht stehen.
	Andere bool `json:"andere"`
}

type listeAus struct {
	einstellungen.Liste
	Domains int       `json:"domains"`
	Geladen time.Time `json:"geladen"`
	Fehler  string    `json:"fehler"`
}

// stand liefert alles, was die Oberfläche zum Zeichnen braucht, außer den
// Zahlen aus der Statistik.
func (s *Server) stand(a *anfrage) (any, error) {
	z, b := a.sichtb.z, a.b
	e := z.Einstellungen()
	heute := s.Statistik.Heute()
	var alle, blockiert uint32
	for id, x := range heute {
		if b.Rolle != Gast && !a.sichtb.sieht(kennung(z, id)) {
			continue
		}
		alle, blockiert = alle+x.Alle, blockiert+x.Blockiert
	}
	aus := map[string]any{
		"ich":             map[string]any{"id": b.ID, "name": b.Name, "rolle": b.Rolle},
		"pause_bis":       e.PauseBis,
		"jetzt":           time.Now(),
		"anfragen_heute":  alle,
		"blockiert_heute": blockiert,
		"gestoert":        s.Reserve.Gestoert(),
	}
	if b.Rolle == Gast {
		return aus, nil
	}

	geraete := []geraetAus{}
	for _, g := range e.Geraete {
		if a.sichtb.sieht(g.ID) {
			w, _ := z.WerID(g.ID)
			x := geraetAus{ID: g.ID, Name: g.Name, Symbol: g.Symbol, Gruppe: w.Gruppe, Netz: w.Netz, IPs: g.IPs, Gesperrt: g.Gesperrt, PauseBis: g.PauseBis, MAC: g.MAC, MACs: g.MACs, GruppeFest: g.Gruppe, Automatisch: w.Automatisch}
			if b.Rolle == Admin && len(g.IPs) > 0 {
				if ip, err := netip.ParseAddr(g.IPs[0]); err == nil {
					k := s.Erkennung.Zu(ip)
					x.Erkannt = &k
				}
			}
			geraete = append(geraete, x)
		}
	}
	if b.Rolle == Admin {
		neu := []string{}
		for id := range heute {
			if ip, err := netip.ParseAddr(id); err == nil && z.GeraetZu(ip) == "" {
				neu = append(neu, id)
			}
		}
		slices.Sort(neu)
		for _, id := range neu {
			ip, _ := netip.ParseAddr(id)
			w := z.Wer(ip)
			k := s.Erkennung.Zu(ip)
			g := geraetAus{ID: id, Name: id, Symbol: "globe", Netz: w.Netz, Gruppe: w.Gruppe, Automatisch: w.Automatisch, IPs: []string{id}, Neu: true, MAC: k.MAC, Erkannt: &k}
			if k.Name != "" {
				g.Name = k.Name
			}
			if k.Art != "" {
				g.Symbol = k.Art
			}
			if ip.IsLoopback() && (id == "127.0.0.1" || id == "::1") {
				g.Name, g.Symbol, g.Neu, g.Erkannt = "Dieser Server", "server", false, nil
			}
			geraete = append(geraete, g)
		}
	}
	aus["geraete"] = geraete

	gruppen := []einstellungen.Gruppe{}
	for _, g := range e.Gruppen {
		if b.Rolle == Admin || slices.Contains(b.Gruppen, g.ID) || slices.ContainsFunc(geraete, func(x geraetAus) bool { return x.Gruppe == g.ID }) {
			gruppen = append(gruppen, g)
		}
	}
	aus["gruppen"] = gruppen
	netze := []einstellungen.Netz{}
	for _, n := range e.Netze {
		if b.Rolle == Admin || slices.ContainsFunc(geraete, func(x geraetAus) bool { return x.Netz == n.ID }) {
			netze = append(netze, n)
		}
	}
	aus["netze"] = netze

	// Sichtbar ist ein Ziel, wenn es ein sichtbares Gerät betreffen kann.
	betrifft := func(f string) bool {
		art, id, _ := strings.Cut(f, ":")
		switch art {
		case "alle":
			return true
		case "g":
			return slices.ContainsFunc(gruppen, func(g einstellungen.Gruppe) bool { return g.ID == id })
		case "n":
			return slices.ContainsFunc(netze, func(n einstellungen.Netz) bool { return n.ID == id })
		}
		return a.sichtb.sieht(id)
	}
	rs := []regelAus{}
	for _, r := range e.Regeln {
		x := regelAus{Regel: r, Aenderbar: a.sichtb.darf(r.Fuer)}
		x.Fuer = []string{}
		for _, f := range r.Fuer {
			if betrifft(f) {
				x.Fuer = append(x.Fuer, f)
			} else {
				x.Andere = true
			}
		}
		if len(x.Fuer) > 0 {
			rs = append(rs, x)
		}
	}
	aus["regeln"] = rs
	aus["kategorien"], aus["dienste"] = s.Kern.Kategorien(), s.Kern.Dienste()
	aus["ki"] = false

	wuensche := []Wunsch{}
	for _, w := range s.Anfragen.Alle() {
		if b.Rolle == Mitglied && w.Benutzer == b.ID || b.Rolle != Mitglied && a.sichtb.sieht(w.Geraet) {
			wuensche = append(wuensche, w)
		}
	}
	aus["anfragen"] = wuensche
	aus["kinder"] = s.kinder(a, geraete, betrifft)

	ls := []listeAus{}
	staende := s.Kern.Listen()
	for i, l := range e.Listen {
		x := listeAus{Liste: l}
		if i < len(staende) {
			x.Domains, x.Geladen, x.Fehler = staende[i].Domains, staende[i].Geladen, staende[i].Fehler
		}
		if b.Rolle != Admin { // nur Name und Herkunft zur Erklärung
			x.Fuer = slices.DeleteFunc(slices.Clone(l.Fuer), func(f string) bool { return !betrifft(f) })
			x.Fehler, x.Adressen = "", nil
		}
		ls = append(ls, x)
	}
	aus["listen"] = ls
	if b.Rolle == Admin || b.Rolle == Eltern {
		aus["server_rolle"] = s.serverRolle()
	}
	if b.Rolle != Admin {
		return aus, nil
	}

	jetzt := time.Now()
	aus["frei"] = slices.DeleteFunc(slices.Clone(e.Frei), func(f einstellungen.Frei) bool { return !f.Bis.IsZero() && jetzt.After(f.Bis) })
	aus["katalog"] = einstellungen.Katalog()
	aus["aufloesung"], aus["anbieter_katalog"] = e.Aufloesung, einstellungen.AnbieterKatalog
	aus["anbieter_tempo"] = s.tempoLetzte()
	aus["eingerichtet"], aus["ki"] = e.Eingerichtet, e.KI.An
	aus["ki_einstellung"], aus["ki_schluessel"] = e.KI, s.KI.HatSchluessel()
	aus["ki_katalog"], aus["ki_anbieter"] = einstellungen.KIKatalog, e.KI.Anbieter().ID
	aus["pflege_offen"] = s.Pflegebuch.Offen()
	aus["reserve_zuletzt"] = s.Reserve.Zuletzt()
	if a.zugang == nil {
		aus["benutzer"], aus["schluessel"] = s.Konten.Alle(), s.Konten.Zugaenge()
	}
	aus["einstellungen"] = map[string]any{"dns": e.DNS, "protokoll": e.Log, "erkennung": e.Erkennung, "listen_stunde": e.Stunde, "seite": e.Kinder.Seite}
	aus["seite_fehler"], _ = s.seiteFehler.Load().(string)
	aus["neustart"], aus["neustart_moeglich"] = s.neustartNoetig(&e.DNS), s.Neustart != nil
	if s.Aktuell != nil {
		aus["aktualisierung"] = s.Aktuell.Stand()
	}
	neben := s.Verbund.Nebenserver()
	for i := range neben {
		neben[i].Meldung.Kandidaten = nil // nur für die Listenpflege
	}
	aus["verbund"] = map[string]any{"folgt": s.Verbund.Folgt(), "neben": neben}
	aus["protokoll_tage"] = s.Ablage.Tage()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	name, _ := os.Hostname()
	mb := belegt() >> 20
	if mb == 0 {
		mb = m.Sys >> 20
	}
	frei, gesamt := platz(s.Ordner)
	aus["server"] = map[string]any{"name": name, "seit": s.Start, "speicher_mb": mb, "cpu": s.last.prozent(s.Start), "platz_frei": frei, "platz": gesamt, "fassung": s.Programm, "dns": e.DNS.Adressen, "web": e.Web.Adresse, "erlaubt": e.DNS.Erlaubt, "system": runtime.GOOS + "/" + runtime.GOARCH}
	return aus, nil
}

type geraetZahlen struct {
	Abschnitte []abschnitt       `json:"a"`
	Domains    [][3]any          `json:"d"`
	Typen      map[string]uint32 `json:"t"`
	Gruende    map[string]uint32 `json:"g"`
}

type abschnitt struct {
	W   [5]uint32         `json:"w"`
	Ms  int               `json:"ms"` // Summe
	Kat map[string]uint32 `json:"k,omitempty"`
}

const maxNamen = 400 // je Gerät, die häufigsten zuerst

func (s *Server) statistik(a *anfrage) (any, error) {
	tage, _ := strconv.Atoi(a.FormValue("tage"))
	if tage != 7 && tage != 30 {
		tage = 1
	}
	w := s.Statistik.Werte(tage)
	z := a.sichtb.z
	// Verschiedene Adressen können zum selben Gerät gehören.
	type summe struct {
		aus geraetZahlen
		d   map[string][2]uint32
	}
	je := map[string]*summe{}
	verschieden := map[string]map[string]bool{"alle": {}}
	for id, x := range w.Geraete {
		id = kennung(z, id)
		if !a.sichtb.sieht(id) {
			continue
		}
		g := je[id]
		if g == nil {
			g = &summe{geraetZahlen{Abschnitte: make([]abschnitt, len(x.Abschnitte)), Typen: map[string]uint32{}, Gruende: map[string]uint32{}}, map[string][2]uint32{}}
			je[id] = g
		}
		for i := range x.Abschnitte {
			q, ziel := &x.Abschnitte[i], &g.aus.Abschnitte[i]
			for j := range q.W {
				ziel.W[j] += q.W[j]
			}
			ziel.Ms += int(q.Ms)
			for k, n := range q.Kat {
				if ziel.Kat == nil {
					ziel.Kat = map[string]uint32{}
				}
				ziel.Kat[k] += n
			}
		}
		gruppe := ""
		if y, da := z.WerID(id); da {
			gruppe = y.Gruppe
		}
		if verschieden[gruppe] == nil {
			verschieden[gruppe] = map[string]bool{}
		}
		for d, n := range x.Domains {
			alt := g.d[d]
			g.d[d] = [2]uint32{alt[0] + n[0], alt[1] + n[1]}
			verschieden["alle"][d], verschieden[gruppe][d] = true, true
		}
		for k, n := range x.Typen {
			g.aus.Typen[k] += n
		}
		for k, n := range x.Gruende {
			g.aus.Gruende[k] += n
		}
	}
	geraete, domains := map[string]geraetZahlen{}, map[string][2]string{}
	for id, g := range je {
		namen := make([]string, 0, len(g.d))
		for d := range g.d {
			namen = append(namen, d)
		}
		slices.SortFunc(namen, func(x, y string) int {
			if n := int(g.d[y][0]) - int(g.d[x][0]); n != 0 {
				return n
			}
			return strings.Compare(x, y)
		})
		g.aus.Domains = [][3]any{}
		for _, d := range namen[:min(len(namen), maxNamen)] {
			g.aus.Domains = append(g.aus.Domains, [3]any{d, g.d[d][0], g.d[d][1]})
			if k, da := w.Domains[d]; da {
				domains[d] = k
			}
		}
		geraete[id] = g.aus
	}
	zahl := map[string]int{}
	for g, m := range verschieden {
		zahl[g] = len(m)
	}
	return map[string]any{"tage": tage, "geraete": geraete, "domains": domains, "verschieden": zahl}, nil
}

func (s *Server) protokoll(a *anfrage) (any, error) {
	n, _ := strconv.Atoi(a.FormValue("n"))
	nach, _ := strconv.ParseUint(a.FormValue("nach"), 10, 64)
	n = min(max(n, 1), 500)
	suche, art := strings.ToLower(strings.TrimSpace(a.FormValue("suche"))), a.FormValue("art")
	// "-" heißt ohne Gruppe oder ohne Kategorie.
	geraet, gruppe, kat := a.FormValue("geraet"), a.FormValue("gruppe"), a.FormValue("kat")
	z := a.sichtb.z
	namen := map[string]string{}
	for _, g := range z.Einstellungen().Geraete {
		namen[g.ID] = g.Name
	}
	sichtbar := map[string]bool{}
	passt := func(e *dnsdienst.Eintrag) bool {
		b := e.Weg == dnsdienst.WegBlockiert
		if art == "b" && !b || art == "e" && b {
			return false
		}
		id := kennung(z, e.ID)
		darf, da := sichtbar[id]
		if !da {
			darf = a.sichtb.sieht(id) && (geraet == "" || id == geraet)
			if darf && gruppe != "" {
				w, _ := z.WerID(id)
				darf = cmp.Or(w.Gruppe, "-") == gruppe
			}
			sichtbar[id] = darf
		}
		if darf && kat != "" && cmp.Or(einstellungen.HeutigeKategorie(e.Kategorie), "-") != kat {
			return false
		}
		return darf && (suche == "" || strings.Contains(e.Domain, suche) || strings.Contains(strings.ToLower(e.Wer), suche) || strings.Contains(strings.ToLower(namen[id]), suche))
	}
	var l []dnsdienst.Eintrag
	if tag := a.FormValue("tag"); tag == "" {
		l = s.Protokoll.Letzte(n, nach, passt)
	} else {
		// Ein ganzer Tag von der Platte, behalten werden nur die letzten Treffer.
		nr := uint64(0)
		err := s.Ablage.Lies(tag, func(e dnsdienst.Eintrag) bool {
			nr++
			e.Nr = nr
			if passt(&e) {
				if l = append(l, e); len(l) > 4*n {
					l = slices.Clone(l[len(l)-n:])
				}
			}
			return a.Context().Err() == nil
		})
		if errors.Is(err, os.ErrNotExist) {
			return nil, errUnbekannt
		}
		if err != nil {
			return nil, err
		}
		l = l[max(0, len(l)-n):]
		slices.Reverse(l)
	}
	aus := make([]map[string]any, len(l))
	for i, e := range l {
		aus[i] = map[string]any{"nr": e.Nr, "zeit": e.Zeit.UnixMilli(), "geraet": kennung(z, e.ID), "unterwegs": strings.HasSuffix(e.Wer, dnsdienst.Unterwegs), "domain": e.Domain, "typ": e.Typ, "weg": e.Weg, "grund": e.Grund, "code": e.Code, "kat": einstellungen.HeutigeKategorie(e.Kategorie), "dienst": e.Dienst, "haupt": hauptdomain(e.Domain), "ergebnis": e.Ergebnis, "ms": float64(e.Dauer.Microseconds()) / 1000}
	}
	return aus, nil
}

// hauptdomain ist der Teil, den jemand registriert hat: youtube.com zu
// m.youtube.com. Ohne einen solchen Teil ist sie leer.
func hauptdomain(name string) string {
	if endung, amtlich := publicsuffix.PublicSuffix(name); !amtlich && !strings.Contains(endung, ".") {
		return "" // ein Name aus dem Heimnetz
	}
	h, _ := publicsuffix.EffectiveTLDPlusOne(name)
	return h
}

func (s *Server) pruefen(a *anfrage) (any, error) {
	id, name := a.FormValue("geraet"), einstellungen.Domain(a.FormValue("domain"))
	w, da := a.sichtb.z.WerID(id)
	if !da || !a.sichtb.sieht(id) {
		return nil, errUnbekannt
	}
	if name == "" {
		return nil, falsch("Gib eine gültige Domain ein, zum Beispiel beispiel.de.")
	}
	d := a.sichtb.z.Entscheide(w, name, time.Now())
	return map[string]any{"domain": name, "blockiert": d.Blockiert, "grund": d.Grund, "code": d.Code, "kategorie": d.Kategorie, "dienst": d.Dienst}, nil
}
