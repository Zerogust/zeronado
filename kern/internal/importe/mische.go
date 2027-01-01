package importe

import (
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"dnsblocker/internal/einstellungen"
)

const (
	maxListen = 32 // mehr erlaubt einstellungen.Pruefe nicht
	// maxRegeln hält die Prüfung je Anfrage kurz, denn sie geht alle Regeln durch.
	maxRegeln = 5000
)

// Mische liefert eine geprüfte Kopie von alt, ergänzt um x. Was es schon gibt,
// bleibt und kommt nicht doppelt hinein. Die Hinweise nennen, was dabei
// wegfiel, die aus x.Hinweise sind nicht enthalten.
func Mische(alt *einstellungen.Einstellungen, x *Ergebnis) (*einstellungen.Einstellungen, []string, error) {
	m := &mischer{Einstellungen: alt.Kopie(), sammler: &sammler{Ergebnis: &Ergebnis{Hinweise: []string{}}}, gruppen: map[string]string{}}
	for _, g := range m.Gruppen {
		m.gruppen[strings.ToLower(g.Name)] = g.ID
	}
	for _, g := range x.Gruppen {
		m.gruppe(g)
	}
	m.listen(x.Listen)
	m.regeln(x)
	m.dns(x)
	m.geraete(x.Geraete)
	m.schliesse()
	if err := m.Pruefe(); err != nil {
		return nil, m.Hinweise, err
	}
	return m.Einstellungen, m.Hinweise, nil
}

type mischer struct {
	*einstellungen.Einstellungen
	*sammler
	gruppen map[string]string // Name klein geschrieben → Kennung
}

func (m *mischer) gruppe(name string) string {
	name = kurz(name)
	if name == "" {
		return ""
	}
	id, da := m.gruppen[strings.ToLower(name)]
	if !da {
		id = einstellungen.NeueID()
		m.gruppen[strings.ToLower(name)] = id
		m.Einstellungen.Gruppen = append(m.Einstellungen.Gruppen, einstellungen.Gruppe{ID: id, Name: name})
	}
	return id
}

func (m *mischer) fuer(gruppen []string) []string {
	aus := []string{}
	for _, g := range gruppen {
		if id := m.gruppe(g); id != "" && !slices.Contains(aus, "g:"+id) {
			aus = append(aus, "g:"+id)
		}
	}
	if len(aus) == 0 {
		return []string{"alle"}
	}
	return aus
}

func adresse(t string) string {
	u, err := url.Parse(strings.TrimSpace(t))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return ""
	}
	u.Host, u.Fragment = strings.ToLower(u.Host), ""
	return u.String()
}

func (m *mischer) listen(neu []Liste) {
	// Eingeschaltete zuerst, falls der Platz nicht für alle reicht.
	neu = slices.Clone(neu)
	slices.SortStableFunc(neu, func(a, b Liste) int {
		if a.An == b.An {
			return 0
		} else if a.An {
			return -1
		}
		return 1
	})
	e := m.Einstellungen
	for _, l := range neu {
		a := adresse(l.Adresse)
		if a == "" {
			m.hinweis("Liste mit ungültiger Adresse übersprungen", l.Name)
			continue
		}
		fuer := m.fuer(l.Gruppen)
		i := slices.IndexFunc(e.Listen, func(y einstellungen.Liste) bool {
			return slices.ContainsFunc(y.Adressen, func(z string) bool { return adresse(z) == a }) && (len(y.Adressen) == 1 || y.An)
		})
		if i >= 0 {
			if y := &e.Listen[i]; l.An && !y.An {
				y.An, y.Fuer = true, fuer
			} else if l.An && !slices.Contains(y.Fuer, "alle") {
				y.Fuer = vereint(y.Fuer, fuer)
			}
			continue
		}
		if len(e.Listen) >= maxListen {
			m.hinweis(fmt.Sprintf("Mehr als %d Listen gehen nicht, es fehlt", maxListen), l.Name)
			continue
		}
		y := einstellungen.Liste{ID: einstellungen.NeueID(), Name: kurz(l.Name), Ausgabe: "Übernommene Liste", Text: "Aus einer Sicherung übernommen.", Quelle: a, Lizenz: "Unbekannt", Adressen: []string{a}}
		if u, err := url.Parse(a); err == nil {
			y.Von = u.Hostname()
		}
		if y.Name == "" {
			y.Name = y.Von
		}
		// Steht sie im Katalog, sind Name, Herkunft und Lizenz bekannt.
		for _, k := range einstellungen.Katalog() {
			if len(k.Adressen) == 1 && adresse(k.Adressen[0]) == a && !slices.ContainsFunc(e.Listen, func(z einstellungen.Liste) bool { return z.ID == k.ID }) {
				y = k.Liste
			}
		}
		y.Fuer, y.An = fuer, l.An
		e.Listen = append(e.Listen, y)
	}
}

func vereint(a, b []string) []string {
	if slices.Contains(b, "alle") {
		return []string{"alle"}
	}
	for _, x := range b {
		if !slices.Contains(a, x) {
			a = append(a, x)
		}
	}
	return a
}

