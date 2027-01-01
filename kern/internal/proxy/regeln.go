package proxy

import (
	"bufio"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// typen sagt, wofür eine Datei gebraucht wird.
type typen uint16

const (
	tDokument typen = 1 << iota
	tRahmen
	tSkript
	tBild
	tStil
	tSchrift
	tMedien
	tObjekt
	tAbruf
	tWebSocket
	tPing
	tAndere
	tAlle = 1<<iota - 1
)

var typNamen = map[string]typen{
	"document": tDokument, "doc": tDokument, "subdocument": tRahmen, "frame": tRahmen, "script": tSkript, "image": tBild,
	"stylesheet": tStil, "css": tStil, "font": tSchrift, "media": tMedien, "object": tObjekt, "xmlhttprequest": tAbruf,
	"xhr": tAbruf, "websocket": tWebSocket, "ping": tPing, "beacon": tPing, "other": tAndere,
}

// ohneWirkung sind Angaben, die nur in einer Browser-Erweiterung etwas tun.
// Stehen sie allein, fällt die Regel weg, sonst zählt der Rest.
var ohneWirkung = map[string]bool{
	"popup": true, "popunder": true, "elemhide": true, "ehide": true, "generichide": true, "ghide": true, "specifichide": true, "shide": true,
	"jsinject": true, "content": true, "extension": true, "urlblock": true, "genericblock": true, "stealth": true, "inline-script": true, "inline-font": true,
}

type urlregel struct {
	text   string
	muster string // ohne Anker, klein außer bei match-case
	// domains: true gilt dort, false gilt dort nicht.
	domains map[string]bool
	nurDort bool // mindestens eine Domain mit true
	typen   typen
	fremd   int8 // 1 nur fremde, -1 nur eigene Seiten
	domain  bool // ||
	anfang  bool // |
	ende    bool // |
	// ganz ist die schlichte Form ||name^. Sie trifft auch die Seite selbst.
	ganz     bool
	genau    bool
	ausnahme bool
	wichtig  bool
}

// Regelwerk enthält URL-Regeln in AdGuard-/EasyList-Schreibweise. Nach dem
// Einlesen wird es nicht mehr verändert und darf überall zugleich genutzt werden.
type Regelwerk struct {
	regeln      []urlregel
	knoten      []knoten
	hosts       map[string]kopf // ||name mit klarem Ende
	marken      map[string]kopf // Wort aus dem Muster
	seiten      map[string]kopf // domain= bei Mustern ohne brauchbares Wort
	rest        []int32
	uebergangen int
}

type kopf struct{ erster, zahl int32 }
type knoten struct{ regel, naechster int32 }

func NeuesRegelwerk() *Regelwerk {
	return &Regelwerk{hosts: map[string]kopf{}, marken: map[string]kopf{}, seiten: map[string]kopf{}}
}

// Zahl der benutzten Regeln.
func (w *Regelwerk) Zahl() int { return len(w.regeln) }

// Uebergangen zählt Zeilen, die der Proxy nicht umsetzt, etwa Regeln zum
// Ausblenden von Seitenteilen.
func (w *Regelwerk) Uebergangen() int { return w.uebergangen }

// Lies fügt eine Liste hinzu. Mehrere Listen gehören in dasselbe Regelwerk,
// damit Ausnahmen übergreifend gelten.
func (w *Regelwerk) Lies(r io.Reader) error {
	s := bufio.NewScanner(r)
	s.Buffer(nil, 1<<20)
	for s.Scan() {
		z := strings.TrimSpace(s.Text())
		if z == "" || z[0] == '!' || z[0] == '[' {
			continue
		}
		if !w.fuege(z) {
			w.uebergangen++
		}
	}
	return s.Err()
}

func (w *Regelwerk) fuege(z string) bool {
	if z[0] == '#' || strings.ContainsAny(z, " \t") || strings.Contains(z, "##") || strings.Contains(z, "#@") || strings.Contains(z, "#?#") || strings.Contains(z, "#$") || strings.Contains(z, "#%#") || strings.Contains(z, "$$") || strings.Contains(z, "$@$") {
		return false
	}
	r := urlregel{text: z}
	m := z
	m, r.ausnahme = strings.CutPrefix(m, "@@")
	if i := strings.LastIndexByte(m, '$'); i >= 0 {
		if !r.optionen(m[i+1:]) {
			return false
		}
		m = m[:i]
	}
	if len(m) > 1 && m[0] == '/' && m[len(m)-1] == '/' {
		return false // regulärer Ausdruck
	}
	if m, r.domain = strings.CutPrefix(m, "||"); !r.domain {
		m, r.anfang = strings.CutPrefix(m, "|")
	}
	m, r.ende = strings.CutSuffix(m, "|")
	if s := strings.TrimRight(m, "*"); s != m {
		m, r.ende = s, false
	}
	if s := strings.TrimLeft(m, "*"); s != m {
		m, r.anfang, r.domain = s, false, false
	}
	klein := strings.ToLower(m)
	if !r.genau {
		m = klein
	}
	r.muster = m
	n := int32(len(w.regeln))

	// Ein vollständiger Name am Anfang ist der beste Schlüssel.
	if r.domain {
		if i := strings.IndexAny(klein, "^/:?*"); i > 0 && klein[i] != '*' && klein[i-1] != '.' {
			r.ganz = klein[i:] == "^" && !r.ende && r.typen == 0
			w.regeln = append(w.regeln, r)
			w.haenge(w.hosts, klein[:i], n)
			return true
		}
	}
	beste, zahl := "", int32(0)
	woerter(klein, func(ab, bis int) {
		vorn := ab > 0 && klein[ab-1] != '*' || ab == 0 && (r.anfang || r.domain)
		hinten := bis < len(klein) && klein[bis] != '*' || bis == len(klein) && r.ende
		t := klein[ab:bis]
		if !vorn || !hinten || len(t) < 2 || t == "http" || t == "https" || t == "www" || t == "com" {
			return
		}
		if k := w.marken[t].zahl; beste == "" || k < zahl || k == zahl && len(t) > len(beste) {
			beste, zahl = t, k
		}
	})
	switch {
	case beste != "":
		w.haenge(w.marken, beste, n)
	case r.nurDort:
		for d, gilt := range r.domains {
			if gilt {
				w.haenge(w.seiten, d, n)
			}
		}
	case len(m) < 3:
		return false // träfe fast alles
	default:
		w.rest = append(w.rest, n)
	}
	w.regeln = append(w.regeln, r)
	return true
}

func (w *Regelwerk) haenge(m map[string]kopf, wort string, regel int32) {
	k, da := m[wort]
	if !da {
		k.erster = -1
	}
	w.knoten = append(w.knoten, knoten{regel, k.erster})
	m[wort] = kopf{int32(len(w.knoten) - 1), k.zahl + 1}
}

func (r *urlregel) optionen(s string) bool {
	allein := false
	for o := range strings.SplitSeq(s, ",") {
		name, wert, _ := strings.Cut(o, "=")
		name, nicht := strings.CutPrefix(name, "~")
		t := typNamen[name]
		switch {
		case t != 0 && nicht:
			if r.typen == 0 {
				r.typen = tAlle &^ tDokument
			}
			r.typen &^= t
		case t != 0:
			r.typen |= t
		case ohneWirkung[name]:
			allein = true
		case name == "all":
			r.typen = tAlle
		case name == "third-party" || name == "3p":
			r.fremd = 1
			if nicht {
				r.fremd = -1
			}
		case name == "first-party" || name == "1p":
			r.fremd = -1
			if nicht {
				r.fremd = 1
			}
		case name == "match-case" && !nicht:
			r.genau = true
		case name == "important" && !nicht:
			r.wichtig = true
		case (name == "domain" || name == "from") && wert != "" && !nicht:
			r.domains = map[string]bool{}
			for d := range strings.SplitSeq(strings.ToLower(wert), "|") {
				d, ohne := strings.CutPrefix(d, "~")
				if d == "" || strings.ContainsAny(d, "/\\") {
					return false
				}
				r.domains[d] = !ohne
				r.nurDort = r.nurDort || !ohne
			}
		case name == "redirect" || name == "rewrite" || name == "empty" || name == "mp4":
			// Statt eines Ersatzes kommt die leere Antwort.
		default:
			return false
		}
	}
	return !allein || r.typen != 0
}

// woerter ruft f für jede Folge aus Buchstaben und Ziffern auf.
func woerter(s string, f func(ab, bis int)) {
	ab := -1
	for i := range len(s) {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			if ab < 0 {
				ab = i
			}
		} else if ab >= 0 {
			f(ab, i)
			ab = -1
		}
	}
	if ab >= 0 {
		f(ab, len(s))
	}
}

