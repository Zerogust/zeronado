// Package einstellungen liest und prüft die Einstellungsdatei.
package einstellungen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"dnsblocker/internal/ausfall"
	"dnsblocker/internal/betrug"
	"dnsblocker/internal/ipv6"
	meldungen "dnsblocker/internal/meldungen/vorgaben"
	"dnsblocker/internal/proxy"
	sicherung "dnsblocker/internal/sicherung/vorgaben"
	"dnsblocker/internal/verschluesselt"
	waechter "dnsblocker/internal/waechter/vorgaben"
)

// Betriebsarten der Auflösung.
const (
	ModusSelbst   = "selbst"
	ModusAnbieter = "anbieter"
	ModusReserve  = "selbst+reserve"
)

type Einstellungen struct {
	DNS        DNS       `json:"dns"`
	Web        Web       `json:"web"`
	Aufloesung Aufl      `json:"aufloesung"`
	Gruppen    []Gruppe  `json:"gruppen"`
	Netze      []Netz    `json:"netze"`
	Geraete    []Geraet  `json:"geraete"`
	Listen     []Liste   `json:"listen"`
	Kategorien string    `json:"kategorien_adresse"`
	Regeln     []Regel   `json:"regeln"`
	Frei       []Frei    `json:"freigegeben"`
	PauseBis   time.Time `json:"pause_bis"`
	KI         KI        `json:"ki"`
	Log        Log       `json:"protokoll"`
	Erkennung  Erkennung `json:"erkennung"`
	Kinder     Kinder    `json:"kinder"`
	// Pflege ist die Sperrliste, die eine KI führt.
	Pflege Pflege `json:"listenpflege"`

	Betrug    betrug.Einstellungen    `json:"betrug"`
	Waechter  waechter.Einstellungen  `json:"waechter"`
	Meldungen meldungen.Einstellungen `json:"meldungen"`
	// Ausfall ist die gemeinsame Adresse zweier Server.
	Ausfall   ausfall.Einstellungen   `json:"ausfall"`
	IPv6      ipv6.Einstellungen      `json:"ipv6"`
	Sicherung sicherung.Einstellungen `json:"sicherung"`
	// Unterwegs ist der verschlüsselte Zugang von außerhalb.
	Unterwegs verschluesselt.Einstellungen `json:"unterwegs"`
	Webfilter proxy.Einstellungen          `json:"webfilter"`
	// WebfilterListen sind Adressen mit Regeln für ganze Webadressen.
	WebfilterListen []string `json:"webfilter_listen"`

	// Stunde, in der Listen neu geladen werden.
	Stunde int `json:"listen_stunde"`
	// Eingerichtet ist falsch, bis der Assistent durchlaufen oder
	// übersprungen wurde.
	Eingerichtet bool `json:"eingerichtet"`
}

// Log regelt, was von den Anfragen festgehalten wird.
type Log struct {
	Umfang    string `json:"umfang"`
	Speichern bool   `json:"speichern"` // auch auf die Platte
	Tage      int    `json:"tage"`
	// Syslog ist leer oder zum Beispiel udp://192.168.1.5:514.
	Syslog string `json:"syslog"`
	// Ohne nennt Geräte, die nie im Protokoll stehen.
	Ohne []string `json:"ohne"`
}

// Umfang des Protokolls.
const (
	LogVoll       = "voll"
	LogOhneGeraet = "ohne-geraet"
	LogAus        = "aus"
)

// Erkennung schätzt, was für ein Gerät hinter einer Adresse steckt.
type Erkennung struct {
	An bool `json:"an"`
	// Namensserver kennt die Gerätenamen im Netz, meist der Router.
	Namensserver string `json:"namensserver"`
	// Gruppen ordnet einer Geräteart eine Gruppe zu.
	Gruppen map[string]string `json:"gruppen"`
}

