package verbund

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// Kopplung mit Fingerabdruck. Der Code allein reicht nicht: Wer ihn abfängt,
// könnte sich sonst selbst koppeln oder dazwischensetzen. Deshalb handeln beide
// Server mit X25519 einen neuen Schlüssel aus und zeigen dessen Fingerabdruck.
//
//  1. Neben -> Haupt: Zusage, die Prüfsumme seines öffentlichen Schlüssels
//  2. Haupt -> Neben: öffentlicher Schlüssel des Hauptservers
//  3. Neben -> Haupt: öffentlicher Schlüssel des Nebenservers
//
// Durch die Zusage legt sich jeder fest, bevor er den anderen Schlüssel kennt
// (wie bei ZRTP, RFC 6189). Ein Angreifer hat damit je Code genau einen Versuch
// mit 1 zu 10^12 und kann den kurzen Fingerabdruck nicht durch Probieren treffen.
//
// Der Schlüssel aus Schritt 2 steht schon im Code. Der Nebenserver weiß damit
// ohne Zutun, dass er mit dem richtigen Hauptserver spricht. Bestätigen muss man
// die Zahl nur noch dort, denn nur der Hauptserver weiß nicht, wer sich meldet.

const (
	pruefGilt   = 10 * time.Minute
	maxVersuche = 3
	// stellen des Fingerabdrucks.
	stellen = 1_000_000_000_000
)

// Pruefung ist eine Kopplung, die noch auf Bestätigung wartet.
type Pruefung struct {
	ID            string    `json:"id"`
	Haupt         bool      `json:"haupt"` // dieser Server gibt den Stand heraus
	Name          string    `json:"name"`  // des anderen Servers, sagt er selbst
	Adresse       string    `json:"adresse"`
	Fingerabdruck string    `json:"fingerabdruck"` // leer, bis der andere sich meldet
	Bis           time.Time `json:"bis"`
	Bestaetigt    bool      `json:"bestaetigt"` // hier
	Gegenseite    bool      `json:"gegenseite"` // dort, soweit bekannt
	Hinweis       string    `json:"hinweis"`
	Gescheitert   bool      `json:"gescheitert"`
}

type kopplung struct {
	id, adresse, name      string
	code                   []byte
	bis                    time.Time
	privat                 *ecdh.PrivateKey
	zusage                 []byte
	schluessel             []byte
	finger                 string
	versuche               int
	bestaetigt, gegenseite bool
	gescheitert            bool
	hinweis                string
}

func (k *kopplung) scheitere(grund string) error {
	k.gescheitert, k.hinweis = true, grund
	k.code, k.schluessel, k.privat, k.finger = nil, nil, nil, ""
	return Fehler(grund)
}

// gruss ist der Inhalt der Schritte 1 bis 3.
type gruss struct {
	Einmal string `json:"einmal,omitempty"`
	Zusage []byte `json:"zusage,omitempty"`
	Punkt  []byte `json:"punkt,omitempty"`
	Name   string `json:"name,omitempty"`
}

// Pruefungen listet Kopplungen, die noch zu bestätigen sind, auch gescheiterte.
func (v *Verbund) Pruefungen() []Pruefung {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.raeumeOffene()
	aus := []Pruefung{}
	nimm := func(k *kopplung, haupt bool) {
		aus = append(aus, Pruefung{k.id, haupt, k.name, k.adresse, gruppiere(k.finger), k.bis, k.bestaetigt, k.gegenseite, k.hinweis, k.gescheitert})
	}
	for _, k := range v.offen {
		nimm(k, true)
	}
	slices.SortFunc(aus, func(a, b Pruefung) int { return cmp.Or(a.Bis.Compare(b.Bis), cmp.Compare(a.ID, b.ID)) })
	if v.tritt != nil {
		nimm(v.tritt, false)
	}
	return aus
}

// Bestaetige vergleicht den Fingerabdruck der Gegenseite mit dem hiesigen.
// Leerzeichen und Striche sind egal. Nach drei falschen Eingaben ist Schluss.
func (v *Verbund) Bestaetige(ctx context.Context, id, eingabe string) error {
	neben, err := v.vergleiche(id, eingabe)
	if err != nil || !neben {
		return err
	}
	v.ablauf.Lock()
	defer v.ablauf.Unlock()
	v.schliesse(ctx)
	return nil
}

