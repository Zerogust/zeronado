package importe

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"dnsblocker/internal/einstellungen"
)

// Aufbau der Sicherungen (Teleporter) nach den Quellen von Pi-hole:
//   - Version 5, .tar.gz mit JSON je Tabelle:
//     https://github.com/pi-hole/web/blob/v5.21/scripts/pi-hole/php/teleporter.php
//     https://github.com/pi-hole/pi-hole/blob/v5.18.3/advanced/Scripts/webpage.sh (setupVars.conf, dnsmasq.d)
//   - Version 6, .zip mit etc/pihole/pihole.toml und gravity.db:
//     https://github.com/pi-hole/FTL/blob/master/src/zip/teleporter.c
//     https://github.com/pi-hole/FTL/blob/master/src/config/config.c (Schreibweise der Felder)
//   - Tabellen: https://github.com/pi-hole/pi-hole/blob/master/advanced/Templates/gravity.db.sql
//     https://docs.pi-hole.net/database/domain-database/
//   - Geräte als IP, Netz, MAC, Name oder ":Schnittstelle":
//     https://github.com/pi-hole/FTL/blob/master/src/database/gravity-db.c (get_client_groupids)

// zahl nimmt, was SQLite und PHP als Zahl oder Wahrheitswert schreiben.
type zahl int64

func (z *zahl) UnmarshalJSON(b []byte) error {
	t := strings.Trim(string(b), `"`)
	n, err := strconv.ParseInt(t, 10, 64)
	if t == "true" {
		n = 1
	} else if err != nil && t != "null" && t != "false" && t != "" {
		return fmt.Errorf("%q ist keine Zahl", kurz(t))
	}
	*z = zahl(n)
	return nil
}

// zeile fasst alle Tabellen zusammen, jede füllt nur ihre Spalten.
type zeile struct {
	ID        zahl   `json:"id"`
	Typ       zahl   `json:"type"`
	An        *zahl  `json:"enabled"`
	Domain    string `json:"domain"`
	Adresse   string `json:"address"`
	Name      string `json:"name"`
	IP        string `json:"ip"`
	Kommentar string `json:"comment"`
	Gruppe    zahl   `json:"group_id"`
	Liste     zahl   `json:"adlist_id"`
	Regel     zahl   `json:"domainlist_id"`
	Geraet    zahl   `json:"client_id"`
}

func (z zeile) an() bool { return z.An == nil || *z.An != 0 }

type tabellen map[string][]zeile

// Tabellen, die zählen. In Version 5 ist domainlist auf vier Dateien verteilt.
var ausTabelle = map[string]string{
	"group.json": "group", "adlist.json": "adlist", "adlist_by_group.json": "adlist_by_group",
	"client.json": "client", "client_by_group.json": "client_by_group", "domainlist_by_group.json": "domainlist_by_group",
	"whitelist.exact.json": "domainlist", "whitelist.regex.json": "domainlist", "blacklist.exact.json": "domainlist", "blacklist.regex.json": "domainlist",
}

func (s *sammler) pihole5(roh []byte) error {
	teile, err := s.tarTeile(roh)
	if err != nil {
		return err
	}
	t := tabellen{}
	for _, datei := range slices.Sorted(maps.Keys(ausTabelle)) {
		name := ausTabelle[datei]
		b, da := teile[datei]
		if !da {
			continue
		}
		z, err := s.jsonZeilen(name, b)
		if err != nil {
			return fmt.Errorf("%s: %w", datei, err)
		}
		// Eine leere Zuordnung bedeutet etwas anderes als eine fehlende.
		t[name] = append(append([]zeile{}, t[name]...), z...)
	}
	if len(t) == 0 {
		return errFremd
	}
	s.Quelle = QuellePihole5
	s.tabellen(t)
	s.setupVars(teile["setupVars.conf"])
	s.hosts(teile["custom.list"])
	for _, n := range slices.Sorted(maps.Keys(teile)) {
		if d, ok := strings.CutPrefix(n, "dnsmasq.d/"); ok {
			s.dnsmasq(d, teile[n])
		}
	}
	s.piholeRest()
	return nil
}

