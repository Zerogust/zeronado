// Package proxy ist der wahlweise Webfilter: ein HTTP-Proxy, den man im Gerät
// einträgt. HTTPS reicht er unverändert durch und öffnet es nur für
// ausdrücklich gewählte Geräte und Domains. Einbau und Grenzen stehen in
// LIESMICH.md.
package proxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Fehler ist für die Anzeige gedacht.
type Fehler string

func (f Fehler) Error() string { return string(f) }

// Welche Domains geöffnet werden.
const (
	AuswahlListe = "liste" // nur die genannten
	AuswahlAlle  = "alle"  // alle außer den Ausnahmen
)

// Einstellungen des Webfilters. Er ist ohne Zutun aus.
type Einstellungen struct {
	An      bool   `json:"an"`
	Adresse string `json:"adresse"`
	// Server ist Name oder Adresse, unter der die Geräte den Proxy erreichen,
	// für die PAC-Datei. Leer heißt: so, wie die PAC-Datei abgerufen wurde.
	Server string `json:"server"`
	// HTTPS öffnet Verbindungen gewählter Geräte zu gewählten Domains.
	HTTPS     bool     `json:"https"`
	Geraete   []string `json:"geraete"` // Kennungen aus Dienst.Geraet, sonst IP-Adressen
	Auswahl   string   `json:"auswahl"`
	Domains   []string `json:"domains"`
	Ausnahmen []string `json:"ausnahmen"`
	// Ports sind neben 443 für CONNECT erlaubt.
	Ports []int `json:"ports"`
	// InterneZiele erlaubt Ziele im eigenen Netz. Der Server selbst bleibt zu.
	InterneZiele    bool `json:"interne_ziele"`
	MaxVerbindungen int  `json:"max_verbindungen"`
}

// Vorgabe ist die Einstellung beim ersten Start.
func Vorgabe() Einstellungen {
	return Einstellungen{Adresse: ":8118", Auswahl: AuswahlListe, Geraete: []string{}, Domains: []string{}, Ausnahmen: []string{}, Ports: []int{}, MaxVerbindungen: 1000}
}

// Pruefe prüft die Angaben und bringt Domains in die einheitliche Form.
func (e *Einstellungen) Pruefe() error {
	if _, p, err := net.SplitHostPort(e.Adresse); err != nil {
		return Fehler("Die Adresse des Webfilters ist ungültig, erwartet wird zum Beispiel :8118.")
	} else if n, err := strconv.Atoi(p); err != nil || n < 0 || n > 65535 {
		return Fehler("Der Port des Webfilters ist ungültig.")
	}
	if e.Server != "" {
		if _, _, ok := teile(e.Server, "1"); !ok {
			return Fehler("Der Servername für die PAC-Datei ist ungültig.")
		}
	}
	if e.Auswahl != AuswahlListe && e.Auswahl != AuswahlAlle {
		return Fehler("Die Auswahl der Domains muss liste oder alle sein.")
	}
	for _, l := range []*[]string{&e.Domains, &e.Ausnahmen} {
		neu := make([]string, 0, len(*l))
		for _, s := range *l {
			h, _, ok := teile(strings.TrimPrefix(strings.TrimSpace(s), "*."), "1")
			if !ok || !strings.Contains(h, ".") || istIP(h) {
				return Fehler(fmt.Sprintf("%q ist keine gültige Domain.", s))
			}
			neu = append(neu, h)
		}
		*l = neu
	}
	for _, p := range e.Ports {
		if p < 1 || p > 65535 {
			return Fehler("Ein zusätzlicher Port ist ungültig.")
		}
	}
	if e.MaxVerbindungen < 10 || e.MaxVerbindungen > 20000 {
		return Fehler("Erlaubt sind 10 bis 20000 Verbindungen.")
	}
	return nil
}

