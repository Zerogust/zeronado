package importe

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"dnsblocker/internal/einstellungen"
)

// Aufbau der AdGuardHome.yaml nach den Quellen von AdGuard Home (Stand
// Dezember 2026, Schema 35), https://github.com/AdguardTeam/AdGuardHome:
//   - internal/configmgr/*.go: alle Felder
//   - internal/configmigrate/v14.go: "clients" war vor Schema 14 eine Liste
//   - internal/configmigrate/v26.go: der Filterteil stand vor Schema 26 unter "dns"
//   - internal/configmigrate/v31.go: "enabled" bei rewrites erst ab Schema 31
//
// Schreibweise der Server: https://github.com/AdguardTeam/AdGuardHome/wiki/Configuration#upstreams
// Schreibweise der Regeln: https://adguard-dns.io/kb/general/dns-filtering-syntax/

type aghFilter struct {
	Rewrites []struct {
		Domain string `yaml:"domain"`
		Answer string `yaml:"answer"`
		An     *bool  `yaml:"enabled"`
	} `yaml:"rewrites"`
	RewritesAn   *bool     `yaml:"rewrites_enabled"`
	FilterAn     *bool     `yaml:"filtering_enabled"`
	SchutzAn     *bool     `yaml:"protection_enabled"`
	Jugend       bool      `yaml:"parental_enabled"`
	SafeBrowsing bool      `yaml:"safebrowsing_enabled"`
	SafeSearch   yaml.Node `yaml:"safe_search"`
	SafeAlt      bool      `yaml:"safesearch_enabled"`
	Dienste      yaml.Node `yaml:"blocked_services"`
}

type aghListe struct {
	An      bool   `yaml:"enabled"`
	Adresse string `yaml:"url"`
	Name    string `yaml:"name"`
}

type aghClient struct {
	Name          string    `yaml:"name"`
	IDs           []string  `yaml:"ids"`
	Tags          []string  `yaml:"tags"`
	Upstreams     []string  `yaml:"upstreams"`
	Dienste       yaml.Node `yaml:"blocked_services"`
	GlobalDienste *bool     `yaml:"use_global_blocked_services"`
	Global        *bool     `yaml:"use_global_settings"`
	OhneProtokoll bool      `yaml:"ignore_querylog"`
}

type aghDatei struct {
	Schema *int `yaml:"schema_version"`
	DNS    *struct {
		aghFilter `yaml:",inline"`
		Upstream  []string  `yaml:"upstream_dns"`
		Datei     string    `yaml:"upstream_dns_file"`
		Ersatz    []string  `yaml:"fallback_dns"`
		PTR       []string  `yaml:"local_ptr_upstreams"`
		Erlaubt   []string  `yaml:"allowed_clients"`
		Verboten  []string  `yaml:"disallowed_clients"`
		Hosts     []string  `yaml:"blocked_hosts"`
		Bogus     []string  `yaml:"bogus_nxdomain"`
		Ipset     yaml.Node `yaml:"ipset"`
		OhneIPv6  bool      `yaml:"aaaa_disabled"`
	} `yaml:"dns"`
	Filter  aghFilter  `yaml:"filtering"`
	Listen  []aghListe `yaml:"filters"`
	Weiss   []aghListe `yaml:"whitelist_filters"`
	Regeln  []string   `yaml:"user_rules"`
	Clients yaml.Node  `yaml:"clients"`
	Nutzer  yaml.Node  `yaml:"users"`
	DHCP    struct {
		An bool `yaml:"enabled"`
	} `yaml:"dhcp"`
	TLS struct {
		An bool `yaml:"enabled"`
	} `yaml:"tls"`
	Protokoll struct {
		Ohne []string `yaml:"ignored"`
	} `yaml:"querylog"`
}