// KI ist der wahlweise angebundene Dienst für Erklärungen und Vorschläge. Der
// Schlüssel steht nicht hier, sondern in einer eigenen Datei.
type KI struct {
	An      bool   `json:"an"`
	Art     string `json:"art"`
	Adresse string `json:"adresse"`
	Modell  string `json:"modell"`
	// Zahlen heißt: Bei Fragen gehen auch die Nutzungszahlen von heute mit.
	Zahlen bool `json:"zahlen"`
	// Domains heißt: Dazu gehen die meistgefragten Domains von heute mit.
	Domains bool `json:"domains"`
	// Ohne nennt, was nie mitgeht, siehe KIDaten.
	Ohne []string `json:"ohne"`
	// SpeicherungErlaubt lässt bei OpenRouter auch Anbieter zu, die Fragen
	// aufheben. Ohne diese Erlaubnis kommen nur die übrigen infrage.
	SpeicherungErlaubt bool `json:"speicherung_erlaubt"`
	// Frueher war es umgekehrt benannt und ab Werk aus. Der alte Wert zählt
	// nicht mehr, damit der Schutz überall eingeschaltet ist.
	Frueher *bool `json:"ohne_speicherung,omitempty"`
	// Anonym ersetzt Namen von Geräten, Gruppen und Netzen durch Nummern.
	Anonym bool `json:"anonym"`
	// Die Funktionen lassen sich einzeln abschalten.
	Erklaeren bool `json:"erklaeren"`
	Fragen    bool `json:"fragen"`
	Waechter  bool `json:"waechter"`
}

// Arten der KI-Anbindung.
const (
	KIAnthropic = "anthropic"
	KIOpenAI    = "openai" // alles mit dieser Schnittstelle, auch Ollama
)

type DNS struct {
	Adressen []string `json:"adressen"`
	// Erlaubt sind die Netze, die überhaupt fragen dürfen. Ohne diese Grenze
	// wäre ein aus dem Internet erreichbarer Server ein offener Resolver.
	Erlaubt []string `json:"erlaubte_netze"`
	// Blockantwort: Was ein Gerät statt der Adresse bekommt.
	Blockantwort  string `json:"blockantwort"`
	SperrTTL      int    `json:"sperr_ttl"`
	OhneIPv6      bool   `json:"ohne_ipv6"`
	AlteAntworten bool   `json:"alte_antworten"`
	// SofortAntworten gibt kurz nach dem Ablauf noch die alte Antwort heraus
	// und erneuert sie im Hintergrund.
	SofortAntworten bool `json:"sofort_antworten"`
	Speicher        int  `json:"zwischenspeicher"`
	// Grenzen in Sekunden, wie lange eine Antwort gilt. 0 heißt: wie vom
	// Betreiber der Domain vorgesehen.
	MerkenMin int `json:"merken_min"`
	MerkenMax int `json:"merken_max"`
	// Diese beiden gelten erst nach einem Neustart.
	DNSSEC bool `json:"dnssec"`
	Limit  int  `json:"anfragen_je_minute"` // je Gerät, 0 heißt ohne Grenze

	// Heimschutz sperrt Domains aus dem Internet, die ins Heimnetz zeigen.
	Heimschutz bool `json:"heimschutz"`
	// Heimname ist die Endung für Gerätenamen, etwa drucker.home. Leer: aus.
	Heimname string `json:"heimname"`

	Namen  []Name   `json:"namen"`
	Weiter []Weiter `json:"weiterleiten"`
	// SafeSearch nennt, für wen Suchmaschinen nur jugendfreie Treffer zeigen.
	SafeSearch []string `json:"safesearch"`
	YouTube    string   `json:"youtube"` // zusätzlich zu SafeSearch: aus, mittel, streng
}

// Name ist ein eigener DNS-Eintrag. Ziel ist eine Adresse oder eine Domain.
type Name struct {
	Name string `json:"name"`
	Ziel string `json:"ziel"`
}

// Weiter schickt Anfragen zu einer Domain an einen bestimmten DNS-Server, etwa
// fritz.box an den Router.
type Weiter struct {
	Domain  string `json:"domain"`
	Adresse string `json:"adresse"`
}

// Antworten auf blockierte Anfragen.
const (
	AntwortNull     = "null"
	AntwortNXDomain = "nxdomain"
	AntwortRefused  = "refused"
)

// Web ist die Oberfläche samt Schnittstelle für die App.
type Web struct {
	Adresse string `json:"adresse"`
}

// Frei ist eine für alle freigegebene Domain. Ohne Bis gilt sie dauerhaft.
type Frei struct {
	Domain string    `json:"domain"`
	Bis    time.Time `json:"bis"`
}