func (e Einstellungen) kopie() *Einstellungen {
	e.Geraete, e.Domains, e.Ausnahmen, e.Ports = slices.Clone(e.Geraete), slices.Clone(e.Domains), slices.Clone(e.Ausnahmen), slices.Clone(e.Ports)
	return &e
}

// Entscheidungen im Protokoll.
const (
	Erlaubt       = "erlaubt"
	Blockiert     = "blockiert"
	Durchgereicht = "durchgereicht" // HTTPS, ungeöffnet
	Abgelehnt     = "abgelehnt"     // Ziel oder Port nicht erlaubt
	Gescheitert   = "fehler"
)

// Eintrag ist alles, was über eine Anfrage festgehalten werden darf. Der Pfad
// steht ohne Abfrageteil da und fehlt bei ungeöffnetem HTTPS.
type Eintrag struct {
	Zeit         time.Time  `json:"zeit"`
	Geraet       netip.Addr `json:"geraet"`
	Methode      string     `json:"methode"`
	Host         string     `json:"host"`
	Pfad         string     `json:"pfad"`
	Entscheidung string     `json:"entscheidung"`
}

// Zaehler zählen seit dem Start.
type Zaehler struct {
	Anfragen         uint64 `json:"anfragen"`
	Durchgereicht    uint64 `json:"durchgereicht"`
	Geoeffnet        uint64 `json:"geoeffnet"`
	Blockiert        uint64 `json:"blockiert"`
	Abgelehnt        uint64 `json:"abgelehnt"`
	Fehler           uint64 `json:"fehler"`
	ZertifikatFalsch uint64 `json:"zertifikat_falsch"`
}

// Stand ist für die Anzeige.
type Stand struct {
	Laeuft bool   `json:"laeuft"`
	Fehler string `json:"fehler"`
	Port   int    `json:"port"`
	// Oeffnet heißt: HTTPS wird für gewählte Geräte und Domains geprüft.
	Oeffnet       bool      `json:"oeffnet"`
	Fingerabdruck string    `json:"fingerabdruck"` // SHA-256 des eigenen Zertifikats
	Ablauf        time.Time `json:"ablauf,omitzero"`
	Verbindungen  int       `json:"verbindungen"`
	Regeln        int       `json:"regeln"`
	Zaehler       Zaehler   `json:"zaehler"`
}

// Dienst ist der Webfilter. Die Rückrufe werden vor Laufe gesetzt und dürfen
// alle fehlen. Sie laufen gleichzeitig aus mehreren Anfragen.
type Dienst struct {
	// Erlaubt nennt, wer den Proxy benutzen darf. Ohne Angabe: private Netze.
	Erlaubt func(ip netip.Addr) bool
	// Geraet liefert die Kennung des Geräts, passend zu Einstellungen.Geraete.
	Geraet func(ip netip.Addr) string
	// Ausnahme meldet Domains, die nie geöffnet werden, etwa aus Kategorien.
	Ausnahme func(domain string) bool
	// Pruefe entscheidet über eine Adresse. Bei ungeöffnetem HTTPS ist nur der
	// Name bekannt, der Pfad ist dann "/". Die Adresse kann Persönliches
	// enthalten und gehört nicht ins Protokoll.
	Pruefe func(ip netip.Addr, u *url.URL) (blockiert bool, grund, code string)
	// Sperrseite liefert den HTML-Text für blockierte Seiten.
	Sperrseite func(Sperre) []byte
	// Protokoll bekommt jede Entscheidung. Der Proxy selbst merkt sich nichts.
	Protokoll func(Eintrag)
	// Aufloesen schlägt Namen für das Gerät ip nach. Ohne Angabe fragt der
	// Proxy das System.
	Aufloesen func(ctx context.Context, ip netip.Addr, name string) ([]netip.Addr, error)

	stelle    *stelle
	regeln    atomic.Pointer[Regelwerk]
	e         atomic.Pointer[Einstellungen]
	geaendert chan struct{}
	verbinder func(ctx context.Context, netz, adresse string) (net.Conn, error)
	transport *http.Transport
	rueck     *httputil.ReverseProxy
	eigene    eigeneAdressen

	anfragen, durch, geoeffnet, blockiert, abgelehnt, fehlerZahl, zertFalsch atomic.Uint64

	mu           sync.Mutex
	offen        map[*leitung]struct{}
	jeGeraet     map[netip.Addr]int
	port         int
	fehler       string
	stelleFehler string
	innen        *innenLauscher
}