// anfrage ist eine Adresse samt Umfeld, vorbereitet für den Vergleich.
type anfrage struct {
	url, klein string
	host       string
	hostAb     int
	typ        typen
	fremd      int8     // 0 heißt unbekannt
	seite      []string // Name der Seite, die lädt, vom genauen zum allgemeinen
	seitenURL  string
}

func neueAnfrage(u *url.URL, typ typen, seite string) *anfrage {
	a := &anfrage{host: u.Hostname(), typ: typ, hostAb: len(u.Scheme) + 3}
	pfad := u.EscapedPath()
	if pfad == "" {
		pfad = "/"
	}
	a.url = u.Scheme + "://" + u.Host + pfad
	if u.RawQuery != "" {
		a.url += "?" + u.RawQuery
	}
	a.url = a.url[:min(len(a.url), 8192)]
	a.klein = strings.ToLower(a.url)
	if seite != "" {
		a.seitenURL = "https://" + seite + "/"
		a.fremd = 1
		if seite == a.host || stamm(seite) == stamm(a.host) {
			a.fremd = -1
		}
		namen(seite, func(ab int) { a.seite = append(a.seite, seite[ab:]) })
		// domain=google.* meint jede Endung.
		if e, _ := publicsuffix.PublicSuffix(seite); len(e) < len(seite) {
			ohne := strings.TrimSuffix(seite, e) + "*"
			namen(ohne, func(ab int) {
				if ohne[ab:] != "*" {
					a.seite = append(a.seite, ohne[ab:])
				}
			})
		}
	}
	return a
}

