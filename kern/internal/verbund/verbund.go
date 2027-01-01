// Package verbund hält mehrere Server auf demselben Stand. Ein Hauptserver gibt
// seine Einstellungen weiter, die Nebenserver holen sie sich alle paar
// Sekunden. Jeder löst für sich allein auf. Fällt der Hauptserver aus, laufen
// die anderen mit dem letzten Stand weiter.
//
// Der Kopplungscode enthält einen geheimen Schlüssel. Damit ist jeder Abgleich
// verschlüsselt und gegen Veränderung geschützt, auch ohne HTTPS.
package verbund

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	vorsatz     = "dnsblocker-"
	codeGilt    = time.Hour
	uhrAbstand  = 10 * time.Minute
	takt        = 5 * time.Second
	wechselAlle = 30 * 24 * time.Hour
)

// Fehler ist für die Anzeige gedacht.
type Fehler string

func (f Fehler) Error() string { return string(f) }

// Meldung schicken sich beide Server bei jedem Abgleich.
type Meldung struct {
	Name      string    `json:"name"`
	System    string    `json:"system"`
	Seit      time.Time `json:"seit"`
	Anfragen  uint32    `json:"anfragen"`
	Blockiert uint32    `json:"blockiert"`
	Gestoert  bool      `json:"gestoert"`
	Port      string    `json:"port"`     // der Oberfläche
	Programm  string    `json:"programm"` // Fassung
	// IPv6 trägt der Verbund selbst ein, siehe hausadressen.
	IPv6 []netip.Addr `json:"ipv6,omitempty"`
	// Kandidaten sind Domains für die Listenpflege des Hauptservers.
	Kandidaten []string `json:"kandidaten,omitempty"`
	// Abgelehnt nennt den Grund, wenn der Nebenserver den letzten Stand nicht
	// übernehmen konnte. Trägt der Verbund selbst ein.
	Abgelehnt string `json:"abgelehnt,omitempty"`
}

// Neben ist ein Server, der sich hier seine Einstellungen holt.
type Neben struct {
	ID         string     `json:"id"`
	Schluessel []byte     `json:"schluessel,omitempty"`
	Angelegt   time.Time  `json:"angelegt"`
	Zuletzt    time.Time  `json:"zuletzt"`
	IP         netip.Addr `json:"ip"`
	Meldung    Meldung    `json:"meldung"`
	Neu        []byte     `json:"neu,omitempty"` // gilt, sobald der Nebenserver ihn benutzt
	// Gleich heißt: Der Nebenserver hat bei seiner letzten Anfrage bestätigt,
	// dass er den aktuellen Stand übernommen hat. Seit wann, steht in GleichSeit.
	Gleich     bool      `json:"gleich"`
	GleichSeit time.Time `json:"gleich_seit"`
}

// Haupt ist der Server, dem dieser hier folgt.
type Haupt struct {
	Adresse    string     `json:"adresse"`
	ID         string     `json:"id"`
	Schluessel []byte     `json:"schluessel,omitempty"`
	Zuletzt    time.Time  `json:"zuletzt"`
	Fehler     string     `json:"fehler"`
	IP         netip.Addr `json:"ip"`
	Alt        []byte     `json:"alt,omitempty"` // bis der neue Schlüssel einmal geklappt hat
	Gewechselt time.Time  `json:"gewechselt"`
	Meldung    Meldung    `json:"meldung"`
	Gleich     bool       `json:"gleich"` // der Stand von dort ist hier übernommen
	GleichSeit time.Time  `json:"gleich_seit"`
}

type datei struct {
	Neben []Neben `json:"neben"`
	Haupt *Haupt  `json:"haupt"`
}

