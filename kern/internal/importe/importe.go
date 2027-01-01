// Package importe liest Sicherungen von AdGuard Home und Pi-hole und mischt sie
// in die eigenen Einstellungen. Alle Eingaben gelten als nicht vertrauenswürdig:
// Nichts landet auf der Platte, jede Größe ist begrenzt.
package importe

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"dnsblocker/internal/einstellungen"
)

const (
	maxDatei     = 16 << 20 // so groß darf die hochgeladene Datei sein
	maxTeil      = 16 << 20 // so groß darf ein Teil eines Archivs entpackt sein
	maxGesamt    = 64 << 20 // so viel darf ein Archiv insgesamt ergeben
	maxTeile     = 2000
	maxZeilen    = 50_000 // je Tabelle
	maxEintraege = 20_000 // je Art im Ergebnis
)

// Namen der Quellen.
const (
	QuelleAdGuard = "AdGuard Home"
	QuellePihole5 = "Pi-hole 5"
	QuellePihole6 = "Pi-hole 6"
)

// Ergebnis ist, was sich aus einer Sicherung übernehmen lässt.
type Ergebnis struct {
	Quelle    string                   `json:"quelle"`
	Listen    []Liste                  `json:"listen"`
	Blockiert []Regel                  `json:"blockiert"`
	Erlaubt   []Regel                  `json:"erlaubt"`
	Namen     []einstellungen.Name     `json:"namen"`
	Weiter    []einstellungen.Weiter   `json:"weiterleiten"`
	Geraete   []Geraet                 `json:"geraete"`
	Gruppen   []string                 `json:"gruppen"`
	Anbieter  []einstellungen.Anbieter `json:"anbieter"`
	// Hinweise nennt alles, was fehlt oder sich jetzt anders verhält.
	Hinweise []string `json:"hinweise"`
}

// Liste ist eine Blockliste. Ohne Gruppen gilt sie für alle.
type Liste struct {
	Name    string   `json:"name"`
	Adresse string   `json:"adresse"`
	An      bool     `json:"an"`
	Gruppen []string `json:"gruppen"`
}

// Regel ist eine eigene Domain. Ohne Gruppen gilt sie für alle.
type Regel struct {
	Domain  string   `json:"domain"`
	An      bool     `json:"an"`
	Gruppen []string `json:"gruppen"`
}

type Geraet struct {
	Name   string   `json:"name"`
	IPs    []string `json:"ips"`
	MAC    string   `json:"mac"`
	Gruppe string   `json:"gruppe"`
}

// Lies erkennt das Format am Inhalt. name dient nur der Fehlermeldung.
func Lies(name string, r io.Reader) (*Ergebnis, error) {
	roh, err := io.ReadAll(io.LimitReader(r, maxDatei+1))
	if err != nil {
		return nil, err
	}
	if len(roh) > maxDatei {
		return nil, fmt.Errorf("die Datei ist größer als %d MB", maxDatei>>20)
	}
	s := &sammler{Ergebnis: &Ergebnis{
		Listen: []Liste{}, Blockiert: []Regel{}, Erlaubt: []Regel{}, Namen: []einstellungen.Name{}, Weiter: []einstellungen.Weiter{},
		Geraete: []Geraet{}, Gruppen: []string{}, Anbieter: []einstellungen.Anbieter{}, Hinweise: []string{},
	}}
	switch {
	case bytes.HasPrefix(roh, []byte("\x1f\x8b")):
		err = s.pihole5(roh)
	case bytes.HasPrefix(roh, []byte("PK\x03\x04")):
		err = s.pihole6(roh)
	default:
		err = s.adguard(roh)
	}
	if err != nil {
		return nil, fmt.Errorf("%q: %w", kurz(name), err)
	}
	s.schliesse()
	return s.Ergebnis, nil
}

var errFremd = errors.New("das ist weder eine AdGuardHome.yaml noch eine Teleporter-Sicherung von Pi-hole")

// sammler füllt das Ergebnis und fasst gleichartige Hinweise zusammen.
type sammler struct {
	*Ergebnis
	gruende []*grund
}

type grund struct {
	text      string
	zahl      int
	beispiele []string
}