func (v *Verbund) vergleiche(id, eingabe string) (neben bool, err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.raeumeOffene()
	k := v.offen[id]
	if v.tritt != nil && v.tritt.id == id {
		k, neben = v.tritt, true
	}
	switch {
	case k == nil:
		return neben, Fehler("Diese Kopplung ist abgelaufen. Erstelle auf dem Hauptserver einen neuen Code.")
	case k.gescheitert:
		return neben, Fehler(k.hinweis)
	case k.finger == "":
		return neben, Fehler("Der andere Server hat sich noch nicht gemeldet.")
	}
	ziffern := strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '\u00a0' {
			return -1
		}
		return r
	}, eingabe)
	if subtle.ConstantTimeCompare([]byte(ziffern), []byte(k.finger)) != 1 {
		if k.versuche++; k.versuche >= maxVersuche {
			return neben, k.scheitere("Der Fingerabdruck war dreimal falsch. Die Kopplung ist verworfen.")
		}
		return neben, Fehler("Der Fingerabdruck stimmt nicht überein. Vergleiche ihn noch einmal auf beiden Servern.")
	}
	k.bestaetigt = true
	return neben, nil
}

// Verwirf bricht eine Kopplung ab, etwa weil die Fingerabdrücke verschieden sind.
func (v *Verbund) Verwirf(id string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.offen, id)
	if v.tritt != nil && v.tritt.id == id {
		v.tritt = nil
	}
}

// raeumeOffene vergisst Abgelaufenes. mu ist gehalten.
func (v *Verbund) raeumeOffene() {
	jetzt := v.Jetzt()
	for id, k := range v.offen {
		if jetzt.After(k.bis) {
			delete(v.offen, id)
		}
	}
	if v.tritt != nil && jetzt.After(v.tritt.bis) {
		v.tritt = nil
	}
}

// kopple bedient beim Hauptserver noch nicht bestätigte Kopplungen. Ohne fertig
// geht es mit dem normalen Abgleich weiter.
func (v *Verbund) kopple(u Umschlag, von netip.Addr) (aus Umschlag, fertig bool, err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.raeumeOffene()
	k := v.offen[u.ID]
	if k == nil {
		return u, false, nil
	}
	if k.gescheitert {
		return u, true, Fehler(k.hinweis)
	}
	if roh, err := oeffne(k.code, u.Daten, "kopplung "+k.id); err == nil {
		var g gruss
		if json.Unmarshal(roh, &g) != nil {
			return u, true, errFremd
		}
		a, err := k.begruesse(g, v.Jetzt(), von)
		if err != nil {
			return u, true, err
		}
		if roh, err = json.Marshal(a); err == nil {
			u.Daten, err = versiegle(k.code, roh, "kopplungsantwort "+k.id+" "+g.Einmal)
		}
		return u, true, err
	}
	if k.schluessel == nil {
		return u, true, errFremd
	}
	// Der Nebenserver fragt erst, wenn dort bestätigt wurde.
	if _, err := oeffne(k.schluessel, u.Daten, "anfrage "+k.id); err != nil {
		return u, true, errFremd
	}
	k.gegenseite = true
	if !k.bestaetigt {
		return u, true, Fehler("Bestätige die Zahl noch auf dem Hauptserver.")
	}
	jetzt := v.Jetzt()
	v.d.Neben = append(v.d.Neben, Neben{ID: k.id, Schluessel: k.schluessel, Angelegt: jetzt, Zuletzt: jetzt})
	delete(v.offen, k.id)
	return u, false, nil
}

