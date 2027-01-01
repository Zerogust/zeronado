// Package vorgaben beschreibt die Einstellungen der Meldungen. Es hängt von
// nichts ab, damit das Paket einstellungen es einbinden kann.
package vorgaben

import (
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Arten von Meldungen.
const (
	NeuesGeraet = "neues_geraet"
	Umgehung    = "umgehung"
	Wunsch      = "wunsch" // Bitte um Freigabe oder Zeit
	Zeit        = "zeit"   // Zeitkonto aufgebraucht
	Aufloesung  = "aufloesung"
	Server      = "server"
	Liste       = "liste"
	Auffaellig  = "auffaellig" // Fund des Geräte-Wächters
	Sicherung   = "sicherung"
	Fassung     = "fassung" // neue Programmfassung, meldet noch niemand
)

// Art beschreibt eine Art für die Oberfläche.
type Art struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Pause: So lange geht zur selben Art und zum selben Gerät nichts Neues
	// hinaus. Was dazwischen kommt, folgt danach zusammengefasst.
	Pause time.Duration `json:"-"`
}

var Arten = []Art{
	{NeuesGeraet, "Neues Gerät im Netz", time.Hour},
	{Umgehung, "Umgehungsversuch", 6 * time.Hour},
	{Wunsch, "Bitte um Freigabe oder Zeit", 2 * time.Minute},
	{Zeit, "Zeit aufgebraucht", 10 * time.Minute},
	{Aufloesung, "Auflösung gestört oder wieder da", 10 * time.Minute},
	{Server, "Anderer Server nicht erreichbar", 10 * time.Minute},
	{Liste, "Liste lässt sich nicht laden", 6 * time.Hour},
	{Auffaellig, "Auffälliges Gerät", time.Hour},
	{Sicherung, "Sicherung klappt nicht", 6 * time.Hour},
	{Fassung, "Neue Programmfassung", 24 * time.Hour},
}

// Versandwege.
const (
	Ntfy    = "ntfy"
	Webhook = "webhook"
	Mail    = "mail"
)

var Wege = []string{Ntfy, Webhook, Mail}

// Platzhalter steht in der Webhook-Adresse dort, wo das Geheimnis hingehört.
const Platzhalter = "{geheim}"

type Einstellungen struct {
	// Aus nennt abgeschaltete Arten. Neue Arten sind so von allein an.
	Aus  []string `json:"aus"`
	Ruhe Ruhe     `json:"ruhe"`
	// MitDomains: Auch angefragte Domains dürfen das Haus verlassen.
	MitDomains bool       `json:"mit_domains"`
	Ntfy       NtfyWeg    `json:"ntfy"`
	Webhook    WebhookWeg `json:"webhook"`
	Mail       MailWeg    `json:"mail"`
	Bericht    Plan       `json:"bericht"`
	Vorwarnung Vorwarnung `json:"vorwarnung"`
}

// Ruhe hält den Versand zurück. Der Wochenbericht hat seine eigene Uhrzeit.
type Ruhe struct {
	An  bool   `json:"an"`
	Von string `json:"von"`
	Bis string `json:"bis"`
}

type NtfyWeg struct {
	An      bool   `json:"an"`
	Adresse string `json:"adresse"`
	Thema   string `json:"thema"`
}

// WebhookWeg: Ohne Platzhalter geht das Geheimnis als Bearer-Token mit.
type WebhookWeg struct {
	An      bool   `json:"an"`
	Adresse string `json:"adresse"`
}

type MailWeg struct {
	An     bool   `json:"an"`
	Server string `json:"server"`
	Port   int    `json:"port"`
	// Sicherheit ist tls (meist Port 465) oder starttls (meist 587).
	Sicherheit string   `json:"sicherheit"`
	Benutzer   string   `json:"benutzer"`
	Von        string   `json:"von"`
	Empfaenger []string `json:"empfaenger"`
}

const (
	TLS      = "tls"
	STARTTLS = "starttls"
)

// Plan für den Wochenbericht.
type Plan struct {
	An      bool   `json:"an"`
	Tag     int    `json:"tag"` // 0 ist Montag
	Uhrzeit string `json:"uhrzeit"`
	// Ziele wie bei den Regeln: "g:<Gruppe>" oder "d:<Gerät>".
	Ziele []string `json:"ziele"`
}

// Vorgabe: Gesammelt wird alles, verschickt nichts.
func Vorgabe() Einstellungen {
	return Einstellungen{
		Aus:     []string{},
		Ruhe:    Ruhe{Von: "22:00", Bis: "07:00"},
		Ntfy:    NtfyWeg{Adresse: "https://ntfy.sh"},
		Mail:    MailWeg{Port: 465, Sicherheit: TLS, Empfaenger: []string{}},
		Bericht: Plan{Uhrzeit: "07:00", Ziele: []string{}},

		Vorwarnung: Vorwarnung{Schwellen: []int{10}, Empfaenger: []Empfaenger{}},
	}
}

func uhr(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	return t.Hour()*60 + t.Minute(), err == nil
}

