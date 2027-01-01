package web

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"dnsblocker/internal/einmalcode"
	"dnsblocker/internal/einstellungen"
)

// Rollen. Geprüft wird immer hier im Server, nie nur in der Oberfläche.
const (
	Admin    = "admin"    // darf alles
	Eltern   = "eltern"   // Regeln, Zeiten und Freigaben für zugewiesene Gruppen
	Mitglied = "mitglied" // sieht eigene Geräte, kann Freigaben anfragen
	Gast     = "gast"     // sieht nur den Status
)

type Benutzer struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Rolle   string   `json:"rolle"`
	Gruppen []string `json:"gruppen"`
	Geraete []string `json:"geraete"`
	Hash    string   `json:"hash,omitempty"`
	TOTP    *totp    `json:"totp,omitempty"`
	// Einmalcode steht nur in der Fassung nach außen: Anmelden verlangt einen Code.
	Einmalcode bool `json:"einmalcode,omitempty"`
}

// totp ist der zweite Faktor. Das Geheimnis muss lesbar bleiben, sonst ließe
// sich kein Code nachrechnen.
type totp struct {
	Geheimnis string `json:"geheimnis"`
	// Zaehler ist das zuletzt benutzte Zeitfenster, damit kein Code zweimal gilt.
	Zaehler int64    `json:"zaehler"`
	Notfall []string `json:"notfall"` // Hashes
}

// ohneHash ist die Fassung, die den Server verlassen darf.
func (b Benutzer) ohneHash() Benutzer {
	b.Hash, b.TOTP, b.Einmalcode = "", nil, b.TOTP != nil
	return b
}

type sitzung struct {
	Benutzer string    `json:"benutzer"`
	Bis      time.Time `json:"bis"`
}

const (
	sitzungDauer = 30 * 24 * time.Hour
	runden       = 600_000
	minPasswort  = 8
)

type kontenDatei struct {
	Benutzer []Benutzer `json:"benutzer"`
	// Schlüssel ist der Hash des Tokens. Wer die Datei liest, kann sich damit
	// nicht anmelden.
	Sitzungen map[string]sitzung `json:"sitzungen"`
	Zugaenge  []Zugang           `json:"zugaenge,omitempty"`
}

// Konten verwaltet Benutzer und Anmeldungen.
type Konten struct {
	pfad   string
	mu     sync.Mutex
	d      kontenDatei
	rechne sync.Mutex // Passwörter nacheinander prüfen, das kostet Rechenzeit
	jetzt  func() time.Time
	// stand ist die Fassung der Datei, die in d steht.
	stand os.FileInfo
	// neu sind Geheimnisse, die noch kein richtiger Code bestätigt hat.
	neu    map[string]neuesGeheimnis
	bremse map[string]codeBremse
}

type neuesGeheimnis struct {
	geheimnis string
	bis       time.Time
}

type codeBremse struct {
	zahl         int
	bis, zuletzt time.Time
}

func OeffneKonten(ordner string) (*Konten, error) {
	k := &Konten{pfad: filepath.Join(ordner, "benutzer.json"), jetzt: time.Now, neu: map[string]neuesGeheimnis{}, bremse: map[string]codeBremse{}}
	k.d.Sitzungen = map[string]sitzung{}
	return k, k.frisch()
}

// frisch liest die Datei neu, wenn sie jemand anderes geändert hat, etwa
// PasswortZuruecksetzen auf der Konsole. mu ist gehalten.
func (k *Konten) frisch() error {
	i, err := os.Stat(k.pfad)
	if errors.Is(err, os.ErrNotExist) || err == nil && k.stand != nil && i.ModTime().Equal(k.stand.ModTime()) && i.Size() == k.stand.Size() {
		return nil
	}
	if err != nil {
		return err
	}
	roh, err := os.ReadFile(k.pfad)
	if err != nil {
		return err
	}
	var d kontenDatei
	if err := json.Unmarshal(roh, &d); err != nil {
		return fmt.Errorf("%s: %w", k.pfad, err)
	}
	if d.Sitzungen == nil {
		d.Sitzungen = map[string]sitzung{}
	}
	k.d, k.stand = d, i
	return nil
}