func (s *sammler) pihole6(roh []byte) error {
	teile, err := s.zipTeile(roh)
	if err != nil {
		return err
	}
	db, tm := teile["gravity.db"], teile["pihole.toml"]
	if db == nil && tm == nil {
		return errFremd
	}
	s.Quelle = QuellePihole6
	if db == nil {
		s.hinweis("In der Sicherung fehlt gravity.db. Listen, eigene Domains, Gruppen und Geräte wurden nicht übernommen", "")
	} else if t, err := s.sqliteZeilen(db); err != nil {
		return fmt.Errorf("gravity.db: %w", err)
	} else {
		s.tabellen(t)
	}
	if tm == nil {
		s.hinweis("In der Sicherung fehlt pihole.toml. Eigene Namen, Weiterleitungen und DNS-Server wurden nicht übernommen", "")
	} else if err := s.toml(tm); err != nil {
		return fmt.Errorf("pihole.toml: %w", err)
	}
	s.piholeRest()
	return nil
}

func (s *sammler) piholeRest() {
	s.hinweis("Passwörter und allgemeine Einstellungen wie Zwischenspeicher, Protokoll und Anfragegrenze wurden nicht übernommen", "")
}

// sichererName weist Pfade ab, die aus dem Archiv hinausführen. Geschrieben
// wird ohnehin nichts, so ein Eintrag ist aber nie echt.
func sichererName(n string) string {
	n = strings.TrimPrefix(n, "./")
	if n == "" || n[0] == '/' || strings.ContainsAny(n, "\\:\x00") || path.Clean(n) != strings.TrimSuffix(n, "/") || n == ".." || strings.HasPrefix(n, "../") {
		return ""
	}
	return n
}

const unsicher = "Eintrag mit unzulässigem Pfad im Archiv übersprungen"

var errBombe = errors.New("das Archiv ist entpackt zu groß")

func liesTeil(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxTeil+1))
	if err == nil && len(b) > maxTeil {
		err = errBombe
	}
	return b, err
}

// deckel bricht ab, sobald insgesamt zu viel entpackt wurde.
type deckel struct {
	r    io.Reader
	rest int64
}

func (d *deckel) Read(b []byte) (int, error) {
	n, err := d.r.Read(b)
	if d.rest -= int64(n); d.rest < 0 {
		return 0, errBombe
	}
	return n, err
}

func (s *sammler) tarTeile(roh []byte) (map[string][]byte, error) {
	g, err := gzip.NewReader(bytes.NewReader(roh))
	if err != nil {
		return nil, errFremd
	}
	r, teile := tar.NewReader(&deckel{g, maxGesamt}), map[string][]byte{}
	for i := 0; ; i++ {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return teile, nil
		}
		if err != nil && !errors.Is(err, tar.ErrInsecurePath) {
			if errors.Is(err, errBombe) {
				return nil, errBombe
			}
			return nil, fmt.Errorf("das Archiv ist beschädigt: %w", err)
		}
		if i >= maxTeile {
			return nil, errors.New("das Archiv enthält zu viele Dateien")
		}
		n := sichererName(h.Name)
		if n == "" {
			s.hinweis(unsicher, h.Name)
			continue
		}
		_, tabelle := ausTabelle[n]
		if h.Typeflag != tar.TypeReg || !tabelle && n != "setupVars.conf" && n != "custom.list" && path.Dir(n) != "dnsmasq.d" {
			continue
		}
		if _, da := teile[n]; da {
			return nil, fmt.Errorf("%s kommt im Archiv doppelt vor", n)
		}
		if teile[n], err = liesTeil(r); err != nil {
			return nil, err
		}
	}
}

func (s *sammler) zipTeile(roh []byte) (map[string][]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(roh), int64(len(roh)))
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return nil, fmt.Errorf("das Archiv ist beschädigt: %w", err)
	}
	if len(z.File) > maxTeile {
		return nil, errors.New("das Archiv enthält zu viele Dateien")
	}
	teile := map[string][]byte{}
	for _, f := range z.File {
		if sichererName(f.Name) == "" {
			s.hinweis(unsicher, f.Name)
			continue
		}
		// Der Ordner ist in Pi-hole einstellbar, der Name in der Regel nicht.
		n := path.Base(f.Name)
		if n != "gravity.db" && n != "pihole.toml" {
			continue
		}
		if teile[n] != nil {
			return nil, fmt.Errorf("%s kommt im Archiv doppelt vor", n)
		}
		r, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		b, err := liesTeil(r)
		_ = r.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		teile[n] = b
	}
	return teile, nil
}

func (s *sammler) zuViele(tabelle string) {
	s.hinweis(fmt.Sprintf("Eine Tabelle hat mehr als %d Zeilen, der Rest fehlt", maxZeilen), tabelle)
}