// Gilt meldet, ob gerade Ruhezeit ist, auch über Mitternacht.
func (r Ruhe) Gilt(jetzt time.Time) bool {
	von, ok1 := uhr(r.Von)
	bis, ok2 := uhr(r.Bis)
	if !r.An || !ok1 || !ok2 {
		return false
	}
	m := jetzt.Hour()*60 + jetzt.Minute()
	if von < bis {
		return m >= von && m < bis
	}
	return m >= von || m < bis
}

// Letzter ist der jüngste geplante Zeitpunkt, der nicht in der Zukunft liegt.
func (p Plan) Letzter(jetzt time.Time) time.Time {
	m, _ := uhr(p.Uhrzeit)
	zurueck := (int(jetzt.Weekday())+6)%7 - p.Tag
	t := time.Date(jetzt.Year(), jetzt.Month(), jetzt.Day()-zurueck, m/60, m%60, 0, 0, jetzt.Location())
	if t.After(jetzt) {
		t = time.Date(t.Year(), t.Month(), t.Day()-7, m/60, m%60, 0, 0, jetzt.Location())
	}
	return t
}

// Adresse prüft und zerlegt eine Web-Adresse.
func Adresse(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || strings.ContainsAny(u.Host, "{}") {
		return nil, errors.New("die Adresse muss mit https:// oder http:// beginnen und darf keine Zugangsdaten enthalten")
	}
	return u, nil
}

// Herkunft ist Schema, Host und Port. Ein Geheimnis gilt nur dafür.
func Herkunft(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"https": "443", "http": "80"}[u.Scheme]
	}
	return u.Scheme + "://" + strings.ToLower(net.JoinHostPort(u.Hostname(), port))
}

var thema = regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`)

// Pruefe meldet alle Fehler auf einmal. Halb Ausgefülltes stört nur, wenn der
// Weg eingeschaltet ist.
func (e *Einstellungen) Pruefe() error {
	var f []error
	add := func(s string, a ...any) { f = append(f, fmt.Errorf(s, a...)) }
	for _, a := range e.Aus {
		if !slices.ContainsFunc(Arten, func(x Art) bool { return x.ID == a }) {
			add("Meldungen: Die Art %q gibt es nicht", a)
		}
	}
	_, ok1 := uhr(e.Ruhe.Von)
	_, ok2 := uhr(e.Ruhe.Bis)
	if !ok1 || !ok2 || e.Ruhe.An && e.Ruhe.Von == e.Ruhe.Bis {
		add("Meldungen: Die Ruhezeit braucht zwei verschiedene Uhrzeiten, zum Beispiel 22:00 und 07:00")
	}
	pruefeNtfy("ntfy", e.Ntfy, add)
	pruefeWebhook("Webhook", e.Webhook, add)
	e.Mail.pruefe(add)
	e.pruefeVorwarnung(add)
	if _, ok := uhr(e.Bericht.Uhrzeit); !ok || e.Bericht.Tag < 0 || e.Bericht.Tag > 6 {
		add("Wochenbericht: Wochentag oder Uhrzeit ist ungültig")
	}
	return errors.Join(f...)
}

func pruefeNtfy(wo string, n NtfyWeg, add func(string, ...any)) {
	if n.An || n.Adresse != "" {
		if u, err := Adresse(n.Adresse); err != nil {
			add("%s: %w", wo, err)
		} else if strings.Trim(u.Path, "/") != "" || u.RawQuery != "" {
			add("%s: Trage nur die Adresse des Servers ein, das Thema kommt in ein eigenes Feld", wo)
		}
	}
	if (n.An || n.Thema != "") && !thema.MatchString(n.Thema) {
		add("%s: Das Thema darf nur aus höchstens 64 Buchstaben ohne Umlaute, Ziffern, - und _ bestehen", wo)
	}
}

func pruefeWebhook(wo string, w WebhookWeg, add func(string, ...any)) {
	if w.An || w.Adresse != "" {
		if _, err := Adresse(w.Adresse); err != nil {
			add("%s: %w", wo, err)
		}
	}
}

func (m *MailWeg) pruefe(add func(string, ...any)) {
	if m.Sicherheit != TLS && m.Sicherheit != STARTTLS {
		add("E-Mail: Die Verschlüsselung %q gibt es nicht", m.Sicherheit)
	}
	if m.Port < 1 || m.Port > 65535 {
		add("E-Mail: Der Port ist ungültig")
	}
	if m.An && (m.Server == "" || m.Von == "" || len(m.Empfaenger) == 0) {
		add("E-Mail: Es fehlen noch Server, Absender oder Empfänger")
	}
	if strings.ContainsAny(m.Server, " /:@\r\n") {
		add("E-Mail: Beim Server steht nur der Name, zum Beispiel mail.beispiel.de")
	}
	if len(m.Empfaenger) > 10 {
		add("E-Mail: Mehr als 10 Empfänger sind nicht möglich")
	}
	l := slices.Clone(m.Empfaenger)
	if m.Von != "" {
		l = append(l, m.Von)
	}
	for _, a := range l {
		if _, err := mail.ParseAddress(a); err != nil {
			add("E-Mail: Die Adresse %q ist ungültig", a)
		}
	}
}