type Aufl struct {
	Modus       string     `json:"modus"`
	WartezeitMS int        `json:"wartezeit_ms"`
	Anbieter    []Anbieter `json:"anbieter"`
	// ListenDNS ist die Adresse des Anbieters, der die Namen der Blocklisten
	// auflöst. Leer oder unbekannt heißt: Der Server fragt sich selbst.
	ListenDNS string `json:"listen_dns"`
	// NachTempo misst die Anbieter täglich und fragt den schnellsten zuerst.
	NachTempo bool `json:"nach_tempo"`
	// Schnell fragt bei ModusReserve gleichzeitig selbst und beim Anbieter. Der
	// sieht dann jeden neuen Namen, deshalb ist es ab Werk aus.
	Schnell bool `json:"schnell"`
}

// Wege, auf denen ein Anbieter verschlüsselt gefragt wird.
const (
	ProtTLS   = ""      // DNS over TLS
	ProtHTTPS = "https" // DNS over HTTPS
	ProtHTTP3 = "h3"    // DNS over HTTPS mit HTTP/3
	ProtQUIC  = "quic"  // DNS over QUIC
)

// PfadVorgabe ist der übliche Pfad bei DNS over HTTPS.
const PfadVorgabe = "/dns-query"

// Anbieter ist ein DNS-Anbieter, üblicherweise verschlüsselt.
type Anbieter struct {
	Name    string `json:"name"`
	Adresse string `json:"adresse"`
	TLSName string `json:"tls_name"`
	An      bool   `json:"an"`
	// Klartext fragt ohne Verschlüsselung, etwa beim eigenen Router.
	Klartext bool `json:"unverschluesselt,omitempty"`
	// Protokoll ist einer der Wege oben, Pfad gilt nur für HTTPS und HTTP/3 und
	// ist leer für den üblichen.
	Protokoll string `json:"protokoll,omitempty"`
	Pfad      string `json:"pfad,omitempty"`
}

func (a *Anbieter) pruefe(add func(string, ...any)) {
	if _, err := netip.ParseAddrPort(a.Adresse); err != nil {
		add("Anbieter %q: Adresse muss IP und Port enthalten, zum Beispiel 9.9.9.9:853", a.Name)
	}
	if !a.Klartext && Domain(a.TLSName) == "" {
		add("Anbieter %q: tls_name fehlt, ohne ihn ließe sich der Anbieter nicht prüfen", a.Name)
	}
	switch a.Protokoll {
	case ProtTLS, ProtHTTPS, ProtHTTP3, ProtQUIC:
	default:
		add("Anbieter %q: Das Protokoll %q gibt es nicht", a.Name, a.Protokoll)
	}
	if a.Klartext && a.Protokoll != ProtTLS {
		add("Anbieter %q: Ein Protokoll gibt es nur mit Verschlüsselung", a.Name)
	}
	if a.Pfad != "" {
		if u, err := url.Parse(a.Pfad); err != nil || a.Pfad[0] != '/' || strings.HasPrefix(a.Pfad, "//") || u.RawQuery != "" || u.Fragment != "" || len(a.Pfad) > 200 {
			add("Anbieter %q: Der Pfad muss mit / beginnen, zum Beispiel /dns-query", a.Name)
		}
		if a.Protokoll != ProtHTTPS && a.Protokoll != ProtHTTP3 {
			add("Anbieter %q: Einen Pfad gibt es nur bei HTTPS und HTTP/3", a.Name)
		}
	}
}

type Gruppe struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Netz struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Bereich string `json:"bereich"`
	VLAN    int    `json:"vlan,omitempty"`
	// Gruppe bekommen Geräte aus diesem Netz, die selbst keine haben.
	Gruppe string `json:"gruppe,omitempty"`
	DHCP   *DHCP  `json:"dhcp,omitempty"`
}

// DHCP verteilt in einem Netz Adressen.
type DHCP struct {
	An      bool   `json:"an"`
	Von     string `json:"von"`
	Bis     string `json:"bis"`
	Gateway string `json:"gateway"`
	Stunden int    `json:"stunden"`
}

// OhneGruppe als Gruppe eines Geräts verhindert die automatische Zuordnung.
const OhneGruppe = "-"

type Geraet struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Symbol string   `json:"symbol"`
	Gruppe string   `json:"gruppe"`
	IPs    []string `json:"ips"`
	MAC    string   `json:"mac,omitempty"`
	// MACs sind weitere Hardware-Adressen, etwa zufällige im WLAN.
	MACs     []string  `json:"macs,omitempty"`
	Gesperrt bool      `json:"gesperrt"`
	PauseBis time.Time `json:"pause_bis"`
}