// begruesse beantwortet Schritt 1 und 3. Wiederholungen derselben Nachricht
// sind erlaubt, ein zweiter Server mit demselben Code beendet die Kopplung.
func (k *kopplung) begruesse(g gruss, jetzt time.Time, von netip.Addr) (gruss, error) {
	const doppelt = "Zwei Server haben denselben Code benutzt. Zur Sicherheit ist er verworfen. Erstelle einen neuen."
	if len(g.Zusage) > 0 {
		if k.zusage != nil && !bytes.Equal(k.zusage, g.Zusage) {
			return gruss{}, k.scheitere(doppelt)
		}
		if k.zusage == nil {
			k.zusage, k.bis = g.Zusage, jetzt.Add(pruefGilt)
		}
		return gruss{Punkt: k.privat.PublicKey().Bytes()}, nil
	}
	if s := sha256.Sum256(g.Punkt); k.zusage == nil || !bytes.Equal(s[:], k.zusage) {
		return gruss{}, k.scheitere(doppelt)
	}
	if k.schluessel == nil {
		s, err := naechster(k.code, k.id, k.privat, g.Punkt, g.Punkt, k.privat.PublicKey().Bytes())
		if err != nil {
			return gruss{}, k.scheitere("Der andere Server schickt einen unbrauchbaren Schlüssel.")
		}
		k.schluessel, k.finger = s, fingerabdruck(s)
		k.name, k.adresse = kurz(g.Name), von.String()
	}
	return gruss{}, nil
}

// stelleVor führt beim Nebenserver die Schritte 1 bis 3 aus. ablauf ist gehalten.
func (v *Verbund) stelleVor(ctx context.Context, c code) error {
	v.mu.Lock()
	v.raeumeOffene()
	k := v.tritt
	v.mu.Unlock()
	if k != nil && k.id == c.ID && !k.gescheitert {
		if k.schluessel != nil {
			return nil
		}
	} else {
		p, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		k = &kopplung{id: c.ID, adresse: c.Adresse, code: c.Schluessel, privat: p, bis: v.Jetzt().Add(pruefGilt)}
		v.mu.Lock()
		v.tritt = k
		v.mu.Unlock()
	}
	punkt := k.privat.PublicKey().Bytes()
	zusage := sha256.Sum256(punkt)
	a, err := v.gruesse(ctx, c, gruss{Zusage: zusage[:]})
	if err != nil {
		return err
	}
	if len(c.Punkt) > 0 && !bytes.Equal(a.Punkt, c.Punkt) {
		v.Verwirf(c.ID)
		return Fehler("Es antwortet ein anderer Server als der, von dem der Code stammt. Die Kopplung ist verworfen. Prüfe das Netz und erzeuge einen neuen Code.")
	}
	if _, err = v.gruesse(ctx, c, gruss{Punkt: punkt, Name: v.Melde().Name}); err != nil {
		return err
	}
	s, err := naechster(c.Schluessel, c.ID, k.privat, a.Punkt, punkt, a.Punkt)
	if err != nil {
		return Fehler("Der Hauptserver schickt einen unbrauchbaren Schlüssel.")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	k.schluessel, k.finger = s, fingerabdruck(s)
	k.bestaetigt = len(c.Punkt) > 0 // ein älterer Hauptserver nennt ihn nicht
	return nil
}

func (v *Verbund) gruesse(ctx context.Context, c code, g gruss) (a gruss, err error) {
	g.Einmal = rand.Text()
	roh, err := json.Marshal(g)
	if err != nil {
		return a, err
	}
	if roh, err = versiegle(c.Schluessel, roh, "kopplung "+c.ID); err != nil {
		return a, err
	}
	u, _, err := v.rufe(ctx, c.Adresse, Umschlag{c.ID, roh})
	if err != nil {
		return a, err
	}
	if roh, err = oeffne(c.Schluessel, u.Daten, "kopplungsantwort "+c.ID+" "+g.Einmal); err != nil || json.Unmarshal(roh, &a) != nil {
		return a, Fehler("Die Antwort des Hauptservers ließ sich nicht prüfen.")
	}
	return a, nil
}

// schliesse holt nach der Bestätigung beim Nebenserver den ersten Stand. Solange
// der Hauptserver nicht bestätigt hat, bleibt es beim Versuch. ablauf ist gehalten.
func (v *Verbund) schliesse(ctx context.Context) {
	v.mu.Lock()
	v.raeumeOffene()
	k := v.tritt
	if k == nil || !k.bestaetigt || k.gescheitert {
		v.mu.Unlock()
		return
	}
	if slices.ContainsFunc(v.d.Neben, func(n Neben) bool { return !n.Zuletzt.IsZero() }) {
		_ = k.scheitere("An diesem Server hängen schon andere. Trenne sie zuerst.")
		v.mu.Unlock()
		return
	}
	h := Haupt{Adresse: k.adresse, ID: k.id, Schluessel: k.schluessel, Gewechselt: v.Jetzt()}
	v.mu.Unlock()

	stand, err := v.gleicheAb(ctx, &h, "")
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.tritt != k {
		return // inzwischen verworfen
	}
	if err != nil {
		k.hinweis = err.Error()
		return
	}
	h.Zuletzt, k.gegenseite = v.Jetzt(), true
	alt := v.d
	v.d.Haupt, v.d.Neben = &h, nil
	if err := v.sichere(); err != nil {
		v.d, k.hinweis = alt, "Die Kopplung ließ sich nicht speichern."
		return
	}
	v.tritt, v.stand = nil, stand
	clear(v.offen)
}

// Gegenueber liefert zur Kopplung id die Adresse des anderen Servers und die
// Schlüssel für seinen Herzschlag. Mit dem ersten wird gesendet, während eines
// Wechsels gelten alle. haupt sagt, ob dieser Server hier der Hauptserver ist.
func (v *Verbund) Gegenueber(id string) (ip netip.Addr, schluessel [][]byte, haupt, ok bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	var roh [][]byte
	if h := v.d.Haupt; h != nil {
		if h.ID != id {
			return ip, nil, false, false
		}
		if ip = h.IP; !ip.IsValid() {
			host, _, _ := net.SplitHostPort(h.Adresse)
			ip, _ = netip.ParseAddr(host)
		}
		roh = [][]byte{h.Schluessel, h.Alt}
	} else {
		i := slices.IndexFunc(v.d.Neben, func(n Neben) bool { return n.ID == id && !n.Zuletzt.IsZero() })
		if i < 0 {
			return ip, nil, false, false
		}
		ip, haupt, roh = v.d.Neben[i].IP, true, [][]byte{v.d.Neben[i].Schluessel, v.d.Neben[i].Neu}
	}
	for _, r := range roh {
		if len(r) == 0 {
			continue
		}
		s, err := hkdf.Key(sha256.New, r, nil, "dnsblocker herzschlag "+id, 32)
		if err != nil {
			return ip, nil, haupt, false
		}
		schluessel = append(schluessel, s)
	}
	return ip, schluessel, haupt, true
}

// erstmals ist nur beim ersten Mal wahr. So lässt sich eine mitgeschnittene
// Anfrage nicht noch einmal schicken, etwa um eine falsche IP unterzuschieben.
func (v *Verbund) erstmals(einmal string, jetzt time.Time) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for e, t := range v.gesehen {
		if jetzt.Sub(t) > 2*uhrAbstand {
			delete(v.gesehen, e)
		}
	}
	if _, da := v.gesehen[einmal]; da {
		return false
	}
	v.gesehen[einmal] = jetzt
	return true
}