// aendere arbeitet auf einer Kopie und übernimmt sie erst nach dem Sichern.
func (k *Konten) aendere(f func(d *kontenDatei) error) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.frisch(); err != nil {
		return err
	}
	roh, err := json.Marshal(k.d)
	if err != nil {
		return err
	}
	var neu kontenDatei
	if err := json.Unmarshal(roh, &neu); err != nil {
		return err
	}
	if neu.Sitzungen == nil {
		neu.Sitzungen = map[string]sitzung{}
	}
	if err := f(&neu); err != nil {
		return err
	}
	for t, s := range neu.Sitzungen {
		if time.Now().After(s.Bis) {
			delete(neu.Sitzungen, t)
		}
	}
	if roh, err = json.MarshalIndent(neu, "", "  "); err != nil {
		return err
	}
	if err := os.WriteFile(k.pfad+".neu", roh, 0o600); err != nil {
		return err
	}
	if err := os.Rename(k.pfad+".neu", k.pfad); err != nil {
		return err
	}
	k.d = neu
	k.stand, _ = os.Stat(k.pfad)
	return nil
}

// Zugang ist ein Schlüssel für Programme. Er darf so viel wie ein Admin, aber
// keine Konten, Schlüssel und Server verwalten. Mit NurLesen ändert er nichts.
type Zugang struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Hash     string    `json:"hash,omitempty"`
	NurLesen bool      `json:"nur_lesen"`
	Angelegt time.Time `json:"angelegt"`
	Zuletzt  time.Time `json:"zuletzt"`
}

const (
	zugangVorsatz = "dnsb_"
	maxZugaenge   = 50
)

func (k *Konten) Zugaenge() []Zugang {
	k.mu.Lock()
	defer k.mu.Unlock()
	aus := append([]Zugang{}, k.d.Zugaenge...)
	for i := range aus {
		aus[i].Hash = ""
	}
	return aus
}

// NeuerZugang liefert den Schlüssel im Klartext. Danach kennt ihn nur noch,
// wer ihn sich gemerkt hat.
func (k *Konten) NeuerZugang(name string, nurLesen bool) (string, error) {
	t := zugangVorsatz + rand.Text() + rand.Text()
	return t, k.aendere(func(d *kontenDatei) error {
		if len(d.Zugaenge) >= maxZugaenge {
			return falsch("Mehr als 50 Schlüssel sind nicht möglich. Entferne zuerst einen.")
		}
		d.Zugaenge = append(d.Zugaenge, Zugang{ID: einstellungen.NeueID(), Name: name, Hash: tokenHash(t), NurLesen: nurLesen, Angelegt: time.Now()})
		return nil
	})
}

func (k *Konten) EntferneZugang(id string) error {
	return k.aendere(func(d *kontenDatei) error {
		n := len(d.Zugaenge)
		d.Zugaenge = slices.DeleteFunc(d.Zugaenge, func(z Zugang) bool { return z.ID == id })
		if len(d.Zugaenge) == n {
			return errUnbekannt
		}
		return nil
	})
}

// Zugang prüft einen Schlüssel.
func (k *Konten) Zugang(token string) (Zugang, bool) {
	if !strings.HasPrefix(token, zugangVorsatz) {
		return Zugang{}, false
	}
	h := tokenHash(token)
	k.mu.Lock()
	i := slices.IndexFunc(k.d.Zugaenge, func(z Zugang) bool { return z.Hash == h })
	if i < 0 {
		k.mu.Unlock()
		return Zugang{}, false
	}
	z := k.d.Zugaenge[i]
	k.mu.Unlock()
	// Eine grobe Angabe genügt, sonst schriebe jede Anfrage auf die Platte.
	if time.Since(z.Zuletzt) > time.Hour {
		_ = k.aendere(func(d *kontenDatei) error {
			for i := range d.Zugaenge {
				if d.Zugaenge[i].ID == z.ID {
					d.Zugaenge[i].Zuletzt = time.Now()
				}
			}
			return nil
		})
	}
	return z, true
}

func (k *Konten) Leer() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.d.Benutzer) == 0
}

func (k *Konten) Alle() []Benutzer {
	k.mu.Lock()
	defer k.mu.Unlock()
	aus := make([]Benutzer, len(k.d.Benutzer))
	for i, b := range k.d.Benutzer {
		aus[i] = b.ohneHash()
	}
	return aus
}