func (s *sammler) jsonZeilen(name string, b []byte) (l []zeile, err error) {
	d := json.NewDecoder(bytes.NewReader(b))
	t, err := d.Token()
	if err != nil || t != json.Delim('[') {
		return nil, errors.New("erwartet wird eine Liste")
	}
	for d.More() {
		if len(l) >= maxZeilen {
			s.zuViele(name)
			return l, nil
		}
		var z zeile
		var typ *json.UnmarshalTypeError
		if err := d.Decode(&z); err != nil && !errors.As(err, &typ) {
			return nil, err
		}
		l = append(l, z)
	}
	return l, nil
}

func (s *sammler) sqliteZeilen(roh []byte) (tabellen, error) {
	db, err := oeffneSQLite(roh)
	if err != nil {
		return nil, err
	}
	alle, err := db.tabellen()
	if err != nil {
		return nil, err
	}
	aus := tabellen{}
	for _, name := range []string{"group", "adlist", "adlist_by_group", "domainlist", "domainlist_by_group", "client", "client_by_group"} {
		t, da := alle[name]
		if !da {
			s.hinweis("Tabelle fehlt in gravity.db", name)
			continue
		}
		l := []zeile{}
		err := db.zeilen(t.wurzel, func(nr int64, werte []any) bool {
			if len(l) >= maxZeilen {
				s.zuViele(name)
				return false
			}
			l = append(l, ausSQLite(t.spalten, nr, werte))
			return true
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		aus[name] = l
	}
	return aus, nil
}

func ausSQLite(spalten []string, nr int64, werte []any) (z zeile) {
	for i, w := range werte {
		if i >= len(spalten) {
			break
		}
		n, _ := w.(int64)
		t, _ := w.(string)
		switch spalten[i] {
		case "id":
			// Eine Spalte "INTEGER PRIMARY KEY" ist leer, ihr Wert ist die Zeilennummer.
			if w == nil {
				n = nr
			}
			z.ID = zahl(n)
		case "type":
			z.Typ = zahl(n)
		case "enabled":
			an := zahl(n)
			z.An = &an
		case "domain":
			z.Domain = t
		case "address":
			z.Adresse = t
		case "name":
			z.Name = t
		case "ip":
			z.IP = t
		case "comment":
			z.Kommentar = t
		case "group_id":
			z.Gruppe = zahl(n)
		case "adlist_id":
			z.Liste = zahl(n)
		case "domainlist_id":
			z.Regel = zahl(n)
		case "client_id":
			z.Geraet = zahl(n)
		}
	}
	return z
}

// platzhalter ist die Regex, die Pi-hole für "Add domain as wildcard" anlegt.
// Sie bedeutet genau: die Domain und alles darunter.
var platzhalter = regexp.MustCompile(`^(?:\(\\\.\|\^\)|\(\^\|\\\.\))((?:[A-Za-z0-9_-]+\\\.)+[A-Za-z0-9_-]+)\$$`)

func (s *sammler) tabellen(t tabellen) {
	gruppen := map[zahl]zeile{}
	for _, g := range t["group"] {
		g.Name = kurz(g.Name)
		gruppen[g.ID] = g
		if g.ID != 0 && g.Name != "" && !slices.Contains(s.Gruppen, g.Name) && !voll(s, s.Gruppen, "Gruppen") {
			s.Gruppen = append(s.Gruppen, g.Name)
		}
		if !g.an() {
			s.hinweis("Abgeschaltete Gruppe. Was nur für sie galt, ist jetzt ausgeschaltet", g.Name)
		}
	}
	zuordnung := func(tabelle string, wer func(zeile) zahl) map[zahl][]zahl {
		l, da := t[tabelle]
		if !da {
			return nil
		}
		m := map[zahl][]zahl{}
		for _, z := range l {
			m[wer(z)] = append(m[wer(z)], z.Gruppe)
		}
		return m
	}
	// fuer übersetzt die Gruppen eines Eintrags. Die Gruppe 0 bekommt jedes
	// Gerät ohne eigene Angabe, sie entspricht "alle".
	fuer := func(m map[zahl][]zahl, z zeile, was string) (namen []string, an bool) {
		if m == nil {
			return nil, z.an()
		}
		ids := m[z.ID]
		aktiv := slices.DeleteFunc(slices.Clone(ids), func(id zahl) bool { g, da := gruppen[id]; return !da && id != 0 || da && !g.an() })
		if an = z.an(); len(aktiv) == 0 {
			if len(ids) == 0 {
				s.hinweis("Eintrag ohne Gruppe wirkte in Pi-hole nicht und ist ausgeschaltet", was)
			}
			aktiv, an = ids, false
		}
		if len(aktiv) == 0 || slices.Contains(aktiv, 0) {
			return nil, an
		}
		for _, id := range aktiv {
			if n := gruppen[id].Name; n != "" {
				namen = append(namen, n)
			}
		}
		// Nur unbekannte Gruppen: nicht versehentlich auf alle ausweiten.
		return namen, an && len(namen) > 0
	}

	zu := zuordnung("adlist_by_group", func(z zeile) zahl { return z.Liste })
	for _, l := range t["adlist"] {
		if l.Typ != 0 {
			s.hinweis("Liste mit Ausnahmen nicht übernommen, hier gibt es nur einzelne Ausnahmen", l.Adresse)
			continue
		}
		g, an := fuer(zu, l, l.Adresse)
		s.liste(l.Kommentar, l.Adresse, an, g)
	}

	zu = zuordnung("domainlist_by_group", func(z zeile) zahl { return z.Regel })
	for _, r := range t["domainlist"] {
		// Art: 0 erlaubt, 1 blockiert, 2 und 3 dasselbe als Regex.
		domain, genau := r.Domain, true
		if r.Typ == 2 || r.Typ == 3 {
			m := platzhalter.FindStringSubmatch(r.Domain)
			if m == nil {
				s.hinweis("Regex-Regel nicht übernommen", r.Domain)
				continue
			}
			domain, genau = strings.ReplaceAll(m[1], `\.`, "."), false
		} else if r.Typ < 0 || r.Typ > 3 {
			s.hinweis("Regel unbekannter Art nicht übernommen", r.Domain)
			continue
		}
		g, an := fuer(zu, r, r.Domain)
		s.regel(r.Typ == 0 || r.Typ == 2, domain, genau, an, g)
	}

	zu = zuordnung("client_by_group", func(z zeile) zahl { return z.Geraet })
	for _, c := range t["client"] {
		wer := c.IP
		if c.Kommentar != "" {
			wer += " (" + c.Kommentar + ")"
		}
		var ips []netip.Addr
		mac := einstellungen.MAC(c.IP)
		if ip, err := netip.ParseAddr(strings.TrimSpace(c.IP)); err == nil {
			ips = append(ips, ip)
		} else if mac == "" {
			s.hinweis("Gerät nicht übernommen. Netze, Rechnernamen und Schnittstellen gehen hier nicht als Gerät", wer)
			continue
		}
		gruppe, alle := "", zu == nil
		for _, id := range zu[c.ID] {
			g := gruppen[id]
			switch {
			case id == 0:
				alle = true
			case g.Name == "" || !g.an():
			case gruppe == "":
				gruppe = g.Name
			default:
				s.hinweis("Gerät war in mehreren Gruppen, hier geht nur eine. Es fehlt", wer+" in "+g.Name)
			}
		}
		if !alle {
			s.hinweis("Gerät war nicht in der Gruppe Default. Hier gilt für es trotzdem, was für alle gilt", wer)
		}
		s.geraet(c.Kommentar, ips, mac, gruppe)
	}
}

func zeilen(b []byte, f func(string)) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		t, _, _ := strings.Cut(sc.Text(), "#")
		if t = strings.TrimSpace(t); t != "" {
			f(t)
		}
	}
}