type Verbund struct {
	// Daten liefert den Stand zum Weitergeben, Uebernimm wendet ihn an.
	Daten     func() ([]byte, error)
	Uebernimm func([]byte) error
	Melde     func() Meldung
	Jetzt     func() time.Time
	// Diese drei dürfen fehlen. Sie tauschen aus, was sich auf beiden Seiten
	// ändert: Sende beim Nebenserver, Antworte beim Hauptserver, Empfange
	// wieder beim Nebenserver.
	Sende    func() []byte
	Antworte func(roh []byte) []byte
	Empfange func(gesendet, roh []byte)
	// MitPruefung verlangt für neue Kopplungen einen auf beiden Seiten
	// bestätigten Fingerabdruck, siehe kopplung.go.
	MitPruefung bool

	adressen func() []netip.Addr // nur Tests tauschen das aus

	pfad      string
	client    *http.Client
	mu        sync.Mutex
	d         datei
	stand     string          // Prüfsumme des zuletzt übernommenen Stands
	erneut    map[string]bool // Nebenserver, die alles noch einmal bekommen
	abgelehnt string          // warum der letzte Stand nicht übernommen wurde, unter ablauf

	ablauf  sync.Mutex           // nur eine Anfrage an den Hauptserver zugleich
	gesehen map[string]time.Time // schon beantwortete Anfragen
	offen   map[string]*kopplung // beim Hauptserver noch nicht bestätigt
	tritt   *kopplung            // beim Nebenserver noch nicht bestätigt
}

