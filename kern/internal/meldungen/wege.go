package meldungen

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"dnsblocker/internal/meldungen/vorgaben"
)

// spaeter ist ein Fehler, bei dem ein neuer Versuch lohnt.
type spaeter struct{ Fehler }

// geheimnis gilt nur für das Ziel, für das es eingetragen wurde.
type geheimnis struct {
	Wert string `json:"wert"`
	Ziel string `json:"ziel"`
}

type geheimnisse struct {
	pfad string
	mu   sync.Mutex
	m    map[string]geheimnis
}

func (g *geheimnisse) oeffne(pfad string) error {
	g.pfad = pfad
	if err := lies(pfad, &g.m); err != nil {
		return err
	}
	if g.m == nil {
		g.m = map[string]geheimnis{}
	}
	return nil
}

func (g *geheimnisse) hat(weg string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.m[weg].Wert != ""
}

// fuer gibt das Geheimnis nur für sein eigenes Ziel heraus.
func (g *geheimnisse) fuer(weg, ziel string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	x := g.m[weg]
	if x.Wert != "" && x.Ziel != ziel {
		return "", Fehler("Die Adresse hat sich geändert. Trage das Geheimnis dafür neu ein.")
	}
	return x.Wert, nil
}

// setze sichert erst und übernimmt dann. mu ist gehalten.
func (g *geheimnisse) setze(neu map[string]geheimnis) error {
	roh, err := json.Marshal(neu)
	if err != nil {
		return err
	}
	if err := schreibe(g.pfad, roh); err != nil {
		return err
	}
	g.m = neu
	return nil
}

func (g *geheimnisse) entferne(weg func(string) bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	neu := maps.Clone(g.m)
	maps.DeleteFunc(neu, func(w string, _ geheimnis) bool { return weg(w) })
	if len(neu) == len(g.m) {
		return nil
	}
	return g.setze(neu)
}

func postfach(m vorgaben.MailWeg) string {
	return strings.ToLower(net.JoinHostPort(m.Server, strconv.Itoa(m.Port)))
}

// SetzeGeheimnis hinterlegt Token oder Passwort für die gerade eingestellte
// Adresse, leer entfernt es. Zurückgegeben wird es nie.
func (d *Dienst) SetzeGeheimnis(weg, wert string) error {
	e, ziel, adresse := d.einst(), "", ""
	switch weg {
	case vorgaben.Ntfy:
		adresse = e.Ntfy.Adresse
	case vorgaben.Webhook:
		adresse = e.Webhook.Adresse
	case vorgaben.Mail:
		if e.Mail.Server != "" {
			ziel = postfach(e.Mail)
		}
	default:
		r, da := e.Vorwarnung.Finde(weg)
		if !da {
			return Fehler("Diesen Versandweg gibt es nicht.")
		}
		adresse = r.Adresse
	}
	if weg != vorgaben.Mail {
		if u, err := vorgaben.Adresse(adresse); err == nil {
			ziel = vorgaben.Herkunft(u)
		}
		wert = strings.TrimSpace(wert)
	}
	if len(wert) > 1000 || strings.ContainsFunc(wert, func(r rune) bool { return r < ' ' || r == 127 }) {
		return Fehler("Das Geheimnis ist ungültig.")
	}
	if wert != "" && ziel == "" {
		return Fehler("Trage zuerst die Adresse ein und sichere sie.")
	}
	g := &d.geheim
	g.mu.Lock()
	defer g.mu.Unlock()
	neu := maps.Clone(g.m)
	delete(neu, weg)
	if wert != "" {
		neu[weg] = geheimnis{wert, ziel}
	}
	return g.setze(neu)
}

// postweg hält, was beim Verbinden nötig ist. wurzeln setzen nur Tests.
type postweg struct {
	client  *http.Client
	wurzeln *x509.CertPool
}