func (s *sammler) hosts(b []byte) { zeilen(b, s.host) }

// host liest "IP Name [Name …]".
func (s *sammler) host(z string) {
	z, _, _ = strings.Cut(z, "#")
	f := strings.Fields(z)
	if len(f) < 2 {
		s.hinweis("Eigener Name nicht übernommen, Name oder Ziel ist ungültig", z)
		return
	}
	if _, err := netip.ParseAddr(f[0]); err != nil {
		s.hinweis("Eigener Name nicht übernommen, Name oder Ziel ist ungültig", z)
		return
	}
	for _, n := range f[1:] {
		s.eigenerName(n, f[0])
	}
}

// cname liest "Name[,Name …],Ziel[,TTL]".
func (s *sammler) cname(z string) {
	f := strings.Split(z, ",")
	if n := len(f); n > 2 {
		if _, err := strconv.Atoi(strings.TrimSpace(f[n-1])); err == nil {
			f = f[:n-1]
		}
	}
	if len(f) < 2 {
		s.hinweis("Eigener Name nicht übernommen, Name oder Ziel ist ungültig", z)
		return
	}
	for _, n := range f[:len(f)-1] {
		s.eigenerName(n, f[len(f)-1])
	}
}

// raute macht aus der Schreibweise von dnsmasq "IP#Port" die übliche.
func raute(t string) (netip.AddrPort, bool) {
	ip, port, da := strings.Cut(strings.TrimSpace(t), "#")
	p := uint64(53)
	if da {
		var err error
		if p, err = strconv.ParseUint(port, 10, 16); err != nil || p == 0 {
			return netip.AddrPort{}, false
		}
	}
	a, err := netip.ParseAddr(ip)
	return netip.AddrPortFrom(a.Unmap(), uint16(p)), err == nil
}