func hashe(passwort string) (string, error) {
	salz := make([]byte, 16)
	if _, err := rand.Read(salz); err != nil {
		return "", err
	}
	h, err := pbkdf2.Key(sha256.New, passwort, salz, runden, 32)
	if err != nil {
		return "", err
	}
	e := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", runden, e(salz), e(h)), nil
}

func stimmt(hash, passwort string) bool {
	t := strings.Split(hash, "$")
	if len(t) != 4 || t[0] != "pbkdf2-sha256" {
		return false
	}
	n, err1 := strconv.Atoi(t[1])
	salz, err2 := base64.RawStdEncoding.DecodeString(t[2])
	soll, err3 := base64.RawStdEncoding.DecodeString(t[3])
	if err1 != nil || err2 != nil || err3 != nil || n < 1 {
		return false
	}
	ist, err := pbkdf2.Key(sha256.New, passwort, salz, n, len(soll))
	return err == nil && subtle.ConstantTimeCompare(ist, soll) == 1
}

// ersatzHash lässt unbekannte Namen genauso lange dauern wie bekannte.
var ersatzHash = sync.OnceValue(func() string { h, _ := hashe("kein Benutzer"); return h })

func tokenHash(t string) string {
	s := sha256.Sum256([]byte(t))
	return hex.EncodeToString(s[:])
}

// Pruefe vergleicht Name und Passwort.
func (k *Konten) Pruefe(name, passwort string) (Benutzer, bool) {
	k.mu.Lock()
	_ = k.frisch()
	b := Benutzer{Hash: ""}
	for _, x := range k.d.Benutzer {
		if strings.EqualFold(x.Name, strings.TrimSpace(name)) {
			b = x
		}
	}
	k.mu.Unlock()
	k.rechne.Lock()
	defer k.rechne.Unlock()
	if b.Hash == "" {
		stimmt(ersatzHash(), passwort)
		return Benutzer{}, false
	}
	return b, stimmt(b.Hash, passwort)
}

// Beginne eröffnet eine Sitzung und liefert das Token. Konten mit Einmalcode
// lehnt es ab, für die ist BeginneMitCode da.
func (k *Konten) Beginne(id string) (string, error) { return k.BeginneMitCode(id, "") }

// BeginneMitCode verbraucht den Code und eröffnet die Sitzung in einem Zug.
func (k *Konten) BeginneMitCode(id, code string) (string, error) {
	t := rand.Text() + rand.Text()
	return t, k.aendere(func(d *kontenDatei) error {
		b := d.benutzer(id)
		if b == nil {
			return errUnbekannt
		}
		if b.TOTP != nil {
			if err := k.loese(b, code); err != nil {
				return err
			}
		}
		d.Sitzungen[tokenHash(t)] = sitzung{id, time.Now().Add(sitzungDauer)}
		return nil
	})
}

func (k *Konten) Beende(token string) error {
	return k.aendere(func(d *kontenDatei) error {
		delete(d.Sitzungen, tokenHash(token))
		return nil
	})
}

// Wer liefert den Benutzer hinter einem Token mit seinen aktuellen Rechten.
func (k *Konten) Wer(token string) (Benutzer, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	_ = k.frisch()
	s, da := k.d.Sitzungen[tokenHash(token)]
	if !da || time.Now().After(s.Bis) {
		return Benutzer{}, false
	}
	for _, b := range k.d.Benutzer {
		if b.ID == s.Benutzer {
			return b.ohneHash(), true
		}
	}
	return Benutzer{}, false
}

func ohneSitzungen(d *kontenDatei, id, ausser string) {
	for t, s := range d.Sitzungen {
		if s.Benutzer == id && t != ausser {
			delete(d.Sitzungen, t)
		}
	}
}

func admins(d *kontenDatei) (n int) {
	for _, b := range d.Benutzer {
		if b.Rolle == Admin {
			n++
		}
	}
	return n
}

// ErsterAdmin legt genau einmal den ersten Benutzer an.
func (k *Konten) ErsterAdmin(name, passwort string) (Benutzer, error) {
	return k.Setze(Benutzer{Name: name, Rolle: Admin}, passwort, true)
}