// Oeffne bereitet den Webfilter vor. Der Ordner nimmt den Schlüssel der
// eigenen Zertifizierungsstelle auf.
func Oeffne(ordner string, e Einstellungen) (*Dienst, error) {
	if err := e.Pruefe(); err != nil {
		return nil, err
	}
	d := &Dienst{
		stelle:    &stelle{datei: filepath.Join(ordner, "proxy-stelle.pem"), jetzt: time.Now},
		geaendert: make(chan struct{}, 1),
		offen:     map[*leitung]struct{}{}, jeGeraet: map[netip.Addr]int{},
		verbinder: (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
	}
	d.baueWeg()
	// Eine kaputte Schlüsseldatei soll den übrigen Server nicht aufhalten. Sie
	// steht im Stand, HTTPS bleibt so lange ungeöffnet.
	if err := d.stelle.lade(); err != nil && !errors.Is(err, os.ErrNotExist) {
		d.stelleFehler = "Das eigene Zertifikat ist nicht lesbar: " + err.Error()
	} else if err := d.bereite(&e); err != nil {
		d.stelleFehler = err.Error()
	}
	d.e.Store(e.kopie())
	return d, nil
}

// bereite legt die Zertifizierungsstelle an, wenn sie zum ersten Mal nötig ist.
func (d *Dienst) bereite(e *Einstellungen) error {
	if !e.An || !e.HTTPS || d.stelle.da() {
		return nil
	}
	if _, err := os.Stat(d.stelle.datei); err == nil {
		return Fehler("Das eigene Zertifikat ist nicht lesbar. Erneuere es, um HTTPS zu prüfen.")
	}
	return d.stelle.erneuere()
}

// Setze übernimmt neue Einstellungen im laufenden Betrieb.
func (d *Dienst) Setze(e Einstellungen) error {
	n := e.kopie()
	if err := n.Pruefe(); err != nil {
		return err
	}
	if err := d.bereite(n); err != nil {
		return err
	}
	d.e.Store(n)
	d.transport.CloseIdleConnections()
	d.trenneGeoeffnete(false)
	select {
	case d.geaendert <- struct{}{}:
	default:
	}
	return nil
}

// trenneGeoeffnete beendet geöffnete Verbindungen, die es nicht mehr sein
// dürfen, oder alle.
func (d *Dienst) trenneGeoeffnete(alle bool) {
	d.mu.Lock()
	var geoeffnet []*leitung
	for l := range d.offen {
		if l.host != "" {
			geoeffnet = append(geoeffnet, l)
		}
	}
	d.mu.Unlock()
	// Ohne Sperre, denn oeffnet fragt fremde Rückrufe.
	for _, l := range geoeffnet {
		if alle || !d.oeffnet(l.ip, l.host, l.port) {
			_ = l.Close()
		}
	}
}

// SetzeRegeln tauscht die URL-Regeln aus, nil entfernt sie.
func (d *Dienst) SetzeRegeln(r *Regelwerk) { d.regeln.Store(r) }

// ZertifikatPEM liefert das öffentliche Zertifikat, nil ohne eigene Stelle.
func (d *Dienst) ZertifikatPEM() []byte { return d.stelle.pem() }

// ZertifikatDER liefert dasselbe in der Form, die Android und Windows mögen.
func (d *Dienst) ZertifikatDER() []byte { return d.stelle.der() }

// ErneuereStelle legt Schlüssel und Zertifikat neu an. Alle Geräte brauchen
// danach das neue Zertifikat.
func (d *Dienst) ErneuereStelle() error {
	if err := d.stelle.erneuere(); err != nil {
		return err
	}
	d.mu.Lock()
	d.stelleFehler = ""
	d.mu.Unlock()
	d.trenneGeoeffnete(true)
	return nil
}

// Zustand beschreibt den Betrieb.
func (d *Dienst) Zustand() Stand {
	e := d.e.Load()
	s := Stand{Zaehler: Zaehler{d.anfragen.Load(), d.durch.Load(), d.geoeffnet.Load(), d.blockiert.Load(), d.abgelehnt.Load(), d.fehlerZahl.Load(), d.zertFalsch.Load()}}
	s.Fingerabdruck, s.Ablauf = d.stelle.auskunft()
	if r := d.regeln.Load(); r != nil {
		s.Regeln = r.Zahl()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	s.Laeuft, s.Port, s.Verbindungen = d.port != 0, d.port, len(d.offen)
	s.Oeffnet = s.Laeuft && e.HTTPS && d.stelle.gueltig()
	s.Fehler = d.fehler
	if s.Fehler == "" && e.An && e.HTTPS {
		s.Fehler = d.stelleFehler
		if s.Fehler == "" && !d.stelle.gueltig() {
			s.Fehler = "Das eigene Zertifikat ist abgelaufen. HTTPS wird bis zum Erneuern nicht geprüft."
		}
	}
	return s
}

// Laufe passt den Betrieb an die Einstellungen an, bis ctx endet.
func (d *Dienst) Laufe(ctx context.Context) {
	var (
		stopp   func()
		adresse string
		tot     chan struct{}
	)
	halte := func() {
		if stopp != nil {
			stopp()
			stopp, tot = nil, nil
			log.Print("Webfilter beendet")
		}
	}
	defer halte()
	for {
		e, fehler := d.e.Load(), ""
		var nochmal <-chan time.Time
		if stopp != nil && (!e.An || e.Adresse != adresse) {
			halte()
		}
		if e.An && stopp == nil {
			l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", e.Adresse)
			if err != nil {
				fehler = fmt.Sprintf("Der Webfilter startet auf %s nicht: %v", e.Adresse, err)
				nochmal = time.After(5 * time.Second)
			} else {
				tot = make(chan struct{})
				stopp, adresse = d.starte(l, tot), e.Adresse
				log.Printf("Webfilter läuft auf %s", l.Addr())
			}
		}
		d.mu.Lock()
		if fehler != "" && fehler != d.fehler {
			log.Print(fehler)
		}
		d.fehler = fehler
		d.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-d.geaendert:
		case <-nochmal:
		case <-tot:
			halte()
		}
	}
}

// starte bedient die Lauscher. tot schließt sich, wenn der Server von selbst
// endet.
func (d *Dienst) starte(l net.Listener, tot chan struct{}) (stopp func()) {
	innen := &innenLauscher{neu: make(chan net.Conn), zu: make(chan struct{}), adresse: l.Addr()}
	d.mu.Lock()
	d.innen, d.port = innen, l.Addr().(*net.TCPAddr).Port
	d.mu.Unlock()
	stumm := log.New(nurAbstuerze{}, "", 0)
	aussen := d.aussenServer(stumm)
	inServer := d.innenServer(stumm)
	var fertig sync.WaitGroup
	fertig.Go(func() { _ = aussen.Serve(&grenze{Listener: l, d: d}); close(tot) })
	fertig.Go(func() { _ = inServer.Serve(innen) })
	return func() {
		_ = aussen.Close()
		_ = innen.Close()
		_ = inServer.Close()
		// Übernommene Verbindungen kennen die Server nicht mehr.
		d.mu.Lock()
		alle := make([]*leitung, 0, len(d.offen))
		for x := range d.offen {
			alle = append(alle, x)
		}
		d.port, d.innen = 0, nil
		d.mu.Unlock()
		for _, x := range alle {
			_ = x.Close()
		}
		d.transport.CloseIdleConnections()
		fertig.Wait()
	}
}

// nurAbstuerze hält Gerätenamen und Domains aus dem Serverprotokoll heraus.
type nurAbstuerze struct{}

func (nurAbstuerze) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "panic") {
		log.Printf("Webfilter: %s", p)
	}
	return len(p), nil
}