func (s *sammler) piholeServer(t string) {
	if an, ok := raute(t); ok {
		if an.Port() == 53 {
			t = an.Addr().String()
		} else {
			t = an.String()
		}
	}
	s.anbieter(t)
}

// heimnetz übernimmt die bedingte Weiterleitung: die Domain des Routers und die
// Namen zu den Adressen seines Netzes.
func (s *sammler) heimnetz(netz, server, domain string) {
	an, ok := raute(server)
	if !ok {
		s.hinweis("Weiterleitung nicht übernommen, das Ziel muss eine IP-Adresse sein", netz+" → "+server)
		return
	}
	if domain = strings.TrimSpace(domain); domain != "" {
		s.weiter(domain, an)
	}
	p, err := netip.ParsePrefix(strings.TrimSpace(netz))
	if err != nil {
		if ip, e := netip.ParseAddr(strings.TrimSpace(netz)); e == nil {
			p, err = ip.Prefix(ip.BitLen())
		}
	}
	zone := ""
	if err == nil {
		zone = umkehrzone(p)
	}
	if zone == "" {
		s.hinweis("Gerätenamen zu diesem Netz werden nicht weitergeleitet, seine Größe passt nicht zu einer DNS-Zone", netz)
		return
	}
	s.weiter(zone, an)
}

// dhcpHost liest feste Adressen: "[MAC][,…][,IP][,Name][,Dauer]".
func (s *sammler) dhcpHost(z string) {
	var ips []netip.Addr
	mac, name := "", ""
	for f := range strings.SplitSeq(z, ",") {
		f = strings.TrimSpace(f)
		if m := einstellungen.MAC(f); m != "" {
			mac = m
		} else if ip, err := netip.ParseAddr(strings.Trim(f, "[]")); err == nil {
			ips = append(ips, ip)
		} else if name == "" && !strings.ContainsAny(f, ":*") && f != "ignore" && f != "infinite" && !dauer.MatchString(f) {
			name = f
		}
	}
	if mac == "" && len(ips) == 0 {
		s.hinweis("Feste Adresse nicht übernommen, MAC- oder IP-Adresse fehlt", z)
		return
	}
	s.geraet(name, ips, mac, "")
}

var dauer = regexp.MustCompile(`^[0-9]+[smhdw]?$`)

const dhcpHinweis = "DHCP war eingeschaltet. Den Adressbereich bitte beim Netz neu eintragen"

func (s *sammler) setupVars(b []byte) {
	v := map[string]string{}
	zeilen(bytes.ReplaceAll(b, []byte("#"), []byte("\x00")), func(z string) {
		k, w, _ := strings.Cut(z, "=")
		v[k] = strings.ReplaceAll(w, "\x00", "#") // PIHOLE_DNS_1=1.1.1.1#53
	})
	for i := 1; i <= maxTeile; i++ {
		w, da := v["PIHOLE_DNS_"+strconv.Itoa(i)]
		if !da {
			break
		}
		s.piholeServer(w)
	}
	if v["REV_SERVER"] == "true" {
		s.heimnetz(v["REV_SERVER_CIDR"], v["REV_SERVER_TARGET"], v["REV_SERVER_DOMAIN"])
	}
	s.wenn(v["CONDITIONAL_FORWARDING"] == "true", "Weiterleitung in der Schreibweise alter Versionen wurde nicht übernommen")
	s.wenn(v["DHCP_ACTIVE"] == "true", dhcpHinweis)
	s.wenn(v["BLOCKING_ENABLED"] == "false", "Der Schutz war in Pi-hole ausgeschaltet, hier ist er an")
}