func Oeffne(ordner string) (*Verbund, error) {
	v := &Verbund{Jetzt: time.Now, adressen: eigeneAdressen, gesehen: map[string]time.Time{}, erneut: map[string]bool{}, offen: map[string]*kopplung{}, pfad: filepath.Join(ordner, "verbund.json"), client: &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	roh, err := os.ReadFile(v.pfad)
	if errors.Is(err, os.ErrNotExist) {
		return v, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(roh, &v.d); err != nil {
		return nil, fmt.Errorf("%s: %w", v.pfad, err)
	}
	return v, nil
}

func (v *Verbund) sichere() error {
	roh, err := json.MarshalIndent(v.d, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(v.pfad+".neu", roh, 0o600); err != nil {
		return err
	}
	return os.Rename(v.pfad+".neu", v.pfad)
}

// Folgt liefert den Hauptserver ohne Schlüssel oder nil.
func (v *Verbund) Folgt() *Haupt {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.d.Haupt == nil {
		return nil
	}
	h := *v.d.Haupt
	h.Schluessel, h.Alt = nil, nil
	return &h
}

// Nebenserver listet gekoppelte und noch erwartete Server ohne Schlüssel.
func (v *Verbund) Nebenserver() []Neben {
	v.mu.Lock()
	defer v.mu.Unlock()
	aus := []Neben{}
	for _, n := range v.d.Neben {
		if n.Zuletzt.IsZero() && v.Jetzt().Sub(n.Angelegt) > codeGilt {
			continue
		}
		n.Schluessel, n.Neu = nil, nil
		aus = append(aus, n)
	}
	return aus
}

// Adressen nennt die Nebenserver, die sich zuletzt gemeldet haben.
func (v *Verbund) Adressen() []netip.Addr {
	v.mu.Lock()
	defer v.mu.Unlock()
	var aus []netip.Addr
	for _, n := range v.d.Neben {
		if n.IP.IsValid() && v.Jetzt().Sub(n.Zuletzt) < 24*time.Hour {
			aus = append(aus, n.IP)
		}
	}
	return aus
}

// AndereIPv6 nennt die Hausadressen der gekoppelten Server, passend für
// ipv6.Dienst.Eigene.
func (v *Verbund) AndereIPv6() []netip.Addr {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.d.Haupt != nil {
		return hausadressen(v.d.Haupt.Meldung.IPv6)
	}
	var aus []netip.Addr
	for _, n := range v.d.Neben {
		aus = append(aus, hausadressen(n.Meldung.IPv6)...)
	}
	return aus
}

func (v *Verbund) meldung() (m Meldung) {
	if v.Melde != nil {
		m = v.Melde()
	}
	m.IPv6 = hausadressen(v.adressen())
	return m
}

func eigeneAdressen() (aus []netip.Addr) {
	l, _ := net.InterfaceAddrs() // ohne Auskunft fehlen sie eben
	for _, a := range l {
		if p, err := netip.ParsePrefix(a.String()); err == nil {
			aus = append(aus, p.Addr())
		}
	}
	return aus
}

// hausadressen lässt nur ULA und fe80 durch. Öffentliche wechseln und gehen
// den anderen Server nichts an.
func hausadressen(l []netip.Addr) (aus []netip.Addr) {
	for _, a := range l {
		if a = a.WithZone(""); a.Is6() && !a.Is4In6() && (a.IsPrivate() || a.IsLinkLocalUnicast()) && len(aus) < 32 {
			aus = append(aus, a)
		}
	}
	return aus
}

type code struct {
	Adresse    string `json:"a"`
	ID         string `json:"i"`
	Schluessel []byte `json:"k"`
	// Punkt ist der öffentliche Schlüssel des Hauptservers. Er kommt mit dem
	// Code und nicht über das Netz, deshalb kann sich niemand für ihn ausgeben.
	Punkt []byte `json:"p,omitempty"`
}

// NeuerCode erlaubt einem weiteren Server, sich binnen einer Stunde zu koppeln.
func (v *Verbund) NeuerCode(adresse string) (string, error) {
	c := code{Adresse: adresse, ID: rand.Text()[:12], Schluessel: make([]byte, 32)}
	if _, err := rand.Read(c.Schluessel); err != nil {
		return "", err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.d.Haupt != nil {
		return "", Fehler("Dieser Server folgt selbst einem anderen. Füge weitere Server dort hinzu.")
	}
	v.d.Neben = slices.DeleteFunc(v.d.Neben, func(n Neben) bool { return n.Zuletzt.IsZero() && v.Jetzt().Sub(n.Angelegt) > codeGilt })
	v.raeumeOffene()
	if len(v.d.Neben)+len(v.offen) >= 20 {
		return "", Fehler("Mehr als 20 Server lassen sich nicht koppeln.")
	}
	if v.MitPruefung {
		p, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			return "", err
		}
		c.Punkt = p.PublicKey().Bytes()
		v.offen[c.ID] = &kopplung{id: c.ID, code: c.Schluessel, privat: p, bis: v.Jetzt().Add(codeGilt)}
	}
	roh, _ := json.Marshal(c)
	if v.MitPruefung {
		return vorsatz + base64.RawURLEncoding.EncodeToString(roh), nil
	}
	v.d.Neben = append(v.d.Neben, Neben{ID: c.ID, Schluessel: c.Schluessel, Angelegt: v.Jetzt()})
	return vorsatz + base64.RawURLEncoding.EncodeToString(roh), v.sichere()
}

// Entferne trennt einen Nebenserver. Er behält seinen letzten Stand.
func (v *Verbund) Entferne(id string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.offen, id)
	v.d.Neben = slices.DeleteFunc(v.d.Neben, func(n Neben) bool { return n.ID == id })
	return v.sichere()
}

// Trenne beendet das Folgen. Danach lässt sich hier wieder alles ändern.
func (v *Verbund) Trenne() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.d.Haupt, v.tritt, v.stand = nil, nil, ""
	return v.sichere()
}

func siegel(schluessel []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(schluessel)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func versiegle(schluessel, daten []byte, zweck string) ([]byte, error) {
	g, err := siegel(schluessel)
	if err != nil {
		return nil, err
	}
	n := make([]byte, g.NonceSize())
	if _, err := rand.Read(n); err != nil {
		return nil, err
	}
	return g.Seal(n, n, daten, []byte(zweck)), nil
}

func oeffne(schluessel, roh []byte, zweck string) ([]byte, error) {
	g, err := siegel(schluessel)
	if err != nil {
		return nil, err
	}
	if len(roh) < g.NonceSize() {
		return nil, errors.New("zu kurz")
	}
	return g.Open(nil, roh[:g.NonceSize()], roh[g.NonceSize():], []byte(zweck))
}

type anfrage struct {
	Zeit    time.Time `json:"zeit"`
	Einmal  string    `json:"einmal"` // bindet die Antwort an diese Anfrage
	Stand   string    `json:"stand"`
	Meldung Meldung   `json:"meldung"`
	Zusatz  []byte    `json:"zusatz,omitempty"`
	Wechsel []byte    `json:"wechsel,omitempty"` // öffentlicher Teil für den nächsten Schlüssel
}

type antwort struct {
	Stand   string          `json:"stand"`
	Daten   json.RawMessage `json:"daten,omitempty"`
	Zusatz  []byte          `json:"zusatz,omitempty"`
	Wechsel []byte          `json:"wechsel,omitempty"`
	Meldung Meldung         `json:"meldung"`
}

// Umschlag ist das, was über die Leitung geht.
type Umschlag struct {
	ID    string `json:"id"`
	Daten []byte `json:"daten"`
}

var errFremd = Fehler("Dieser Server ist hier nicht gekoppelt.")

// Beantworte bedient einen Nebenserver.
func (v *Verbund) Beantworte(u Umschlag, von netip.Addr) (Umschlag, error) {
	if a, fertig, err := v.kopple(u, von); fertig {
		return a, err
	}
	v.mu.Lock()
	i := slices.IndexFunc(v.d.Neben, func(n Neben) bool { return n.ID == u.ID })
	if i < 0 {
		v.mu.Unlock()
		return u, errFremd
	}
	n := v.d.Neben[i]
	v.mu.Unlock()
	roh, err := oeffne(n.Schluessel, u.Daten, "anfrage "+u.ID)
	if err != nil && n.Neu != nil {
		n.Schluessel, n.Neu = n.Neu, nil
		roh, err = oeffne(n.Schluessel, u.Daten, "anfrage "+u.ID)
	}
	if err != nil {
		return u, errFremd
	}
	var a anfrage
	if err := json.Unmarshal(roh, &a); err != nil {
		return u, errFremd
	}
	jetzt := v.Jetzt()
	if n.Zuletzt.IsZero() && (v.MitPruefung || jetzt.Sub(n.Angelegt) > codeGilt) {
		return u, Fehler("Der Kopplungscode ist abgelaufen. Erstelle auf dem Hauptserver einen neuen.")
	}
	if d := jetzt.Sub(a.Zeit).Abs(); d > uhrAbstand {
		return u, Fehler("Die Uhren der beiden Server gehen zu weit auseinander.")
	}
	if !v.erstmals(u.ID+a.Einmal, jetzt) {
		return u, errFremd
	}
	daten, err := v.Daten()
	if err != nil {
		return u, err
	}
	s := sha256.Sum256(daten)
	aus := antwort{Stand: hex.EncodeToString(s[:])}
	v.mu.Lock()
	erneut := v.erneut[u.ID]
	delete(v.erneut, u.ID)
	v.mu.Unlock()
	gleich := aus.Stand == a.Stand && !erneut
	if !gleich {
		aus.Daten = daten
	}
	if v.Antworte != nil && len(a.Zusatz) > 0 {
		aus.Zusatz = v.Antworte(a.Zusatz)
	}
	v.mu.Lock()
	if i = slices.IndexFunc(v.d.Neben, func(n Neben) bool { return n.ID == u.ID }); i >= 0 {
		x := &v.d.Neben[i]
		// Nicht alle fünf Sekunden auf die Platte schreiben.
		merken := x.Zuletzt.IsZero() || x.IP != von
		x.Zuletzt, x.IP, x.Meldung = jetzt, von, a.Meldung
		if gleich && !x.Gleich {
			x.GleichSeit = jetzt
		}
		x.Gleich = gleich
		if bytes.Equal(x.Neu, n.Schluessel) {
			x.Schluessel, x.Neu, merken = x.Neu, nil, true
		}
		if len(a.Wechsel) > 0 && bytes.Equal(x.Schluessel, n.Schluessel) {
			if aus.Wechsel, x.Neu, err = antworteWechsel(n.Schluessel, u.ID, a.Wechsel); err != nil {
				v.mu.Unlock()
				return u, errFremd
			}
			merken = true
		}
		if merken {
			err = v.sichere()
		}
	}
	v.mu.Unlock()
	if err != nil {
		return u, err
	}
	aus.Meldung = v.meldung()
	if roh, err = json.Marshal(aus); err != nil {
		return u, err
	}
	u.Daten, err = versiegle(n.Schluessel, roh, "antwort "+u.ID+" "+a.Einmal)
	return u, err
}

func liesCode(text string) (c code, ok bool) {
	roh, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(strings.TrimSpace(text), vorsatz))
	ok = err == nil && json.Unmarshal(roh, &c) == nil && len(c.Schluessel) == 32 && c.ID != ""
	return c, ok
}

// Tritt koppelt diesen Server mit dem Code eines Hauptservers. Erst wenn der
// erste Abgleich geklappt hat, gilt die Kopplung.
func (v *Verbund) Tritt(ctx context.Context, text string) error {
	c, ok := liesCode(text)
	if !ok {
		return Fehler("Der Kopplungscode ist unvollständig. Kopiere ihn noch einmal ganz.")
	}
	if _, _, err := net.SplitHostPort(c.Adresse); err != nil {
		return Fehler("Im Kopplungscode fehlt die Adresse des Hauptservers.")
	}
	v.mu.Lock()
	besetzt := len(v.d.Neben) > 0 && slices.ContainsFunc(v.d.Neben, func(n Neben) bool { return !n.Zuletzt.IsZero() })
	v.mu.Unlock()
	if besetzt {
		return Fehler("An diesem Server hängen schon andere. Trenne sie zuerst.")
	}
	v.ablauf.Lock()
	defer v.ablauf.Unlock()
	if v.MitPruefung {
		return v.stelleVor(ctx, c)
	}
	h := Haupt{Adresse: c.Adresse, ID: c.ID, Schluessel: c.Schluessel}
	stand, err := v.gleicheAb(ctx, &h, "")
	if err != nil {
		return err
	}
	h.Zuletzt = v.Jetzt()
	v.mu.Lock()
	defer v.mu.Unlock()
	v.d.Haupt, v.d.Neben, v.stand = &h, nil, stand
	return v.sichere()
}

func (v *Verbund) gleicheAb(ctx context.Context, h *Haupt, stand string) (string, error) {
	a := anfrage{Zeit: v.Jetzt(), Einmal: rand.Text(), Stand: stand, Meldung: v.meldung()}
	a.Meldung.Abgelehnt = v.abgelehnt
	if v.Sende != nil {
		a.Zusatz = v.Sende()
	}
	var privat *ecdh.PrivateKey
	if a.Zeit.Sub(h.Gewechselt) > wechselAlle {
		var err error
		if privat, err = ecdh.X25519().GenerateKey(rand.Reader); err != nil {
			return "", err
		}
		a.Wechsel = privat.PublicKey().Bytes()
	}
	roh, err := json.Marshal(a)
	if err != nil {
		return "", err
	}
	if roh, err = versiegle(h.Schluessel, roh, "anfrage "+h.ID); err != nil {
		return "", err
	}
	u, ip, err := v.rufe(ctx, h.Adresse, Umschlag{h.ID, roh})
	if err != nil {
		return "", err
	}
	klar, err := oeffne(h.Schluessel, u.Daten, "antwort "+h.ID+" "+a.Einmal)
	if err != nil {
		return "", Fehler("Die Antwort des Hauptservers ließ sich nicht prüfen.")
	}
	var y antwort
	if err := json.Unmarshal(klar, &y); err != nil {
		return "", Fehler("Die Antwort des Hauptservers ist unvollständig.")
	}
	if len(y.Daten) > 0 {
		if err := v.Uebernimm(y.Daten); err != nil {
			v.abgelehnt = err.Error()
			return "", fmt.Errorf("Einstellungen des Hauptservers nicht übernommen: %w", err)
		}
	}
	v.abgelehnt = ""
	if v.Empfange != nil && len(y.Zusatz) > 0 {
		v.Empfange(a.Zusatz, y.Zusatz)
	}
	h.IP, h.Alt, h.Meldung = ip, nil, y.Meldung
	if privat != nil && len(y.Wechsel) > 0 {
		neu, err := naechster(h.Schluessel, h.ID, privat, y.Wechsel, a.Wechsel, y.Wechsel)
		if err != nil {
			return "", Fehler("Der Hauptserver schickt einen unbrauchbaren Schlüssel.")
		}
		h.Alt, h.Schluessel, h.Gewechselt = h.Schluessel, neu, a.Zeit
	}
	return y.Stand, nil
}

// rufe schickt einen Umschlag zum Hauptserver und liefert auch dessen IP.
func (v *Verbund) rufe(ctx context.Context, adresse string, u Umschlag) (Umschlag, netip.Addr, error) {
	var ip netip.Addr
	roh, err := json.Marshal(u)
	if err != nil {
		return u, ip, err
	}
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) {
		if a, err := netip.ParseAddrPort(i.Conn.RemoteAddr().String()); err == nil {
			ip = a.Addr().Unmap()
		}
	}})
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+adresse+"/api/verbund/abgleich", bytes.NewReader(roh))
	if err != nil {
		return u, ip, Fehler("Die Adresse des Hauptservers ist ungültig.")
	}
	r.Header.Set("Content-Type", "application/json")
	x, err := v.client.Do(r)
	if err != nil {
		return u, ip, Fehler("Der Hauptserver " + adresse + " ist nicht erreichbar.")
	}
	defer x.Body.Close()
	roh, err = io.ReadAll(io.LimitReader(x.Body, 16<<20))
	if err != nil {
		return u, ip, Fehler("Die Verbindung zum Hauptserver brach ab.")
	}
	if x.StatusCode != http.StatusOK {
		var f struct{ Fehler string }
		if json.Unmarshal(roh, &f) != nil || f.Fehler == "" || len(f.Fehler) > 300 {
			f.Fehler = fmt.Sprintf("Unbekannte Antwort (%d).", x.StatusCode)
		}
		return u, ip, Fehler("Hauptserver: " + f.Fehler)
	}
	if err := json.Unmarshal(roh, &u); err != nil {
		return u, ip, Fehler("Unter dieser Adresse antwortet kein Zeronado-Server.")
	}
	return u, ip, nil
}