// grenze lässt nur erlaubte Geräte und nicht zu viele Verbindungen zu.
type grenze struct {
	net.Listener
	d *Dienst
}

func (g *grenze) Accept() (net.Conn, error) {
	for {
		c, err := g.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if l := g.d.nimm(c); l != nil {
			return l, nil
		}
		_ = c.Close()
	}
}

func (d *Dienst) nimm(c net.Conn) *leitung {
	a, err := netip.ParseAddrPort(c.RemoteAddr().String())
	if err != nil {
		return nil
	}
	ip := a.Addr().Unmap().WithZone("")
	if !d.erlaubt(ip) {
		d.abgelehnt.Add(1)
		return nil
	}
	hoechstens := d.e.Load().MaxVerbindungen
	d.mu.Lock()
	defer d.mu.Unlock()
	// Ein einzelnes Gerät soll nicht alle Plätze belegen.
	if len(d.offen) >= hoechstens || d.jeGeraet[ip] >= max(10, hoechstens/4) {
		return nil
	}
	l := &leitung{Conn: c, d: d, ip: ip}
	d.offen[l] = struct{}{}
	d.jeGeraet[ip]++
	return l
}

func (d *Dienst) erlaubt(ip netip.Addr) bool {
	if d.Erlaubt != nil {
		return d.Erlaubt(ip)
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

// leitung ist eine Verbindung vom Gerät.
type leitung struct {
	net.Conn
	d  *Dienst
	ip netip.Addr
	// rest enthält, was nach CONNECT schon mitgelesen wurde.
	rest *vorab
	// host und port sind nur bei geöffnetem HTTPS gesetzt, einmal und unter d.mu.
	host, port string
	zu         sync.Once
}

type vorab struct{ daten []byte }

func (l *leitung) Read(p []byte) (int, error) {
	if l.rest != nil && len(l.rest.daten) > 0 {
		n := copy(p, l.rest.daten)
		l.rest.daten = l.rest.daten[n:]
		return n, nil
	}
	return l.Conn.Read(p)
}

// CloseWrite meldet dem Gerät das Ende, ohne die Gegenrichtung zu beenden.
func (l *leitung) CloseWrite() error { return endeSchreiben(l.Conn) }

func (l *leitung) Close() error {
	l.zu.Do(func() {
		l.d.mu.Lock()
		defer l.d.mu.Unlock()
		delete(l.d.offen, l)
		if l.d.jeGeraet[l.ip]--; l.d.jeGeraet[l.ip] <= 0 {
			delete(l.d.jeGeraet, l.ip)
		}
	})
	return l.Conn.Close()
}

// innenLauscher reicht geöffnete Verbindungen an den inneren Server weiter.
type innenLauscher struct {
	neu     chan net.Conn
	zu      chan struct{}
	einmal  sync.Once
	adresse net.Addr
}

func (i *innenLauscher) Accept() (net.Conn, error) {
	select {
	case c := <-i.neu:
		return c, nil
	case <-i.zu:
		return nil, net.ErrClosed
	}
}

func (i *innenLauscher) Close() error   { i.einmal.Do(func() { close(i.zu) }); return nil }
func (i *innenLauscher) Addr() net.Addr { return i.adresse }

func (i *innenLauscher) gib(c net.Conn) {
	select {
	case i.neu <- c:
	case <-i.zu:
		_ = c.Close()
	}
}

func endeSchreiben(c io.Closer) error {
	if h, ok := c.(interface{ CloseWrite() error }); ok {
		return h.CloseWrite()
	}
	return c.Close()
}