// hinweis merkt sich, dass was aus dem genannten Grund auffällt. Ohne was
// steht der Text allein.
func (s *sammler) hinweis(text, was string) {
	i := slices.IndexFunc(s.gruende, func(g *grund) bool { return g.text == text })
	if i < 0 {
		i = len(s.gruende)
		s.gruende = append(s.gruende, &grund{text: text})
	}
	g := s.gruende[i]
	if was = kurz(was); was == "" || slices.Contains(g.beispiele, was) {
		return
	}
	g.zahl++
	if len(g.beispiele) < 10 {
		g.beispiele = append(g.beispiele, was)
	}
}

func (s *sammler) wenn(ja bool, text string) {
	if ja {
		s.hinweis(text, "")
	}
}

func (s *sammler) schliesse() {
	for _, g := range s.gruende {
		t := g.text
		if len(g.beispiele) > 0 {
			t += ": " + strings.Join(g.beispiele, ", ")
		}
		if n := g.zahl - len(g.beispiele); n > 0 {
			t += fmt.Sprintf(" und %d weitere", n)
		}
		s.Hinweise = append(s.Hinweise, t)
	}
	s.gruende = nil
}

// kurz macht fremden Text anzeigbar: eine Zeile, höchstens 60 Zeichen.
func kurz(t string) string {
	t = strings.Join(strings.FieldsFunc(strings.ToValidUTF8(t, ""), func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }), " ")
	if r := []rune(t); len(r) > 60 {
		t = string(r[:59]) + "…"
	}
	return t
}

func voll[T any](s *sammler, l []T, was string) bool {
	if len(l) < maxEintraege {
		return false
	}
	s.hinweis(fmt.Sprintf("Mehr als %d %s, der Rest fehlt", maxEintraege, was), "")
	return true
}

const genauer = "Galt nur für den genauen Namen, hier auch für alle Unterdomains"

func (s *sammler) regel(erlauben bool, domain string, genau, an bool, gruppen []string) {
	d := einstellungen.Domain(domain)
	if d == "" || strings.Contains(domain, "*") {
		s.hinweis("Regel nicht übernommen, die Domain ist ungültig oder enthält einen Platzhalter", domain)
		return
	}
	ziel := &s.Blockiert
	if erlauben {
		ziel = &s.Erlaubt
	}
	if voll(s, *ziel, "eigene Regeln") {
		return
	}
	if genau {
		s.hinweis(genauer, d)
	}
	*ziel = append(*ziel, Regel{d, an, gruppen})
}

func (s *sammler) liste(name, adresse string, an bool, gruppen []string) {
	u, err := url.Parse(strings.TrimSpace(adresse))
	switch {
	case err != nil:
		s.hinweis("Liste nicht übernommen, die Adresse ist ungültig", name)
	case u.User != nil:
		s.hinweis("Liste nicht übernommen, die Adresse enthält Zugangsdaten", u.Redacted())
	case u.Scheme == "http":
		s.hinweis("Liste nicht übernommen, nur https:// ist erlaubt. Füge sie mit https:// neu hinzu, falls es das gibt", adresse)
	case u.Scheme != "https" || u.Host == "":
		s.hinweis("Liste nicht übernommen, sie liegt nicht im Internet", adresse)
	case voll(s, s.Listen, "Listen"):
	default:
		if name = kurz(name); name == "" {
			name = u.Hostname()
		}
		s.Listen = append(s.Listen, Liste{name, u.String(), an, gruppen})
	}
}

func (s *sammler) eigenerName(name, ziel string) {
	n, z := einstellungen.LokalerName(name), ""
	if ip, err := netip.ParseAddr(strings.TrimSpace(ziel)); err == nil {
		z = ip.Unmap().WithZone("").String()
	} else if !strings.Contains(ziel, "*") {
		z = einstellungen.LokalerName(ziel)
	}
	if n == "" || z == "" {
		s.hinweis("Eigener Name nicht übernommen, Name oder Ziel ist ungültig", name+" → "+ziel)
		return
	}
	if x := (einstellungen.Name{Name: n, Ziel: z}); !slices.Contains(s.Namen, x) && !voll(s, s.Namen, "eigene Namen") {
		s.Namen = append(s.Namen, x)
	}
}