// naechster leitet aus dem bisherigen Schlüssel und einem frischen Austausch
// den nächsten ab. Wer nur den alten kennt und mitliest, kommt nicht weiter.
func naechster(alt []byte, id string, privat *ecdh.PrivateKey, fremd, punktNeben, punktHaupt []byte) ([]byte, error) {
	p, err := ecdh.X25519().NewPublicKey(fremd)
	if err != nil {
		return nil, err
	}
	geheim, err := privat.ECDH(p)
	if err != nil {
		return nil, err
	}
	return hkdf.Key(sha256.New, geheim, alt, "dnsblocker kopplung "+id+string(punktNeben)+string(punktHaupt), 32)
}

// antworteWechsel erneuert beim Hauptserver den Schlüssel einer Kopplung.
func antworteWechsel(alt []byte, id string, punktNeben []byte) (punkt, neu []byte, err error) {
	p, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	punkt = p.PublicKey().Bytes()
	neu, err = naechster(alt, id, p, punktNeben, punktNeben, punkt)
	return punkt, neu, err
}

func fingerabdruck(schluessel []byte) string {
	b, err := hkdf.Key(sha256.New, schluessel, nil, "dnsblocker fingerabdruck", 8)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%012d", binary.BigEndian.Uint64(b)%stellen)
}

// gruppiere macht aus zwölf Ziffern vier Dreiergruppen zum Vorlesen.
func gruppiere(f string) string {
	if len(f) != 12 {
		return ""
	}
	return f[:3] + " " + f[3:6] + " " + f[6:9] + " " + f[9:]
}

func kurz(s string) string {
	r := []rune(s)
	return string(r[:min(len(r), 60)])
}