// Setze legt einen Benutzer an oder ändert ihn. Ein leeres Passwort lässt das
// alte bestehen.
func (k *Konten) Setze(b Benutzer, passwort string, nurErster bool) (Benutzer, error) {
	b.Name = strings.TrimSpace(b.Name)
	if n := len([]rune(b.Name)); n == 0 || n > 60 {
		return b, falsch("Der Name fehlt oder ist zu lang.")
	}
	if !slices.Contains([]string{Admin, Eltern, Mitglied, Gast}, b.Rolle) {
		return b, falsch("Diese Rolle gibt es nicht.")
	}
	if b.Rolle != Eltern {
		b.Gruppen = nil
	}
	if b.Rolle != Mitglied {
		b.Geraete = nil
	}
	hash := ""
	if passwort != "" || b.ID == "" {
		if len([]rune(passwort)) < minPasswort {
			return b, falsch(fmt.Sprintf("Das Passwort braucht mindestens %d Zeichen.", minPasswort))
		}
		if len(passwort) > 1000 {
			return b, falsch("Das Passwort ist zu lang.")
		}
		k.rechne.Lock()
		h, err := hashe(passwort)
		k.rechne.Unlock()
		if err != nil {
			return b, err
		}
		hash = h
	}
	err := k.aendere(func(d *kontenDatei) error {
		if nurErster && len(d.Benutzer) > 0 {
			return fehler{409, "Der Server ist schon eingerichtet."}
		}
		for _, x := range d.Benutzer {
			if x.ID != b.ID && strings.EqualFold(x.Name, b.Name) {
				return falsch("Diesen Namen gibt es schon.")
			}
		}
		if b.ID == "" {
			b.ID, b.Hash = einstellungen.NeueID(), hash
			d.Benutzer = append(d.Benutzer, b)
			return nil
		}
		i := slices.IndexFunc(d.Benutzer, func(x Benutzer) bool { return x.ID == b.ID })
		if i < 0 {
			return errUnbekannt
		}
		b.Hash, b.TOTP = d.Benutzer[i].Hash, d.Benutzer[i].TOTP
		if hash != "" {
			b.Hash = hash
			ohneSitzungen(d, b.ID, "")
		}
		d.Benutzer[i] = b
		if admins(d) == 0 {
			return falsch("Mindestens ein Admin muss bleiben.")
		}
		return nil
	})
	return b.ohneHash(), err
}

// NeuesPasswort ändert das eigene Passwort. Andere Anmeldungen enden dabei.
func (k *Konten) NeuesPasswort(id, passwort, token string) error {
	if len([]rune(passwort)) < minPasswort || len(passwort) > 1000 {
		return falsch(fmt.Sprintf("Das Passwort braucht mindestens %d Zeichen.", minPasswort))
	}
	k.rechne.Lock()
	h, err := hashe(passwort)
	k.rechne.Unlock()
	if err != nil {
		return err
	}
	return k.aendere(func(d *kontenDatei) error {
		for i := range d.Benutzer {
			if d.Benutzer[i].ID == id {
				d.Benutzer[i].Hash = h
				ohneSitzungen(d, id, tokenHash(token))
				return nil
			}
		}
		return errUnbekannt
	})
}

func (k *Konten) Entferne(id string) error {
	return k.aendere(func(d *kontenDatei) error {
		n := len(d.Benutzer)
		d.Benutzer = slices.DeleteFunc(d.Benutzer, func(b Benutzer) bool { return b.ID == id })
		if len(d.Benutzer) == n {
			return errUnbekannt
		}
		if admins(d) == 0 {
			return falsch("Mindestens ein Admin muss bleiben.")
		}
		ohneSitzungen(d, id, "")
		return nil
	})
}

// benutzer liefert den Eintrag zum Ändern, nil gibt es nicht.
func (d *kontenDatei) benutzer(id string) *Benutzer {
	for i := range d.Benutzer {
		if d.Benutzer[i].ID == id {
			return &d.Benutzer[i]
		}
	}
	return nil
}

var (
	errCode     = fehler{http.StatusUnauthorized, "Der Einmalcode stimmt nicht oder wurde schon benutzt."}
	errOhneCode = falsch("Für dieses Konto ist kein Einmalcode eingerichtet.")
)