func stamm(host string) string {
	if istIP(host) {
		return host
	}
	if s, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return s
	}
	return host
}

// namen ruft f mit dem Anfang des Namens und jeder übergeordneten Domain auf.
func namen(host string, f func(ab int)) {
	for ab := 0; ; {
		f(ab)
		i := strings.IndexByte(host[ab:], '.')
		if i < 0 {
			return
		}
		ab += i + 1
	}
}

// pruefe liefert die Regel, die blockiert, sonst "". Vorrang haben
// $important, dann Ausnahmen.
func (w *Regelwerk) pruefe(a *anfrage) string {
	var block, wichtig, frei *urlregel
	immerFrei := false
	w.kandidaten(a, func(r *urlregel) {
		// Was schon entschieden ist, muss nicht verglichen werden.
		if r.ausnahme && frei != nil && !r.wichtig || !r.ausnahme && block != nil && !r.wichtig || !r.trifft(a) {
			return
		}
		switch {
		case r.ausnahme:
			frei, immerFrei = r, immerFrei || r.wichtig
		case r.wichtig:
			wichtig = r
		default:
			block = r
		}
	})
	if immerFrei || wichtig == nil && (block == nil || frei != nil) {
		return ""
	}
	if wichtig != nil {
		return wichtig.text
	}
	if w.seiteFrei(a) {
		return ""
	}
	return block.text
}

// seiteFrei: @@||name^$document hebt alles auf, was diese Seite lädt.
func (w *Regelwerk) seiteFrei(a *anfrage) bool {
	if a.seitenURL == "" {
		return false
	}
	u, err := url.Parse(a.seitenURL)
	if err != nil {
		return false
	}
	frei := false
	s := neueAnfrage(u, tDokument, u.Hostname())
	w.kandidaten(s, func(r *urlregel) { frei = frei || r.ausnahme && r.typen&tDokument != 0 && r.trifft(s) })
	return frei
}

func (w *Regelwerk) kandidaten(a *anfrage, f func(*urlregel)) {
	kette := func(m map[string]kopf, wort string) {
		if k, da := m[wort]; da {
			for i := k.erster; i >= 0; i = w.knoten[i].naechster {
				f(&w.regeln[w.knoten[i].regel])
			}
		}
	}
	namen(a.host, func(ab int) { kette(w.hosts, a.host[ab:]) })
	woerter(a.klein, func(ab, bis int) { kette(w.marken, a.klein[ab:bis]) })
	for _, s := range a.seite {
		kette(w.seiten, s)
	}
	for _, i := range w.rest {
		f(&w.regeln[i])
	}
}