func (m *mischer) regeln(x *Ergebnis) {
	schluessel := func(r einstellungen.Regel) string {
		f := slices.Sorted(slices.Values(r.Fuer))
		return fmt.Sprint(r.Erlauben, r.Domain, f, r.Von, r.Bis)
	}
	e, da := m.Einstellungen, map[string]int{}
	for i, r := range e.Regeln {
		if r.Domain != "" {
			da[schluessel(r)] = i
		}
	}
	for _, art := range []struct {
		erlauben bool
		l        []Regel
	}{{true, x.Erlaubt}, {false, x.Blockiert}} {
		for _, r := range art.l {
			d := einstellungen.Domain(r.Domain)
			if d == "" {
				m.hinweis("Regel mit ungültiger Domain übersprungen", r.Domain)
				continue
			}
			neu := einstellungen.Regel{ID: einstellungen.NeueID(), Erlauben: art.erlauben, Domain: d, Fuer: m.fuer(r.Gruppen), An: r.An}
			if i, ok := da[schluessel(neu)]; ok {
				e.Regeln[i].An = e.Regeln[i].An || r.An
				continue
			}
			if len(e.Regeln) >= maxRegeln {
				m.hinweis(fmt.Sprintf("Mehr als %d eigene Regeln gehen nicht, es fehlt", maxRegeln), d)
				continue
			}
			da[schluessel(neu)] = len(e.Regeln)
			e.Regeln = append(e.Regeln, neu)
		}
	}
}

func (m *mischer) dns(x *Ergebnis) {
	d := &m.Einstellungen.DNS
	// Mehrere Adressen je Name sind in der Sicherung gewollt. Gegen einen
	// Namen, den es hier schon gibt, tritt sie dagegen zurück.
	vorher := map[string]bool{}
	for _, n := range d.Namen {
		vorher[einstellungen.LokalerName(n.Name)] = true
	}
	for _, n := range x.Namen {
		if slices.Contains(d.Namen, n) {
			continue
		}
		if vorher[n.Name] {
			m.hinweis("Eigener Name bleibt, wie er hier schon war", n.Name)
			continue
		}
		d.Namen = append(d.Namen, n)
	}
	for _, w := range x.Weiter {
		if i := slices.IndexFunc(d.Weiter, func(y einstellungen.Weiter) bool { return einstellungen.LokalerName(y.Domain) == w.Domain }); i < 0 {
			d.Weiter = append(d.Weiter, w)
		} else if d.Weiter[i].Adresse != w.Adresse {
			m.hinweis("Weiterleitung bleibt, wie sie hier schon war", w.Domain)
		}
	}
	// Beim Auflösen gewinnt die erste passende, also kommt die genauere zuerst.
	slices.SortStableFunc(d.Weiter, func(a, b einstellungen.Weiter) int {
		return strings.Count(b.Domain, ".") - strings.Count(a.Domain, ".")
	})
	a := &m.Einstellungen.Aufloesung
	for _, n := range x.Anbieter {
		if i := slices.IndexFunc(a.Anbieter, func(y einstellungen.Anbieter) bool { return y.Adresse == n.Adresse }); i >= 0 {
			a.Anbieter[i].An = a.Anbieter[i].An || n.An
			continue
		}
		a.Anbieter = append(a.Anbieter, n)
	}
}

func (m *mischer) geraete(neu []Geraet) {
	e := m.Einstellungen
	ips, macs := map[string]int{}, map[string]int{}
	merke := func(i int) {
		for _, t := range e.Geraete[i].IPs {
			if ip, err := netip.ParseAddr(t); err == nil {
				ips[ip.Unmap().String()] = i
			}
		}
		if t := e.Geraete[i].MAC; t != "" {
			macs[t] = i
		}
	}
	for i := range e.Geraete {
		merke(i)
	}
	for _, g := range neu {
		mac, frei, i := einstellungen.MAC(g.MAC), []string{}, -1
		for _, t := range g.IPs {
			ip, err := netip.ParseAddr(t)
			if err != nil {
				continue
			}
			t = ip.Unmap().WithZone("").String()
			if j, da := ips[t]; !da {
				if !slices.Contains(frei, t) {
					frei = append(frei, t)
				}
			} else if mac == "" || e.Geraete[j].MAC == "" || e.Geraete[j].MAC == mac {
				i = j
			} else {
				m.hinweis("Adresse gehört hier schon einem anderen Gerät", t)
			}
		}
		if j, da := macs[mac]; da && mac != "" {
			i = j
		}
		if i < 0 {
			if mac == "" && len(frei) == 0 {
				m.hinweis("Gerät ohne freie Adresse übersprungen", g.Name)
				continue
			}
			i = len(e.Geraete)
			e.Geraete = append(e.Geraete, einstellungen.Geraet{ID: einstellungen.NeueID(), Name: kurz(g.Name), IPs: []string{}})
		} else if !strings.EqualFold(e.Geraete[i].Name, kurz(g.Name)) {
			m.hinweis("Gerät gibt es schon, es behält seinen Namen", kurz(g.Name)+" ist "+e.Geraete[i].Name)
		}
		y := &e.Geraete[i]
		y.IPs = append(y.IPs, frei...)
		if y.MAC == "" {
			y.MAC = mac
		}
		if y.Gruppe == "" {
			y.Gruppe = m.gruppe(g.Gruppe)
		}
		if y.Name == "" {
			y.Name = slices.Concat(y.IPs, []string{y.MAC})[0]
		}
		merke(i)
	}
}