// loese prüft und verbraucht einen Einmal- oder Notfallcode. mu ist gehalten,
// Prüfen und Zählen lassen sich so nicht durch gleichzeitige Versuche umgehen.
// Gebremst wird je Konto: Wer hier ankommt, kennt schon das Passwort, und eine
// Bremse je Adresse ließe sich mit vielen Adressen aushebeln.
func (k *Konten) loese(b *Benutzer, code string) error {
	if einmalcode.Glatt(code) == "" {
		return fehler{http.StatusUnauthorized, "Für dieses Konto fehlt noch der Einmalcode."}
	}
	jetzt, v := k.jetzt(), k.bremse[b.ID]
	if jetzt.Before(v.bis) {
		return fehler{http.StatusTooManyRequests, fmt.Sprintf("Zu viele falsche Codes. Versuche es in %d Minuten noch einmal.", int(v.bis.Sub(jetzt).Minutes())+1)}
	}
	if z, ok := einmalcode.Pruefe(b.TOTP.Geheimnis, code, jetzt, b.TOTP.Zaehler); ok {
		b.TOTP.Zaehler = z
		delete(k.bremse, b.ID)
		return nil
	}
	if i := slices.Index(b.TOTP.Notfall, einmalcode.NotfallHash(code)); i >= 0 {
		b.TOTP.Notfall = slices.Delete(b.TOTP.Notfall, i, i+1)
		delete(k.bremse, b.ID)
		return nil
	}
	if jetzt.Sub(v.zuletzt) > 24*time.Hour {
		v = codeBremse{}
	}
	v.zahl, v.zuletzt = v.zahl+1, jetzt
	if v.zahl >= 5 {
		// Eine Minute, danach je Fehlversuch doppelt so lang, höchstens eine Stunde.
		v.bis = jetzt.Add(min(time.Minute<<min(v.zahl-5, 6), time.Hour))
	}
	k.bremse[b.ID] = v
	return errCode
}

// Einmalcode meldet, ob ein Konto einen Code verlangt und wie viele
// Notfallcodes noch übrig sind.
func (k *Konten) Einmalcode(id string) (an bool, notfall int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if b := k.d.benutzer(id); b != nil && b.TOTP != nil {
		return true, len(b.TOTP.Notfall)
	}
	return false, 0
}

// NeuerEinmalcode erzeugt ein Geheimnis. Es gilt erst, wenn
// BestaetigeEinmalcode einen richtigen Code dazu bekommt, und nur zehn Minuten.
func (k *Konten) NeuerEinmalcode(id string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	b := k.d.benutzer(id)
	if b == nil {
		return "", errUnbekannt
	}
	if b.TOTP != nil {
		return "", fehler{http.StatusConflict, "Der Einmalcode ist schon eingerichtet. Schalte ihn zuerst aus."}
	}
	g := einmalcode.Geheimnis()
	k.neu[id] = neuesGeheimnis{g, k.jetzt().Add(10 * time.Minute)}
	return g, nil
}