func neuerPostweg() *postweg {
	return &postweg{client: &http.Client{
		Timeout: 15 * time.Second,
		// Ohne Proxy aus der Umgebung und ohne Umleitungen. Beides könnte das
		// Token zu einem fremden Server tragen.
		Transport:     &http.Transport{DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext, TLSHandshakeTimeout: 10 * time.Second, ForceAttemptHTTP2: true, MaxIdleConns: 4, IdleConnTimeout: time.Minute},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (d *Dienst) poste(ctx context.Context, weg, adresse string, inhalt any) error {
	u, err := vorgaben.Adresse(adresse)
	if err != nil {
		return Fehler("Die Adresse ist ungültig.")
	}
	g, err := d.geheim.fuer(weg, vorgaben.Herkunft(u))
	if err != nil {
		return err
	}
	if strings.Contains(adresse, vorgaben.Platzhalter) {
		if g == "" {
			return Fehler("In der Adresse steht " + vorgaben.Platzhalter + ", aber es ist kein Geheimnis hinterlegt.")
		}
		adresse = strings.ReplaceAll(adresse, vorgaben.Platzhalter, strings.ReplaceAll(url.QueryEscape(g), "+", "%20"))
		g = ""
	}
	roh, err := json.Marshal(inhalt)
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, adresse, bytes.NewReader(roh))
	if err != nil {
		return Fehler("Die Adresse ist ungültig.")
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", "zeronado")
	if g != "" {
		r.Header.Set("Authorization", "Bearer "+g)
	}
	a, err := d.post.client.Do(r)
	if err != nil {
		// Der Fehlertext von Go enthält die Adresse samt Geheimnis.
		var z *tls.CertificateVerificationError
		if errors.As(err, &z) {
			return Fehler("Das Zertifikat des Servers ist nicht vertrauenswürdig.")
		}
		return spaeter{"Der Server ist nicht erreichbar."}
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(a.Body, 64<<10))
	_ = a.Body.Close()
	switch n := a.StatusCode; {
	case n >= 200 && n < 300:
		return nil
	case n >= 300 && n < 400:
		return Fehler("Die Adresse leitet weiter. Trage die endgültige Adresse ein.")
	case n == 401 || n == 403:
		return Fehler("Der Server nimmt das Geheimnis nicht an.")
	case n == 404:
		return Fehler("Unter dieser Adresse nimmt der Server nichts an.")
	case n == 408 || n == 425 || n == 429 || n >= 500:
		return spaeter{Fehler(fmt.Sprintf("Der Server nimmt gerade nichts an (%d).", n))}
	default:
		return Fehler(fmt.Sprintf("Der Server lehnt die Nachricht ab (%d).", n))
	}
}

// ntfy macht aus mehr als 4096 Bytes einen Anhang.
const ntfyGrenze = 3900

func kuerzeBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

func (d *Dienst) ntfy(ctx context.Context, weg, adresse, thema string, wichtig int, n Nachricht) error {
	if thema == "" {
		return Fehler("Es fehlt noch das Thema.")
	}
	return d.poste(ctx, weg, adresse, map[string]any{"topic": thema, "title": n.Titel, "message": kuerzeBytes(n.Text, ntfyGrenze), "priority": wichtig})
}

// webhookInhalt ist das JSON für andere Programme. Art ist eine der Arten,
// "wochenbericht" oder "test".
type webhookInhalt struct {
	Art    string    `json:"art"`
	Titel  string    `json:"titel"`
	Text   string    `json:"text"`
	Zeit   time.Time `json:"zeit"`
	Geraet string    `json:"geraet"`
	Name   string    `json:"name"`
	Anzahl int       `json:"anzahl"`
	Domain string    `json:"domain,omitempty"`
}

func (d *Dienst) webhook(ctx context.Context, e *vorgaben.Einstellungen, s *sendung, n Nachricht, jetzt time.Time) error {
	x := webhookInhalt{Art: "wochenbericht", Titel: n.Titel, Text: n.Text, Zeit: jetzt, Anzahl: 1}
	if y := s.Ereignis; y != nil {
		x.Art, x.Zeit, x.Geraet, x.Name, x.Anzahl = y.Art, y.Zeit, y.Geraet, y.Name, 1+s.Weitere
		if e.MitDomains {
			x.Domain = y.Domain
		}
	} else if s.Zeit.IsZero() {
		x.Art = "test"
	}
	return d.poste(ctx, vorgaben.Webhook, e.Webhook.Adresse, x)
}

// maile verschickt nur verschlüsselt.
func (d *Dienst) maile(ctx context.Context, m vorgaben.MailWeg, n Nachricht, jetzt time.Time) error {
	if m.Server == "" || m.Von == "" || len(m.Empfaenger) == 0 {
		return Fehler("Es fehlen noch Server, Absender oder Empfänger.")
	}
	passwort, err := d.geheim.fuer(vorgaben.Mail, postfach(m))
	if err != nil {
		return err
	}
	if m.Benutzer != "" && passwort == "" {
		return Fehler("Für das Postfach ist kein Passwort hinterlegt.")
	}
	brief, von, an, err := brief(m, n, jetzt)
	if err != nil {
		return err
	}
	leitung, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", postfach(m))
	if err != nil {
		return spaeter{"Der Mailserver ist nicht erreichbar."}
	}
	defer leitung.Close()
	defer context.AfterFunc(ctx, func() { _ = leitung.Close() })()
	_ = leitung.SetDeadline(time.Now().Add(sendeGrenze))
	t := &tls.Config{ServerName: m.Server, RootCAs: d.post.wurzeln, MinVersion: tls.VersionTLS12}
	if m.Sicherheit == vorgaben.TLS {
		leitung = tls.Client(leitung, t)
	}
	c, err := smtp.NewClient(leitung, m.Server)
	if err != nil {
		return mailFehler(err)
	}
	if m.Sicherheit != vorgaben.TLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return Fehler("Der Mailserver bietet keine Verschlüsselung an.")
		}
		if err := c.StartTLS(t); err != nil {
			return mailFehler(err)
		}
	}
	if m.Benutzer != "" {
		if err := c.Auth(smtp.PlainAuth("", m.Benutzer, passwort, m.Server)); err != nil {
			var x *textproto.Error
			if errors.As(err, &x) && x.Code >= 500 {
				return Fehler("Der Mailserver nimmt Benutzer oder Passwort nicht an.")
			}
			return mailFehler(err)
		}
	}
	if err := c.Mail(von); err != nil {
		return mailFehler(err)
	}
	for _, a := range an {
		if err := c.Rcpt(a); err != nil {
			return mailFehler(err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return mailFehler(err)
	}
	if _, err := w.Write(brief); err != nil {
		return mailFehler(err)
	}
	if err := w.Close(); err != nil {
		return mailFehler(err)
	}
	_ = c.Quit() // angenommen ist die Nachricht schon
	return nil
}

func mailFehler(err error) error {
	var x *textproto.Error
	var z *tls.CertificateVerificationError
	switch {
	case errors.As(err, &z):
		return Fehler("Das Zertifikat des Mailservers ist nicht vertrauenswürdig.")
	case errors.As(err, &x) && x.Code >= 500:
		return Fehler(fmt.Sprintf("Der Mailserver lehnt die Nachricht ab (%d).", x.Code))
	case errors.As(err, &x):
		return spaeter{Fehler(fmt.Sprintf("Der Mailserver nimmt gerade nichts an (%d).", x.Code))}
	}
	return spaeter{"Die Verbindung zum Mailserver ist abgebrochen."}
}

// brief baut die E-Mail samt Kopfzeilen.
func brief(m vorgaben.MailWeg, n Nachricht, jetzt time.Time) (roh []byte, von string, an []string, err error) {
	absender, err := mail.ParseAddress(m.Von)
	if err != nil {
		return nil, "", nil, Fehler("Die Absenderadresse ist ungültig.")
	}
	namen := []string{}
	for _, e := range m.Empfaenger {
		a, err := mail.ParseAddress(e)
		if err != nil {
			return nil, "", nil, Fehler("Eine Empfängeradresse ist ungültig.")
		}
		an, namen = append(an, a.Address), append(namen, a.String())
	}
	_, domain, _ := strings.Cut(absender.Address, "@")
	var b bytes.Buffer
	kopf := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	kopf("From", absender.String())
	kopf("To", strings.Join(namen, ",\r\n "))
	kopf("Subject", mime.QEncoding.Encode("utf-8", sauber(n.Titel, 150)))
	kopf("Date", jetzt.Format(time.RFC1123Z))
	kopf("Message-ID", "<"+rand.Text()+"@"+domain+">")
	kopf("Auto-Submitted", "auto-generated")
	kopf("MIME-Version", "1.0")
	teil := func(w io.Writer, s string) error {
		q := quotedprintable.NewWriter(w)
		if _, err := q.Write([]byte(strings.ReplaceAll(s, "\n", "\r\n") + "\r\n")); err != nil {
			return err
		}
		return q.Close()
	}
	const klartext, html = "text/plain; charset=utf-8", "text/html; charset=utf-8"
	if n.HTML == "" {
		kopf("Content-Type", klartext)
		kopf("Content-Transfer-Encoding", "quoted-printable")
		b.WriteString("\r\n")
		return b.Bytes(), absender.Address, an, errors.Join(teil(&b, n.Text))
	}
	w := multipart.NewWriter(&b)
	kopf("Content-Type", `multipart/alternative; boundary="`+w.Boundary()+`"`)
	b.WriteString("\r\n")
	for _, x := range [][2]string{{klartext, n.Text}, {html, n.HTML}} {
		p, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {x[0]}, "Content-Transfer-Encoding": {"quoted-printable"}})
		if err != nil {
			return nil, "", nil, err
		}
		if err := teil(p, x[1]); err != nil {
			return nil, "", nil, err
		}
	}
	err = w.Close()
	return b.Bytes(), absender.Address, an, err
}