type Liste struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Von      string   `json:"von"`
	Ausgabe  string   `json:"ausgabe"`
	Text     string   `json:"text"`
	Quelle   string   `json:"quelle"`
	Lizenz   string   `json:"lizenz"`
	Adressen []string `json:"adressen"`
	Fuer     []string `json:"fuer"`
	An       bool     `json:"an"`
}

// Regel blockiert oder erlaubt Kategorien und Dienste oder eine Domain. Fuer enthält
// "alle", "g:<Gruppe>", "n:<Netz>" oder "d:<Gerät>".
type Regel struct {
	ID         string   `json:"id"`
	Erlauben   bool     `json:"erlauben"`
	Kategorien []string `json:"kategorien,omitempty"`
	Dienste    []string `json:"dienste,omitempty"`
	Domain     string   `json:"domain,omitempty"`
	Fuer       []string `json:"fuer"`
	Von        string   `json:"von,omitempty"`
	Bis        string   `json:"bis,omitempty"`
	Tage       []int    `json:"tage,omitempty"` // 0 ist Montag, leer heißt jeden Tag
	An         bool     `json:"an"`
}

const hagezi = "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/"

// Vorgabe ist die Einstellung beim ersten Start.
func Vorgabe() *Einstellungen {
	return &Einstellungen{
		DNS: DNS{
			Adressen:     []string{":53"},
			Erlaubt:      []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "::1/128", "fc00::/7", "fe80::/10"},
			Blockantwort: AntwortNull, SperrTTL: 60, DNSSEC: true, AlteAntworten: true, SofortAntworten: true, Speicher: 256000,
			Namen: []Name{}, Weiter: []Weiter{}, SafeSearch: []string{}, YouTube: "aus", Heimschutz: true, Heimname: "home",
		},
		Web: Web{Adresse: ":8080"},
		Aufloesung: Aufl{Modus: ModusReserve, WartezeitMS: 2000, NachTempo: true, Anbieter: []Anbieter{
			{Name: "Quad9", Adresse: "9.9.9.9:853", TLSName: "dns.quad9.net", An: true},
			{Name: "Cloudflare", Adresse: "1.1.1.1:853", TLSName: "cloudflare-dns.com", An: true},
		}},
		Gruppen:         []Gruppe{{"kinder", "Kinder"}, {"smart", "Smart Home"}, {"arbeit", "Arbeit"}, {"gast", "Gäste"}},
		Netze:           []Netz{},
		Geraete:         []Geraet{},
		Listen:          standardListen(),
		Kategorien:      "https://raw.githubusercontent.com/AdguardTeam/HostlistsRegistry/main/assets/services.json",
		Regeln:          []Regel{},
		Frei:            []Frei{},
		KI:              KI{Art: KIAnthropic, Modell: "claude-opus-5-6", Anonym: true, Erklaeren: true, Fragen: true, Ohne: []string{}},
		Pflege:          Pflege{Modus: PflegeAus, JeTag: 10, Eintraege: []KIEintrag{}},
		Log:             Log{Umfang: LogVoll, Speichern: true, Tage: 7, Ohne: []string{}},
		Erkennung:       Erkennung{An: true, Gruppen: map[string]string{}},
		Kinder:          vorgabeKinder(),
		Stunde:          4,
		Betrug:          betrug.Vorgabe(),
		Waechter:        waechter.Vorgabe(),
		Meldungen:       meldungen.Vorgabe(),
		Sicherung:       sicherung.Vorgabe(),
		Unterwegs:       verschluesselt.Vorgabe(),
		Webfilter:       proxy.Vorgabe(),
		WebfilterListen: []string{"https://easylist.to/easylist/easylist.txt", "https://easylist.to/easylistgermany/easylistgermany.txt"},
	}
}

// Lade liest die Datei. Fehlt sie, legt Lade sie mit der Vorgabe an.
func Lade(pfad string) (*Einstellungen, error) {
	roh, err := os.ReadFile(pfad)
	if errors.Is(err, os.ErrNotExist) {
		e := Vorgabe()
		return e, Sichere(pfad, e)
	}
	if err != nil {
		return nil, err
	}
	e, err := Lies(roh)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", pfad, err)
	}
	return e, nil
}