// BestaetigeEinmalcode schaltet den Einmalcode ein und liefert die
// Notfallcodes. Danach kennt sie nur noch, wer sie sich notiert hat.
func (k *Konten) BestaetigeEinmalcode(id, code string) ([]string, error) {
	var codes []string
	err := k.aendere(func(d *kontenDatei) error {
		b, n := d.benutzer(id), k.neu[id]
		if b == nil {
			return errUnbekannt
		}
		if b.TOTP != nil || n.geheimnis == "" || !k.jetzt().Before(n.bis) {
			return falsch("Das Einrichten ist abgelaufen. Beginne noch einmal von vorn.")
		}
		z, ok := einmalcode.Pruefe(n.geheimnis, code, k.jetzt(), 0)
		if !ok {
			return falsch("Der Code stimmt nicht. Prüfe, ob die Uhr am Handy und am Server richtig geht.")
		}
		delete(k.neu, id)
		b.TOTP = &totp{Geheimnis: n.geheimnis, Zaehler: z}
		codes = b.TOTP.neueNotfallcodes()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

func (t *totp) neueNotfallcodes() []string {
	codes := einmalcode.Notfallcodes()
	t.Notfall = nil
	for _, c := range codes {
		t.Notfall = append(t.Notfall, einmalcode.NotfallHash(c))
	}
	return codes
}

// mitCode ändert den zweiten Faktor, nachdem ein Code ihn bestätigt hat.
func (k *Konten) mitCode(id, code string, f func(*Benutzer)) error {
	return k.aendere(func(d *kontenDatei) error {
		b := d.benutzer(id)
		if b == nil {
			return errUnbekannt
		}
		if b.TOTP == nil {
			return errOhneCode
		}
		if err := k.loese(b, code); err != nil {
			return err
		}
		f(b)
		return nil
	})
}

// NeueNotfallcodes ersetzt alle bisherigen.
func (k *Konten) NeueNotfallcodes(id, code string) (codes []string, err error) {
	if err = k.mitCode(id, code, func(b *Benutzer) { codes = b.TOTP.neueNotfallcodes() }); err != nil {
		return nil, err
	}
	return codes, nil
}

// EinmalcodeAus schaltet den zweiten Faktor ab.
func (k *Konten) EinmalcodeAus(id, code string) error {
	return k.mitCode(id, code, func(b *Benutzer) { b.TOTP = nil })
}

// EinmalcodeZuruecksetzen ist für Admins, wenn jemand sein Handy verloren hat.
// Alle Anmeldungen des Kontos enden, das verlorene Handy hat vielleicht eine.
func (k *Konten) EinmalcodeZuruecksetzen(id string) error {
	return k.aendere(func(d *kontenDatei) error {
		b := d.benutzer(id)
		if b == nil {
			return errUnbekannt
		}
		if b.TOTP == nil {
			return errOhneCode
		}
		b.TOTP = nil
		delete(k.bremse, id)
		ohneSitzungen(d, id, "")
		return nil
	})
}

// PasswortZuruecksetzen ist der Notweg auf der Konsole. Es vergibt ein
// zufälliges Passwort, entfernt den Einmalcode und beendet die Anmeldungen des
// Kontos. Ein laufender Server bemerkt die geänderte Datei von selbst.
func PasswortZuruecksetzen(ordner, name string) (string, error) {
	k, err := OeffneKonten(ordner)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(k.d.Benutzer, func(b Benutzer) bool { return strings.EqualFold(b.Name, strings.TrimSpace(name)) })
	if i < 0 {
		var namen []string
		for _, b := range k.d.Benutzer {
			namen = append(namen, fmt.Sprintf("%s (%s)", b.Name, b.Rolle))
		}
		if len(namen) == 0 {
			return "", fmt.Errorf("in %s gibt es noch keine Konten", ordner)
		}
		return "", fmt.Errorf("das Konto %q gibt es nicht. Vorhanden: %s", name, strings.Join(namen, ", "))
	}
	passwort := rand.Text()[:16]
	b := &k.d.Benutzer[i]
	if b.Hash, err = hashe(passwort); err != nil {
		return "", err
	}
	b.TOTP = nil
	ohneSitzungen(&k.d, b.ID, "")
	roh, err := json.MarshalIndent(k.d, "", "  ")
	if err != nil {
		return "", err
	}
	return passwort, ueberschreibe(k.pfad, roh)
}

// ueberschreibe behält Besitzer und Rechte der Datei. Auf der Konsole arbeitet
// meist root, der Dienst könnte eine neue Datei von root nicht lesen. Bis alles
// geschrieben ist, liegt die alte Fassung daneben.
func ueberschreibe(pfad string, neu []byte) error {
	alt, err := os.ReadFile(pfad)
	if err != nil {
		return err
	}
	sicher := pfad + ".alt"
	if err := os.WriteFile(sicher, alt, 0o600); err != nil {
		return err
	}
	f, err := os.OpenFile(pfad, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return errors.Join(err, os.Remove(sicher))
	}
	_, err = f.Write(neu)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return fmt.Errorf("%w. Die alte Fassung liegt in %s", err, sicher)
	}
	return os.Remove(sicher)
}

// anmeldenMitCode prüft Name, Passwort und Einmalcode. Fehlt nur noch der Einmalcode, kommt
// {"code_noetig": true} zurück, und dieselbe Anfrage wird mit code wiederholt.
func (s *Server) anmeldenMitCode(a *anfrage) (any, error) {
	var x struct {
		Name     string `json:"name"`
		Passwort string `json:"passwort"`
		App      bool   `json:"app"`
		Code     string `json:"code"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	b, err := s.pruefePasswort(a, x.Name, x.Passwort)
	if err != nil {
		return nil, err
	}
	if an, _ := s.Konten.Einmalcode(b.ID); an && einmalcode.Glatt(x.Code) == "" {
		return map[string]bool{"code_noetig": true}, nil
	}
	t, err := s.Konten.BeginneMitCode(b.ID, x.Code)
	if err != nil {
		return nil, err
	}
	return s.gibSitzung(a, b, t, x.App), nil
}

// gibSitzung übergibt das Token: der App im Text, dem Browser als Cookie.
func (s *Server) gibSitzung(a *anfrage, b Benutzer, token string, app bool) any {
	aus := map[string]any{"name": b.Name, "rolle": b.Rolle}
	if app {
		aus["token"] = token // Die App hat keinen Cookie-Speicher und schickt es selbst mit.
		return aus
	}
	http.SetCookie(a.w, &http.Cookie{Name: cookie, Value: token, Path: "/", MaxAge: int(sitzungDauer.Seconds()), HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: a.TLS != nil})
	return aus
}

type codeAnfrage struct {
	Passwort string `json:"passwort"`
	Code     string `json:"code"`
}

// bestaetigt liest die Anfrage und prüft das eigene Passwort. Eine offen
// gelassene Sitzung reicht so nicht, um den zweiten Faktor zu ändern.
func (s *Server) bestaetigt(a *anfrage) (x codeAnfrage, err error) {
	if err := a.lies(&x); err != nil {
		return x, err
	}
	a.w.Header().Set("Cache-Control", "no-store")
	if _, err := s.pruefePasswort(a, a.b.Name, x.Passwort); err != nil {
		return x, imKonto(err, "Das Passwort stimmt nicht.")
	}
	return x, nil
}

// imKonto macht aus 401 eine 400. Mit 401 meldet sich die Oberfläche ab.
func imKonto(err error, text string) error {
	var f fehler
	if errors.As(err, &f) && f.Status == http.StatusUnauthorized {
		if text == "" {
			text = f.Text
		}
		return falsch(text)
	}
	return err
}

func (s *Server) einmalcodeStand(a *anfrage) (any, error) {
	an, n := s.Konten.Einmalcode(a.b.ID)
	return map[string]any{"an": an, "notfallcodes": n}, nil
}

func (s *Server) einmalcodeNeu(a *anfrage) (any, error) {
	if _, err := s.bestaetigt(a); err != nil {
		return nil, err
	}
	g, err := s.Konten.NeuerEinmalcode(a.b.ID)
	if err != nil {
		return nil, err
	}
	// Jeder Server hat eigene Konten. Der Name hilft, sie in der App zu
	// unterscheiden.
	konto, host := a.b.Name, a.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host != "" && !strings.Contains(host, ":") {
		konto += "@" + host
	}
	adr := einmalcode.Adresse("Zeronado", konto, g)
	qr, err := einmalcode.QR(adr)
	if err != nil {
		return nil, err
	}
	return map[string]string{"geheimnis": g, "adresse": adr, "qr": qr}, nil
}

func (s *Server) einmalcodeBestaetigen(a *anfrage) (any, error) {
	var x struct {
		Code string `json:"code"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	a.w.Header().Set("Cache-Control", "no-store")
	codes, err := s.Konten.BestaetigeEinmalcode(a.b.ID, x.Code)
	if err != nil {
		return nil, err
	}
	return map[string]any{"notfallcodes": codes}, nil
}

func (s *Server) einmalcodeNotfall(a *anfrage) (any, error) {
	x, err := s.bestaetigt(a)
	if err != nil {
		return nil, err
	}
	codes, err := s.Konten.NeueNotfallcodes(a.b.ID, x.Code)
	if err != nil {
		return nil, imKonto(err, "")
	}
	return map[string]any{"notfallcodes": codes}, nil
}

func (s *Server) einmalcodeAus(a *anfrage) (any, error) {
	x, err := s.bestaetigt(a)
	if err != nil {
		return nil, err
	}
	return nil, imKonto(s.Konten.EinmalcodeAus(a.b.ID, x.Code), "")
}

func (s *Server) einmalcodeZuruecksetzen(a *anfrage) (any, error) {
	id := a.PathValue("id")
	if id == a.b.ID {
		return nil, falsch("Deinen eigenen Einmalcode schaltest du mit Passwort und Code aus.")
	}
	return nil, s.Konten.EinmalcodeZuruecksetzen(id)
}