// Laufe gleicht regelmäßig ab, bis ctx endet.
func (v *Verbund) Laufe(ctx context.Context) {
	t := time.NewTicker(takt)
	defer t.Stop()
	for {
		v.Gleiche(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Gleiche holt einmal den Stand des Hauptservers, falls es einen gibt.
func (v *Verbund) Gleiche(ctx context.Context) {
	v.ablauf.Lock()
	defer v.ablauf.Unlock()
	v.schliesse(ctx)
	v.mu.Lock()
	if v.d.Haupt == nil {
		v.mu.Unlock()
		return
	}
	h, stand := *v.d.Haupt, v.stand
	v.mu.Unlock()
	vorher := h
	neu, err := v.gleicheAb(ctx, &h, stand)
	if err != nil && vorher.Alt != nil {
		// Der Wechsel kam drüben nicht an. Dort gilt noch der alte Schlüssel.
		alt := vorher
		alt.Schluessel, alt.Alt, alt.Gewechselt = vorher.Alt, nil, time.Time{}
		if n, err2 := v.gleicheAb(ctx, &alt, stand); err2 == nil {
			h, neu, err = alt, n, nil
		}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	d := v.d.Haupt
	if d == nil || d.ID != h.ID {
		return
	}
	if err != nil {
		if d.Fehler != err.Error() && ctx.Err() == nil {
			log.Printf("Abgleich: %v", err)
		}
		d.Fehler, d.Gleich = err.Error(), false
		if v.abgelehnt != "" {
			v.stand = "" // sonst gälte der abgelehnte Stand beim nächsten Mal als gleich
		}
		return
	}
	h.Fehler, h.Zuletzt, h.Gleich = "", v.Jetzt(), true
	if !vorher.Gleich || neu != stand {
		h.GleichSeit = h.Zuletzt
	}
	v.stand = neu
	*d = h
	if h.IP != vorher.IP || !bytes.Equal(h.Schluessel, vorher.Schluessel) || len(h.Alt) != len(vorher.Alt) {
		if err := v.sichere(); err != nil {
			log.Printf("Abgleich: %v", err)
			d.Schluessel, d.Alt, d.Gewechselt = vorher.Schluessel, vorher.Alt, vorher.Gewechselt
		}
	}
}

// Erneut überträgt alles noch einmal, auch wenn der Stand schon gleich ist. Am
// Nebenserver geschieht das sofort. Der Hauptserver merkt es sich, bis sich der
// Nebenserver das nächste Mal meldet, also höchstens einen Takt lang.
func (v *Verbund) Erneut(ctx context.Context) error {
	v.ablauf.Lock() // sonst überschreibt ein laufender Abgleich den Wunsch
	v.mu.Lock()
	if v.d.Haupt == nil {
		n := 0
		for i := range v.d.Neben {
			if x := &v.d.Neben[i]; !x.Zuletzt.IsZero() {
				v.erneut[x.ID], x.Gleich = true, false
				n++
			}
		}
		v.mu.Unlock()
		v.ablauf.Unlock()
		if n == 0 {
			return Fehler("Es ist noch kein zweiter Server gekoppelt.")
		}
		return nil
	}
	v.stand = ""
	v.mu.Unlock()
	v.ablauf.Unlock()
	v.Gleiche(ctx)
	if h := v.Folgt(); h != nil && h.Fehler != "" {
		return Fehler(h.Fehler)
	}
	return nil
}