func (s *sammler) adguard(roh []byte) error {
	var knoten yaml.Node
	if err := yaml.Unmarshal(roh, &knoten); err != nil || len(knoten.Content) != 1 || knoten.Content[0].Kind != yaml.MappingNode {
		return errFremd
	}
	if hatVerweis(&knoten) {
		return errors.New("die Datei enthält YAML-Verweise, die AdGuard Home nie schreibt")
	}
	var d aghDatei
	var typ *yaml.TypeError
	if err := knoten.Decode(&d); errors.As(err, &typ) {
		s.hinweis("Einzelne Felder der Datei waren unlesbar und fehlen", "")
	} else if err != nil {
		return errFremd
	}
	if d.Schema == nil || d.DNS == nil {
		return errFremd
	}
	s.Quelle = QuelleAdGuard

	for _, l := range d.Listen {
		s.liste(l.Name, l.Adresse, l.An, nil)
	}
	for _, l := range d.Weiss {
		s.hinweis("Liste mit Ausnahmen nicht übernommen, hier gibt es nur einzelne Ausnahmen", l.Name)
	}
	for _, z := range d.Regeln {
		s.adguardRegel(z)
	}
	for _, f := range []aghFilter{d.DNS.aghFilter, d.Filter} {
		s.adguardFilter(f)
	}
	for _, z := range d.DNS.Upstream {
		s.adguardServer(z)
	}
	for _, z := range d.DNS.Ersatz {
		s.hinweis("Ersatz-Server nicht übernommen", z)
	}
	for _, z := range d.DNS.PTR {
		s.hinweis("Server für Gerätenamen nicht übernommen. Trage ihn unter Geräteerkennung als Namensserver ein", z)
	}
	for _, z := range slices.Concat(d.DNS.Erlaubt, d.DNS.Verboten) {
		s.hinweis("Zugriffsliste für Geräte nicht übernommen", z)
	}
	for _, z := range d.DNS.Hosts {
		// Diese drei stehen in jeder Datei und fragen nur die Version ab.
		if !slices.Contains([]string{"version.bind", "id.server", "hostname.bind"}, z) {
			s.hinweis("Unzulässige Domain (blocked_hosts) nicht übernommen. Lege sie als eigene Regel an", z)
		}
	}
	for _, z := range d.Protokoll.Ohne {
		s.hinweis("Domain bleibt nicht mehr aus dem Protokoll heraus", z)
	}
	s.wenn(d.DNS.Datei != "", "DNS-Server aus einer eigenen Datei (upstream_dns_file) stehen nicht in der Sicherung und fehlen")
	s.wenn(len(d.DNS.Bogus) > 0, "Umgedeutete Adressen (bogus_nxdomain) wurden nicht übernommen")
	s.wenn(len(d.DNS.Ipset.Content) > 0, "ipset-Regeln wurden nicht übernommen")
	s.wenn(d.DNS.OhneIPv6, "IPv6 war abgeschaltet. Das lässt sich in den DNS-Einstellungen wieder einschalten")
	s.wenn(d.DHCP.An, "DHCP war eingeschaltet. Der Adressbereich und feste Adressen (data/leases.json) fehlen in der Sicherung oder wurden nicht übernommen")
	s.wenn(d.TLS.An, "Verschlüsselter Zugang samt Zertifikat und Schlüssel wurde nicht übernommen")
	s.wenn(len(d.Nutzer.Content) > 0, "Benutzer und Passwörter werden nie übernommen")
	s.adguardClients(&d.Clients)
	s.hinweis("Allgemeine Einstellungen wie Zwischenspeicher, Protokolldauer und Anfragegrenze bleiben, wie sie hier sind", "")
	return nil
}

func hatVerweis(n *yaml.Node) bool {
	return n.Kind == yaml.AliasNode || slices.ContainsFunc(n.Content, hatVerweis)
}

func aus(b *bool) bool { return b != nil && !*b }

// texte liest die Kennungen gesperrter Dienste. Vor Schema 21 stand dort eine
// einfache Liste, danach ein Block mit "ids" und "schedule".
func texte(n yaml.Node) (ids []string) {
	if n.Kind == yaml.MappingNode {
		var x struct {
			IDs []string `yaml:"ids"`
		}
		_ = n.Decode(&x)
		return x.IDs
	}
	_ = n.Decode(&ids)
	return ids
}

func (s *sammler) adguardFilter(f aghFilter) {
	for _, r := range f.Rewrites {
		switch {
		case aus(r.An) || aus(f.RewritesAn):
			s.hinweis("Abgeschalteter eigener Name nicht übernommen", r.Domain)
		case r.Answer == "A" || r.Answer == "AAAA":
			s.hinweis("Ausnahme von eigenen Namen nicht übernommen", r.Domain+" → "+r.Answer)
		default:
			s.eigenerName(r.Domain, r.Answer)
		}
	}
	for _, id := range texte(f.Dienste) {
		s.hinweis("Gesperrte Dienste nicht übernommen. Sperre sie auf der Seite „Dienste“ neu", id)
	}
	var sicher struct {
		An bool `yaml:"enabled"`
	}
	_ = f.SafeSearch.Decode(&sicher)
	s.wenn(sicher.An || f.SafeAlt, "SafeSearch war eingeschaltet und ist hier neu einzuschalten")
	s.wenn(f.Jugend, "Der Jugendschutz von AdGuard war eingeschaltet. Nimm dafür die Liste „Pornografie“")
	s.wenn(f.SafeBrowsing, "Der Schutz vor Schadseiten von AdGuard war eingeschaltet. Nimm dafür die Liste „Schadsoftware und Phishing“")
	s.wenn(aus(f.FilterAn) || aus(f.SchutzAn), "Der Schutz war in AdGuard Home ausgeschaltet, hier ist er an")
}