// Lies prüft Einstellungen aus einer Datei oder Sicherung.
func Lies(roh []byte) (*Einstellungen, error) {
	e := new(Einstellungen)
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(roh, []byte("\xef\xbb\xbf"))))
	d.DisallowUnknownFields()
	// Felder, die in älteren Dateien fehlen, behalten ihre Vorgabe.
	v := Vorgabe()
	e.DNS, e.Web, e.KI, e.Log, e.Erkennung, e.Kinder, e.Stunde = v.DNS, v.Web, v.KI, v.Log, v.Erkennung, v.Kinder, v.Stunde
	e.Betrug, e.Waechter, e.Meldungen, e.Pflege = v.Betrug, v.Waechter, v.Meldungen, v.Pflege
	e.Sicherung, e.Unterwegs, e.Webfilter, e.WebfilterListen = v.Sicherung, v.Unterwegs, v.Webfilter, v.WebfilterListen
	e.Aufloesung.NachTempo = v.Aufloesung.NachTempo
	if err := d.Decode(e); err != nil {
		return nil, err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("nach den Einstellungen steht noch Text")
	}
	e.KI.Frueher = nil
	// Sonst griffe eine Sperre mit einem früheren Namen nicht mehr.
	e.BenenneKategorienUm()
	return e, e.Pruefe()
}