func (s *sammler) dnsmasq(datei string, b []byte) {
	// Diese Dateien erzeugt Pi-hole selbst aus setupVars.conf.
	if datei == "01-pihole.conf" || datei == "02-pihole-dhcp.conf" || datei == "06-rfc6761.conf" {
		return
	}
	zeilen(bytes.ReplaceAll(b, []byte("#"), []byte("\x00")), func(z string) {
		z, _, _ = strings.Cut(strings.ReplaceAll(z, "\x00", "#"), " #")
		if z[0] != '#' {
			s.dnsmasqZeile(datei, z)
		}
	})
}

func (s *sammler) dnsmasqZeile(datei, z string) {
	k, w, _ := strings.Cut(z, "=")
	k, w = strings.TrimSpace(k), strings.TrimSpace(w)
	switch k {
	case "cname":
		s.cname(w)
		return
	case "dhcp-host":
		s.dhcpHost(w)
		return
	case "address", "server":
		// "/domain/…/ziel" gilt für die Domains und alles darunter.
		f := strings.Split(w, "/")
		if len(f) < 3 || f[0] != "" || slices.Contains(f[1:], "") {
			break
		}
		for _, d := range f[1 : len(f)-1] {
			if an, ok := raute(f[len(f)-1]); k == "server" && ok {
				s.weiter(d, an)
			} else if k == "address" {
				s.eigenerName(d, f[len(f)-1])
				s.eigenerName("*."+d, f[len(f)-1])
			} else {
				s.hinweis("Eigene Zeile für dnsmasq nicht übernommen", datei+": "+z)
			}
		}
		return
	}
	s.hinweis("Eigene Zeile für dnsmasq nicht übernommen", datei+": "+z)
}

type piholeToml struct {
	DNS struct {
		Upstreams []string `toml:"upstreams"`
		Hosts     []string `toml:"hosts"`
		CNAMEs    []string `toml:"cnameRecords"`
		Rev       []string `toml:"revServers"`
		Blockiert struct {
			An *bool `toml:"active"`
		} `toml:"blocking"`
	} `toml:"dns"`
	DHCP struct {
		An    bool     `toml:"active"`
		Hosts []string `toml:"hosts"`
	} `toml:"dhcp"`
	Misc struct {
		Ordner bool     `toml:"etc_dnsmasq_d"`
		Zeilen []string `toml:"dnsmasq_lines"`
	} `toml:"misc"`
}

func (s *sammler) toml(b []byte) error {
	if len(b) > 1<<20 || tief(b) > 1000 {
		return errors.New("die Datei ist zu groß oder zu tief verschachtelt")
	}
	var c piholeToml
	if _, err := toml.NewDecoder(bytes.NewReader(b)).Decode(&c); err != nil {
		return errors.New("die Datei ist nicht lesbar")
	}
	for _, u := range c.DNS.Upstreams {
		s.piholeServer(u)
	}
	for _, h := range c.DNS.Hosts {
		s.host(h)
	}
	for _, n := range c.DNS.CNAMEs {
		s.cname(n)
	}
	for _, r := range c.DNS.Rev {
		// "<an>,<Netz>,<Server>[#Port][,<Domain>]"
		f := strings.Split(r, ",")
		if len(f) < 3 || strings.TrimSpace(f[0]) != "true" {
			s.hinweis("Abgeschaltete oder unlesbare Weiterleitung nicht übernommen", r)
			continue
		}
		s.heimnetz(f[1], f[2], strings.Join(f[3:], ","))
	}
	for _, h := range c.DHCP.Hosts {
		s.dhcpHost(h)
	}
	for _, z := range c.Misc.Zeilen {
		s.dnsmasqZeile("misc.dnsmasq_lines", z)
	}
	s.wenn(c.Misc.Ordner, "Eigene Dateien aus /etc/dnsmasq.d wurden nicht übernommen")
	s.wenn(c.DHCP.An, dhcpHinweis)
	s.wenn(aus(c.DNS.Blockiert.An), "Der Schutz war in Pi-hole ausgeschaltet, hier ist er an")
	return nil
}

// tief schätzt die Verschachtelung. Der TOML-Leser ruft sich je Ebene selbst
// auf und würde an Millionen offener Klammern scheitern.
func tief(b []byte) (groesste int) {
	jetzt := 0
	for _, c := range b {
		switch c {
		case '[', '{':
			jetzt++
			groesste = max(groesste, jetzt)
		case ']', '}':
			jetzt = max(jetzt-1, 0)
		}
	}
	return groesste
}