func (r *urlregel) trifft(a *anfrage) bool {
	if r.typen == 0 {
		if a.typ == tDokument && !r.ganz {
			return false
		}
	} else if r.typen&a.typ == 0 {
		return false
	}
	if r.fremd != 0 && r.fremd != a.fremd {
		return false
	}
	if r.domains != nil {
		gilt := !r.nurDort
		for _, s := range a.seite {
			if x, da := r.domains[s]; da {
				gilt = x
				break
			}
		}
		if !gilt {
			return false
		}
	}
	u := a.klein
	if r.genau {
		u = a.url
	}
	if !r.domain {
		return r.passt(u, 0, r.anfang)
	}
	ja := false
	namen(a.host, func(ab int) { ja = ja || r.passt(u, a.hostAb+ab, true) })
	return ja
}

// passt vergleicht ab Stelle i. Stücke zwischen Sternen dürfen so früh wie
// möglich treffen, deshalb braucht es kein Zurückgehen.
func (r *urlregel) passt(u string, i int, fest bool) bool {
	rest := r.muster
	for i <= len(u) {
		stueck, danach, mehr := strings.Cut(rest, "*")
		if !mehr && r.ende {
			// Am Ende darf ^ auch für nichts stehen.
			for p := max(i, len(u)-len(stueck)); p <= len(u); p++ {
				if fest && p != i {
					return false
				}
				if n := gleich(stueck, u[p:]); n >= 0 && p+n == len(u) {
					return true
				}
			}
			return false
		}
		n := gleich(stueck, u[i:])
		for ; n < 0; n = gleich(stueck, u[i:]) {
			if i++; fest || i > len(u) {
				return false
			}
		}
		if !mehr {
			return true
		}
		i, rest, fest = i+n, danach, false
	}
	return false
}

// gleich liefert, wie viele Zeichen von u das Stück am Anfang abdeckt, sonst -1.
func gleich(stueck, u string) int {
	n := 0
	for i := range len(stueck) {
		if stueck[i] == '^' {
			if n == len(u) {
				continue
			}
			if c := u[n]; c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.' || c == '%' {
				return -1
			}
		} else if n == len(u) || stueck[i] != u[n] {
			return -1
		}
		n++
	}
	return n
}

// typVon schätzt, wofür der Browser die Datei braucht. Sec-Fetch-Dest ist
// verlässlich, kommt aber nur über HTTPS.
func typVon(r *http.Request) typen {
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return tWebSocket
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "text/ping") {
		return tPing
	}
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "document":
		return tDokument
	case "iframe", "frame", "fencedframe":
		return tRahmen
	case "script", "worker", "sharedworker", "serviceworker", "audioworklet", "paintworklet":
		return tSkript
	case "image":
		return tBild
	case "style":
		return tStil
	case "font":
		return tSchrift
	case "audio", "video", "track":
		return tMedien
	case "object", "embed":
		return tObjekt
	case "empty":
		return tAbruf
	case "":
	default:
		return tAndere
	}
	accept := r.Header.Get("Accept")
	switch {
	case strings.Contains(accept, "text/html"):
		return tDokument
	case strings.HasPrefix(accept, "image/"):
		return tBild
	case strings.HasPrefix(accept, "text/css"):
		return tStil
	case r.Header.Get("X-Requested-With") != "":
		return tAbruf
	}
	switch strings.ToLower(path.Ext(r.URL.Path)) {
	case ".js", ".mjs":
		return tSkript
	case ".css":
		return tStil
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".svg", ".ico":
		return tBild
	case ".woff", ".woff2", ".ttf", ".otf":
		return tSchrift
	case ".mp4", ".webm", ".mp3", ".m4a", ".ogg", ".m3u8", ".ts":
		return tMedien
	}
	return tAndere
}

// seiteVon liefert den Namen der Seite, die etwas lädt, sonst "".
func seiteVon(r *http.Request) string {
	for _, k := range []string{"Referer", "Origin"} {
		if u, err := url.Parse(r.Header.Get(k)); err == nil && u.Host != "" {
			if h, _, ok := teile(u.Host, "1"); ok {
				return h
			}
		}
	}
	return ""
}

// herkunft liest Sec-Fetch-Site, wenn die Seite selbst unbekannt bleibt.
func herkunft(r *http.Request) int8 {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "cross-site":
		return 1
	case "same-origin", "same-site":
		return -1
	}
	return 0
}