// Sichere schreibt erst eine Nebendatei, damit ein Absturz die alte Fassung
// nicht zerstört.
func Sichere(pfad string, e *Einstellungen) error {
	if err := e.Pruefe(); err != nil {
		return err
	}
	roh, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(pfad+".neu", append(roh, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(pfad+".neu", pfad)
}

// Domain bringt einen Namen in die einheitliche Form: klein, ohne Punkt am
// Ende und ohne "*." am Anfang. Ungültige Namen ergeben "".
func Domain(s string) string {
	s = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
	s = strings.TrimPrefix(s, "*.")
	if len(s) == 0 || len(s) > 253 || !strings.Contains(s, ".") {
		return ""
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return ""
	}
	for _, teil := range strings.Split(s, ".") {
		if len(teil) == 0 || len(teil) > 63 {
			return ""
		}
		for i := 0; i < len(teil); i++ {
			c := teil[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return ""
			}
		}
	}
	return s
}

// Minuten wandelt "21:30" in Minuten seit Mitternacht.
func Minuten(s string) (int, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("Uhrzeit %q ist ungültig, erwartet wird zum Beispiel 21:30", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// Pruefe meldet alle Fehler auf einmal.
func (e *Einstellungen) Pruefe() error {
	var f []error
	add := func(s string, a ...any) { f = append(f, fmt.Errorf(s, a...)) }

	if len(e.DNS.Adressen) == 0 {
		add("dns.adressen ist leer")
	}
	if len(e.DNS.Erlaubt) == 0 {
		add("dns.erlaubte_netze ist leer, damit dürfte niemand fragen")
	}
	for _, n := range e.DNS.Erlaubt {
		if _, err := netip.ParsePrefix(n); err != nil {
			add("erlaubtes Netz %q ist ungültig", n)
		}
	}
	e.DNS.pruefe(add)
	e.pruefeLog(add)
	an := 0
	for _, a := range e.Aufloesung.Anbieter {
		a.pruefe(add)
		if a.An {
			an++
		}
	}
	switch e.Aufloesung.Modus {
	case ModusSelbst, ModusReserve:
	case ModusAnbieter:
		if an == 0 {
			add("Modus %q braucht mindestens einen eingeschalteten Anbieter", ModusAnbieter)
		}
	default:
		add("Modus %q gibt es nicht", e.Aufloesung.Modus)
	}
	if w := e.Aufloesung.WartezeitMS; w < 200 || w > 8000 {
		add("wartezeit_ms muss zwischen 200 und 8000 liegen")
	}

	ziele := map[string]bool{"alle": true}
	id := func(art, v string) {
		if v == "" || ziele[art+":"+v] {
			add("Kennung %q fehlt oder kommt doppelt vor", art+":"+v)
		}
		ziele[art+":"+v] = true
	}
	for _, g := range e.Gruppen {
		id("g", g.ID)
	}
	for _, n := range e.Netze {
		id("n", n.ID)
		if _, err := netip.ParsePrefix(n.Bereich); err != nil {
			add("Netz %q: Bereich %q ist ungültig", n.Name, n.Bereich)
		}
		if n.VLAN < 0 || n.VLAN > 4094 {
			add("Netz %q: Die VLAN-Nummer muss zwischen 1 und 4094 liegen", n.Name)
		}
		if n.Gruppe != "" && !ziele["g:"+n.Gruppe] {
			add("Netz %q: Gruppe %q gibt es nicht", n.Name, n.Gruppe)
		}
		if err := n.pruefeDHCP(); err != nil {
			add("Netz %q: %w", n.Name, err)
		}
	}
	ips, macs := map[netip.Addr]string{}, map[string]string{}
	for _, g := range e.Geraete {
		id("d", g.ID)
		if g.Gruppe != "" && g.Gruppe != OhneGruppe && !ziele["g:"+g.Gruppe] {
			add("Gerät %q: Gruppe %q gibt es nicht", g.Name, g.Gruppe)
		}
		for _, m := range g.AlleMACs() {
			if MAC(m) != m {
				add("Gerät %q: MAC-Adresse %q ist ungültig, erwartet wird zum Beispiel aa:bb:cc:00:11:22", g.Name, m)
			}
			if alt, da := macs[m]; da {
				add("MAC-Adresse %s gehört zu %q und %q", m, alt, g.Name)
			}
			macs[m] = g.Name
		}
		if len(g.MACs) > 20 {
			add("Gerät %q: höchstens 20 weitere MAC-Adressen sind möglich", g.Name)
		}
		for _, s := range g.IPs {
			ip, err := netip.ParseAddr(s)
			if err != nil {
				add("Gerät %q: Adresse %q ist ungültig", g.Name, s)
				continue
			}
			ip = ip.Unmap()
			if alt, da := ips[ip]; da {
				add("Adresse %s gehört zu %q und %q", ip, alt, g.Name)
			}
			ips[ip] = g.Name
		}
	}
	fuer := func(was string, z []string) {
		for _, x := range z {
			if !ziele[x] {
				add("%s: Ziel %q gibt es nicht", was, x)
			}
		}
	}

	fuer("SafeSearch", e.DNS.SafeSearch)
	e.Kinder.pruefe(add, fuer)
	for _, d := range e.Log.Ohne {
		fuer("Protokoll", []string{"d:" + d})
	}
	if h := e.DNS.Heimname; h != "" && (LokalerName(h) != h || strings.HasPrefix(h, "*.")) {
		add("Die Endung %q für Gerätenamen ist ungültig, möglich ist zum Beispiel home", h)
	}
	for _, d := range slices.Concat(e.Waechter.Mit, e.Waechter.Ohne) {
		fuer("Wächter", []string{"d:" + d})
	}
	fuer("Meldungen", e.Meldungen.Ziele())
	for _, d := range e.Webfilter.Geraete {
		fuer("Webfilter", []string{"d:" + d})
	}
	for _, z := range e.Unterwegs.Zugaenge {
		fuer("Zugang "+z.Name, []string{"d:" + z.Geraet})
	}
	if len(e.WebfilterListen) > 10 {
		add("Webfilter: Höchstens 10 Listen sind möglich")
	}
	for _, a := range e.WebfilterListen {
		if !https(a) {
			add("Webfilter: Die Liste %q muss mit https:// beginnen", a)
		}
	}
	for _, err := range []error{e.Betrug.Pruefe(), e.Waechter.Pruefe(), e.Meldungen.Pruefe(), e.pruefeAusfall(), e.Sicherung.Pruefe(), e.Unterwegs.Pruefe(), e.Webfilter.Pruefe()} {
		if err != nil {
			f = append(f, err)
		}
	}
	for _, g := range e.Erkennung.Gruppen {
		fuer("Erkennung", []string{"g:" + g})
	}

	if len(e.Listen) > 32 {
		add("höchstens 32 Listen sind möglich")
	}
	lid := map[string]bool{}
	for _, l := range e.Listen {
		if l.ID == "" || lid[l.ID] {
			add("Liste %q: Kennung fehlt oder kommt doppelt vor", l.Name)
		}
		lid[l.ID] = true
		if len(l.Adressen) == 0 {
			add("Liste %q hat keine Adresse", l.Name)
		}
		for _, a := range l.Adressen {
			if !https(a) {
				add("Liste %q: %q muss mit https:// beginnen", l.Name, a)
			}
		}
		fuer("Liste "+l.Name, l.Fuer)
	}
	if e.Kategorien != "" && !https(e.Kategorien) {
		add("kategorien_adresse muss mit https:// beginnen")
	}

	rid := map[string]bool{}
	for _, r := range e.Regeln {
		if r.ID == "" || rid[r.ID] {
			add("Regel %q: Kennung fehlt oder kommt doppelt vor", r.ID)
		}
		rid[r.ID] = true
		if (len(r.Kategorien)+len(r.Dienste) == 0) == (r.Domain == "") {
			add("Regel %q braucht entweder Dienste und Kategorien oder eine Domain", r.ID)
		}
		if r.Domain != "" && Domain(r.Domain) == "" {
			add("Regel %q: Domain %q ist ungültig", r.ID, r.Domain)
		}
		if len(r.Fuer) == 0 {
			add("Regel %q gilt für niemanden", r.ID)
		}
		fuer("Regel "+r.ID, r.Fuer)
		if (r.Von == "") != (r.Bis == "") || r.Von != "" && r.Von == r.Bis {
			add("Regel %q braucht zwei verschiedene Uhrzeiten oder keine", r.ID)
		}
		for i, t := range r.Tage {
			if t < 0 || t > 6 || slices.Contains(r.Tage[:i], t) {
				add("Regel %q: Wochentage gehen von 0 (Montag) bis 6 (Sonntag), jeder nur einmal", r.ID)
			}
		}
		for _, z := range []string{r.Von, r.Bis} {
			if z != "" {
				if _, err := Minuten(z); err != nil {
					add("Regel %q: %w", r.ID, err)
				}
			}
		}
	}
	for _, d := range e.Frei {
		if Domain(d.Domain) == "" {
			add("freigegebene Domain %q ist ungültig", d.Domain)
		}
	}
	for _, o := range e.KI.Ohne {
		if !slices.Contains(KIDaten, o) {
			add("KI: Die Angabe %q gibt es nicht", o)
		}
	}
	e.Pflege.pruefe(add)
	if k := e.KI; k.Art != KIAnthropic && k.Art != KIOpenAI {
		add("KI-Art %q gibt es nicht", k.Art)
	} else if u, err := url.Parse(k.Adresse); k.Adresse != "" && (err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.User != nil) {
		add("Die Adresse der KI muss mit https:// oder http:// beginnen")
	} else if k.An && (k.Modell == "" || k.Art == KIOpenAI && k.Adresse == "") {
		add("Für die KI fehlt noch das Modell oder die Adresse")
	}
	return errors.Join(f...)
}

func (d *DNS) pruefe(add func(string, ...any)) {
	switch d.Blockantwort {
	case AntwortNull, AntwortNXDomain, AntwortRefused:
	default:
		add("Blockantwort %q gibt es nicht", d.Blockantwort)
	}
	if d.SperrTTL < 1 || d.SperrTTL > 86400 {
		add("Die Gültigkeit blockierter Antworten muss zwischen 1 und 86400 Sekunden liegen")
	}
	if d.MerkenMin < 0 || d.MerkenMin > 3600 || d.MerkenMax < 0 || d.MerkenMax > 604800 || d.MerkenMax > 0 && d.MerkenMax < max(d.MerkenMin, 30) {
		add("Antworten lassen sich mindestens 0 bis 3600 Sekunden und höchstens 30 Sekunden bis 7 Tage merken")
	}
	if d.Speicher < 1024 || d.Speicher > 2_000_000 {
		add("Der Zwischenspeicher muss zwischen 1024 und 2000000 Einträge fassen")
	}
	if d.Limit < 0 || d.Limit > 100_000 {
		add("Die Grenze je Gerät muss zwischen 0 und 100000 Anfragen liegen")
	}
	if d.YouTube != "aus" && d.YouTube != "mittel" && d.YouTube != "streng" {
		add("YouTube-Jugendschutz %q gibt es nicht", d.YouTube)
	}
	for _, n := range d.Namen {
		if LokalerName(n.Name) == "" {
			add("Eigener Name %q ist ungültig", n.Name)
		}
		if _, err := netip.ParseAddr(n.Ziel); err != nil && LokalerName(n.Ziel) == "" {
			add("Eigener Name %q: Das Ziel muss eine IP-Adresse oder eine Domain sein", n.Name)
		}
	}
	for _, w := range d.Weiter {
		if LokalerName(w.Domain) == "" {
			add("Weiterleitung: Domain %q ist ungültig", w.Domain)
		}
		if _, err := netip.ParseAddrPort(w.Adresse); err != nil {
			add("Weiterleitung %q: Die Adresse muss IP und Port enthalten, zum Beispiel 192.168.1.1:53", w.Domain)
		}
	}
}

func (e *Einstellungen) pruefeLog(add func(string, ...any)) {
	l := e.Log
	if l.Umfang != LogVoll && l.Umfang != LogOhneGeraet && l.Umfang != LogAus {
		add("Protokollumfang %q gibt es nicht", l.Umfang)
	}
	if l.Tage < 1 || l.Tage > 365 {
		add("Das Protokoll kann zwischen 1 und 365 Tage aufbewahrt werden")
	}
	if l.Syslog != "" {
		u, err := url.Parse(l.Syslog)
		if err != nil || u.Scheme != "udp" && u.Scheme != "tcp" || u.Hostname() == "" || u.Port() == "" {
			add("Syslog braucht eine Adresse wie udp://192.168.1.5:514")
		}
	}
	if n := e.Erkennung.Namensserver; n != "" {
		if _, err := netip.ParseAddrPort(n); err != nil {
			add("Der Namensserver braucht IP und Port, zum Beispiel 192.168.1.1:53")
		}
	}
	if e.Stunde < 0 || e.Stunde > 23 {
		add("Die Stunde für das Laden der Listen muss zwischen 0 und 23 liegen")
	}
}

// LokalerName ist wie Domain, lässt aber auch Namen ohne Punkt zu und behält
// "*." am Anfang.
func LokalerName(s string) string {
	s = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
	rest, stern := strings.CutPrefix(s, "*.")
	d := Domain(rest + ".x")
	if d == "" {
		return ""
	}
	if _, err := netip.ParseAddr(rest); err == nil {
		return ""
	}
	d = strings.TrimSuffix(d, ".x")
	if stern {
		return "*." + d
	}
	return d
}

// AlleMACs liefert alle Hardware-Adressen des Geräts.
func (g *Geraet) AlleMACs() []string {
	if g.MAC == "" {
		return g.MACs
	}
	return append([]string{g.MAC}, g.MACs...)
}

func (e *Einstellungen) pruefeAusfall() error {
	a := e.Ausfall
	if a.Port != 0 && (a.Port < 1024 || a.Port > 65535) {
		return errors.New("Gemeinsame Adresse: Der Port muss zwischen 1024 und 65535 liegen")
	}
	if a.Adresse.IsValid() && !a.Adresse.Is4() || a.Adresse6.IsValid() && (!a.Adresse6.Is6() || a.Adresse6.Is4In6()) {
		return errors.New("Gemeinsame Adresse: Erwartet wird eine IPv4-Adresse und wahlweise dazu eine IPv6-Adresse")
	}
	if a.An && (a.Partner == "" || !a.Adresse.IsValid()) {
		return errors.New("Gemeinsame Adresse: Es fehlt noch die Adresse oder der gekoppelte Server")
	}
	return nil
}

// MAC bringt eine Hardware-Adresse in die einheitliche Form, sonst "".
func MAC(s string) string {
	m, err := net.ParseMAC(strings.TrimSpace(s))
	if err != nil || len(m) != 6 || m[0]&1 != 0 {
		return ""
	}
	return m.String()
}

func (n *Netz) pruefeDHCP() error {
	d := n.DHCP
	if d == nil {
		return nil
	}
	p, err := netip.ParsePrefix(n.Bereich)
	if err != nil || !p.Addr().Is4() || p.Bits() < 16 || p.Bits() > 29 {
		return errors.New("DHCP geht nur in IPv4-Netzen zwischen /16 und /29")
	}
	p = p.Masked()
	von, f1 := netip.ParseAddr(d.Von)
	bis, f2 := netip.ParseAddr(d.Bis)
	if f1 != nil || f2 != nil || !p.Contains(von) || !p.Contains(bis) || bis.Less(von) {
		return fmt.Errorf("Die erste und letzte Adresse müssen in %s liegen und aufsteigen", p)
	}
	if von == p.Addr() || !p.Contains(bis.Next()) {
		return errors.New("Die erste und die letzte Adresse eines Netzes dürfen nicht vergeben werden")
	}
	if d.Gateway != "" {
		if g, err := netip.ParseAddr(d.Gateway); err != nil || !p.Contains(g) {
			return fmt.Errorf("Die Adresse des Routers muss in %s liegen", p)
		}
	}
	if d.Stunden < 1 || d.Stunden > 720 {
		return errors.New("Die Dauer muss zwischen 1 und 720 Stunden liegen")
	}
	return nil
}

func https(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != ""
}