func (s *sammler) weiter(domain string, an netip.AddrPort) {
	d := einstellungen.LokalerName(domain)
	if d == "" {
		s.hinweis("Weiterleitung nicht übernommen, die Domain ist ungültig", domain)
		return
	}
	if rest, ok := strings.CutPrefix(d, "*."); ok {
		s.hinweis("Weiterleitung galt nur für Unterdomains, hier auch für die Domain selbst", rest)
		d = rest
	}
	if i := slices.IndexFunc(s.Weiter, func(w einstellungen.Weiter) bool { return w.Domain == d }); i >= 0 {
		if s.Weiter[i].Adresse != an.String() {
			s.hinweis("Weiterleitung geht nur an einen Server, der weitere fehlt", d+" → "+an.String())
		}
		return
	}
	if !voll(s, s.Weiter, "Weiterleitungen") {
		s.Weiter = append(s.Weiter, einstellungen.Weiter{Domain: d, Adresse: an.String()})
	}
}

// geraet fasst Angaben zum selben Gerät zusammen. Gleich ist, was die
// MAC-Adresse oder eine IP-Adresse teilt.
func (s *sammler) geraet(name string, ips []netip.Addr, mac, gruppe string) {
	var texte []string
	for _, ip := range ips {
		texte = append(texte, ip.Unmap().WithZone("").String())
	}
	i := slices.IndexFunc(s.Geraete, func(g Geraet) bool {
		return mac != "" && g.MAC == mac || (mac == "" || g.MAC == "") && slices.ContainsFunc(texte, func(t string) bool { return slices.Contains(g.IPs, t) })
	})
	if i < 0 {
		if voll(s, s.Geraete, "Geräte") {
			return
		}
		i = len(s.Geraete)
		s.Geraete = append(s.Geraete, Geraet{IPs: []string{}})
	}
	g := &s.Geraete[i]
	for _, t := range texte {
		if j := slices.IndexFunc(s.Geraete, func(x Geraet) bool { return slices.Contains(x.IPs, t) }); j < 0 {
			g.IPs = append(g.IPs, t)
		} else if j != i {
			s.hinweis("Adresse gehört in der Sicherung zu mehreren Geräten und bleibt beim ersten", t)
		}
	}
	if g.MAC == "" {
		g.MAC = mac
	}
	if g.Gruppe == "" {
		g.Gruppe = gruppe
	}
	if name = kurz(name); g.Name == "" || name != "" && (slices.Contains(g.IPs, g.Name) || g.Name == g.MAC) {
		g.Name = name
	}
	if g.Name == "" {
		g.Name = g.MAC
		if len(g.IPs) > 0 {
			g.Name = g.IPs[0]
		}
	}
}

// bekannt sind Anbieter mit fester Adresse und geprüftem Namen für DNS over
// TLS. Jedes Paar wurde am 31.12.2026 mit einer TLS-Verbindung geprüft.
var bekannt = []struct{ name, tls, ips string }{
	{"Quad9", "dns.quad9.net", "9.9.9.9 149.112.112.112"},
	{"Quad9 ungefiltert", "dns10.quad9.net", "9.9.9.10 149.112.112.10"},
	{"Quad9 mit ECS", "dns11.quad9.net", "9.9.9.11 149.112.112.11"},
	{"Cloudflare", "cloudflare-dns.com", "1.1.1.1 1.0.0.1"},
	{"Cloudflare Security", "security.cloudflare-dns.com", "1.1.1.2 1.0.0.2"},
	{"Cloudflare Family", "family.cloudflare-dns.com", "1.1.1.3 1.0.0.3"},
	{"Google", "dns.google", "8.8.8.8 8.8.4.4"},
	{"AdGuard", "dns.adguard-dns.com", "94.140.14.14 94.140.15.15"},
	{"AdGuard Family", "family.adguard-dns.com", "94.140.14.15 94.140.15.16"},
	{"AdGuard ungefiltert", "unfiltered.adguard-dns.com", "94.140.14.140 94.140.14.141"},
	{"OpenDNS", "dns.opendns.com", "208.67.222.222 208.67.220.220"},
	{"dnsforge", "dnsforge.de", "176.9.93.198 176.9.1.117"},
	{"Digitale Gesellschaft", "dns.digitale-gesellschaft.ch", "185.95.218.42 185.95.218.43"},
}

// verschluesselt sind die Schemas, die so übernommen werden, wie sie sind.
var verschluesselt = map[string]bool{"tls": true, "https": true, "h3": true, "quic": true}