// adguardRegel übernimmt eine Zeile aus user_rules, wenn sie sich ohne
// Verlust ausdrücken lässt.
func (s *sammler) adguardRegel(zeile string) {
	z := strings.TrimSpace(zeile)
	if z == "" || z[0] == '!' || z[0] == '#' {
		return
	}
	if f := strings.Fields(strings.SplitN(z, "#", 2)[0]); len(f) > 1 {
		if ip, err := netip.ParseAddr(f[0]); err == nil {
			for _, name := range f[1:] {
				if ip.IsUnspecified() || ip.IsLoopback() {
					s.regel(false, name, true, true, nil)
				} else {
					s.eigenerName(name, f[0])
				}
			}
			return
		}
	}
	rest, erlauben := strings.CutPrefix(z, "@@")
	if strings.HasPrefix(rest, "/") {
		s.hinweis("Regex-Regel nicht übernommen", z)
		return
	}
	rest, zusatz, _ := strings.Cut(rest, "$")
	if zusatz != "" && zusatz != "important" {
		s.hinweis("Regel mit Zusätzen nicht übernommen", z)
		return
	}
	muster, mitUnter := strings.CutPrefix(rest, "||")
	if !mitUnter {
		muster = strings.TrimPrefix(rest, "|")
	}
	muster = strings.TrimSuffix(strings.TrimSuffix(muster, "|"), "^")
	if strings.Contains(muster, "*") || einstellungen.Domain(muster) == "" {
		s.hinweis("Regel mit Platzhalter oder unbekannter Schreibweise nicht übernommen", z)
		return
	}
	if zusatz != "" && !erlauben {
		s.hinweis("Regel mit $important übernommen, eine passende Ausnahme gewinnt hier trotzdem", z)
	}
	s.regel(erlauben, muster, !mitUnter, true, nil)
}

// adguardServer versteht "1.1.1.1", "tls://…" und "[/domain/…/]server server".
func (s *sammler) adguardServer(zeile string) {
	z := strings.TrimSpace(zeile)
	if z == "" || z[0] == '#' {
		return
	}
	rest, ok := strings.CutPrefix(z, "[/")
	if !ok {
		for _, x := range strings.Fields(z) {
			s.anbieter(x)
		}
		return
	}
	domains, server, ok := strings.Cut(rest, "/]")
	if !ok || domains == "" || strings.TrimSpace(server) == "" || strings.HasPrefix(strings.TrimSpace(server), "#") {
		s.hinweis("Sonderregel für DNS-Server nicht übernommen", z)
		return
	}
	for _, x := range strings.Fields(server) {
		x = strings.TrimPrefix(strings.TrimPrefix(x, "udp://"), "tcp://")
		an, ok := ziel(x, 53)
		if !ok {
			s.hinweis("Weiterleitung nicht übernommen, das Ziel muss eine unverschlüsselte IP-Adresse sein", z)
			continue
		}
		for d := range strings.SplitSeq(domains, "/") {

			s.weiter(d, an)
		}
	}
}

func (s *sammler) adguardClients(n *yaml.Node) {
	var l []aghClient
	if n.Kind == yaml.MappingNode {
		var x struct {
			L []aghClient `yaml:"persistent"`
		}
		_ = n.Decode(&x)
		l = x.L
	} else {
		_ = n.Decode(&l)
	}
	for _, c := range l {
		var ips []netip.Addr
		var macs []string
		for _, id := range c.IDs {
			if ip, err := netip.ParseAddr(id); err == nil {
				ips = append(ips, ip)
			} else if m := einstellungen.MAC(id); m != "" {
				macs = append(macs, m)
			} else if _, err := netip.ParsePrefix(id); err == nil {
				s.hinweis("Gerät steht für ein ganzes Netz und wurde nicht übernommen. Lege dafür ein Netz an", c.Name+" ("+id+")")
			} else {
				s.hinweis("Gerätekennung (ClientID) nicht übernommen", c.Name+" ("+id+")")
			}
		}
		switch {
		case len(c.IDs) == 0:
			s.hinweis("Gerät ohne IP- oder MAC-Adresse nicht übernommen", c.Name)
		case len(macs) == 0 && len(ips) > 0:
			s.geraet(c.Name, ips, "", "")
		}
		for i, m := range macs {
			name := c.Name
			if i > 0 {
				name, ips = fmt.Sprintf("%s %d", c.Name, i+1), nil
				s.hinweis("Gerät hatte mehrere MAC-Adressen und ist jetzt aufgeteilt", c.Name)
			}
			s.geraet(name, ips, m, "")
		}
		for _, x := range []struct {
			ja   bool
			text string
		}{
			{len(c.Tags) > 0, "Merkmale (Tags) von Geräten nicht übernommen"},
			{len(c.Upstreams) > 0, "Eigene DNS-Server einzelner Geräte nicht übernommen"},
			{aus(c.GlobalDienste) && len(texte(c.Dienste)) > 0, "Gesperrte Dienste einzelner Geräte nicht übernommen"},
			{aus(c.Global), "Eigene Schutzeinstellungen einzelner Geräte nicht übernommen, für sie gilt der allgemeine Schutz"},
			{c.OhneProtokoll, "Gerät steht jetzt im Protokoll. Nimm es bei Bedarf dort wieder aus"},
		} {
			if x.ja {
				s.hinweis(x.text, c.Name)
			}
		}
	}
}