// anbieter übernimmt einen allgemeinen DNS-Server. Den Eintrag samt Schema
// (udp, tcp, tls, https, h3, quic, sdns) schreibt AdGuard Home so, Pi-hole
// kennt nur Adresse und Port.
func (s *sammler) anbieter(eintrag string) {
	schema, rest, ok := strings.Cut(eintrag, "://")
	if !ok {
		schema, rest = "", eintrag
	}
	host, pfad, _ := strings.Cut(rest, "/")
	ueblich, protokoll := uint16(853), einstellungen.ProtTLS
	switch schema {
	case "https", "h3":
		ueblich, protokoll = 443, schema
	case "quic":
		protokoll = schema
	default:
		pfad = ""
	}
	if pfad, _, _ = strings.Cut(pfad, "?"); pfad != "" {
		if pfad = "/" + pfad; pfad == einstellungen.PfadVorgabe {
			pfad = ""
		}
	}
	port := ueblich
	ap, istIP := ziel(host, 53)
	if istIP {
		if verschluesselt[schema] && !strings.HasSuffix(host, "]") && netip.AddrPort(ap).Port() != 53 {
			port = ap.Port()
		}
	} else {
		if h, p, ok := strings.Cut(host, ":"); ok && p != "" {
			if n, err := strconv.ParseUint(p, 10, 16); err == nil && n > 0 && verschluesselt[schema] {
				port = uint16(n)
			}
			host = h
		}
		host = strings.ToLower(host)
	}
	if schema == "sdns" {
		s.hinweis("DNS-Server nicht übernommen, DNS-Stempel (sdns://) werden nicht unterstützt", eintrag)
		return
	}
	for _, b := range bekannt {
		ips := strings.Fields(b.ips)
		ip := ips[0]
		if istIP && slices.Contains(ips, ap.Addr().String()) {
			ip = ap.Addr().String()
		} else if istIP || host != b.tls && !(host == "one.one.one.one" && b.name == "Cloudflare") {
			continue
		}
		if !verschluesselt[schema] {
			s.hinweis("DNS-Server wird jetzt über DNS over TLS gefragt", eintrag)
		}
		s.nimmAnbieter(einstellungen.Anbieter{Name: b.name, Adresse: netip.AddrPortFrom(netip.MustParseAddr(ip), port).String(), TLSName: b.tls, An: true, Protokoll: protokoll, Pfad: pfad})
		return
	}
	switch {
	case !istIP:
		s.hinweis("DNS-Server nicht übernommen. Trage ihn unter Auflösung mit IP-Adresse und TLS-Namen ein", eintrag)
	case ap.Addr().IsLoopback() || ap.Addr().IsUnspecified():
		s.hinweis("DNS-Server auf demselben Rechner nicht übernommen, dieser Server löst selbst auf", eintrag)
	case schema != "" && schema != "udp" && schema != "tcp":
		s.hinweis("DNS-Server nicht übernommen, zur Verschlüsselung fehlt der TLS-Name", eintrag)
	default:
		s.nimmAnbieter(einstellungen.Anbieter{Name: ap.Addr().String(), Adresse: ap.String(), An: true, Klartext: true})
	}
}

func (s *sammler) nimmAnbieter(a einstellungen.Anbieter) {
	if !slices.Contains(s.Anbieter, a) && !voll(s, s.Anbieter, "DNS-Server") {
		s.Anbieter = append(s.Anbieter, a)
	}
}

// ziel versteht IP-Adressen mit und ohne Port, auch in eckigen Klammern.
func ziel(t string, port uint16) (netip.AddrPort, bool) {
	t = strings.TrimSpace(t)
	if ap, err := netip.ParseAddrPort(t); err == nil {
		return netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port()), ap.Port() > 0
	}
	ip, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(t, "["), "]"))
	return netip.AddrPortFrom(ip.Unmap(), port), err == nil
}

// umkehrzone nennt die Zone für Namen zu Adressen, etwa 178.168.192.in-addr.arpa.
// Das geht nur, wenn das Netz an einer Stelle des Namens endet.
func umkehrzone(p netip.Prefix) string {
	p = p.Masked()
	a, schritt, endung := p.Addr().AsSlice(), 8, "in-addr.arpa"
	if p.Addr().Is6() {
		schritt, endung = 4, "ip6.arpa"
	}
	if p.Bits() <= 0 || p.Bits()%schritt != 0 {
		return ""
	}
	for i := range p.Bits() / schritt {
		teil := strconv.Itoa(int(a[i*schritt/8]))
		if schritt == 4 {
			teil = strconv.FormatInt(int64(a[i/2]>>(4*(1-i%2))&15), 16)
		}
		endung = teil + "." + endung
	}
	return endung
}
