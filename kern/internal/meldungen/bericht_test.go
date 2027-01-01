package meldungen

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/http/httptest"
	"net/mail"
	"strings"
	"testing"
	"time"

	"dnsblocker/internal/meldungen/vorgaben"
	"dnsblocker/internal/statistik"
)

func auswertung(erster uint32) *statistik.Auswertung {
	a := &statistik.Auswertung{Geraete: map[string]*statistik.Werte{}}
	for _, id := range []string{"mia", "tab", "fremd"} {
		w := &statistik.Werte{Abschnitte: make([]statistik.Zelle, BerichtTage), Domains: map[string][2]uint32{"geheim.example": {5, 1}}}
		for i := range w.Abschnitte {
			w.Abschnitte[i] = statistik.Zelle{W: [5]uint32{10, 0, 90}, Kat: map[string]uint32{"Streaming": 5, "Spiele": 7}}
		}
		w.Abschnitte[0].W = [5]uint32{0, erster}
		w.Abschnitte[14].W = [5]uint32{0, 9999} // heute zählt nicht
		a.Geraete[id] = w
	}
	return a
}

func TestBerichtInhalt(t *testing.T) {
	t.Parallel()
	ziele := func(id string) []string {
		return map[string][]string{"mia": {"d:mia", "g:kinder"}, "tab": {"g:kinder"}}[id]
	}
	w, v := Zaehle(auswertung(50), ziele)
	if len(w) != 2 || w["g:kinder"].Anfragen != 1400 || w["g:kinder"].Blockiert != 140 || w["d:mia"].Kategorien["Spiele"] != 49 || v["d:mia"].Anfragen != 650 {
		t.Fatalf("%+v %+v", w, v)
	}
	if _, v := Zaehle(auswertung(0), ziele); len(v) != 0 {
		t.Error("unvollständige Vorwoche verglichen")
	}
	boese := `<script>alert(1)</script> & "Mia"`
	n, err := Wochenbericht(time.Date(2027, 1, 4, 7, 0, 0, 0, time.Local), []Person{
		{Name: boese, Woche: w["g:kinder"], Vorwoche: v["g:kinder"], Konten: []Konto{
			{Name: "Video <b>", Woche: [7]int{60, 60, 5}, Vorwoche: [7]int{30, 30}}, {Name: "Neu", Woche: [7]int{45}}}},
		{Name: "Tom"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Anfragen: 1.400 (100 mehr als in der Vorwoche)", "Blockiert: 140 (10 % der Anfragen)", "Zeit für Video <b>: 2 Std. 5 Min. (1 Std. 5 Min. mehr als in der Vorwoche)", "Zeit für Neu: 45 Min.\n", "Am häufigsten: Spiele, Streaming", "Tom\nAnfragen: 0\n"} {
		if !strings.Contains(n.Text, s) {
			t.Errorf("fehlt: %s\n%s", s, n.Text)
		}
	}
	if n.Titel != "Wochenbericht 28.12. bis 03.01.2027" {
		t.Error(n.Titel)
	}
	if strings.Contains(n.HTML, "<script") || strings.Contains(n.HTML, "<b>") || !strings.Contains(n.HTML, "&lt;script&gt;alert(1)&lt;/script&gt; &amp; &#34;Mia&#34;") {
		t.Error(n.HTML)
	}
	if strings.Contains(n.Text+n.HTML, "example") {
		t.Error("Domain im Bericht")
	}
}

func TestWochenplan(t *testing.T) {
	t.Parallel()
	s, p := neuePost(t), neu(t) // Mittwoch, 30.12.2026, 12:00
	p.hook(s)
	p.e.Ruhe = vorgaben.Ruhe{An: true, Von: "00:00", Bis: "23:59"} // gilt für den Bericht nicht
	verbinde := func() {
		p.Bericht = func(time.Time) (Nachricht, bool) { return Nachricht{Titel: "Woche", Text: "x"}, true }
	}
	verbinde()
	auf := func(tag, stunde int) {
		p.uhr = time.Date(2026, 12, tag, stunde, 0, 0, 0, time.Local)
		p.schritt(0)
	}
	p.e.Bericht = vorgaben.Plan{An: true, Tag: 2, Uhrzeit: "07:00"}
	auf(30, 13) // heute 07:00 ist schon vorbei
	p.will(s, 0)
	p.e.Bericht.Tag = 0
	auf(30, 14)
	auf(35, 6) // Montag, 4. Januar
	p.will(s, 0)
	auf(35, 7)
	p.will(s, 1)
	p.starte()
	verbinde()
	auf(35, 8)
	p.will(s, 1)
	p.e.Bericht.Tag = 3 // neuer Tag, aber diese Woche war schon einer
	auf(35, 9)
	auf(38, 8)
	p.will(s, 1)
	auf(45, 8)
	p.will(s, 2)
	auf(54, 8) // zwei Tage zu spät, dann entfällt er
	p.will(s, 2)
	auf(59, 20) // am selben Tag wird er nachgeholt
	p.will(s, 3)
	if s.inhalt[2]["art"] != "wochenbericht" {
		t.Errorf("%v", s.inhalt[2])
	}
	for _, x := range []struct{ tag, soll int }{{0, 28}, {2, 30}, {3, 24}, {6, 27}} {
		if l := (vorgaben.Plan{Tag: x.tag, Uhrzeit: "07:00"}).Letzter(time.Date(2026, 12, 30, 7, 0, 0, 0, time.Local)); l.Day() != x.soll {
			t.Errorf("Tag %d: %s", x.tag, l)
		}
	}
}

// mailserver nimmt genau eine Sitzung an und liefert, was ankam.
func mailserver(t *testing.T, implizit, kannTLS bool, rcpt string) (port int, wurzeln *x509.CertPool, aus chan string) {
	h := httptest.NewUnstartedServer(nil)
	h.StartTLS()
	cfg := &tls.Config{Certificates: h.TLS.Certificates}
	wurzeln = x509.NewCertPool()
	wurzeln.AddCert(h.Certificate())
	h.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	aus = make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		sicher := implizit
		if implizit {
			c = tls.Server(c, cfg)
		}
		r := bufio.NewReader(c)
		sag := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
		sag("220 test")
		var alles strings.Builder
		defer func() { aus <- alles.String() }()
		for {
			z, err := r.ReadString('\n')
			if err != nil {
				return
			}
			alles.WriteString(z)
			switch f := strings.ToUpper(strings.Fields(z + " x")[0]); f {
			case "EHLO":
				if kannTLS && !sicher {
					sag("250-test\r\n250 STARTTLS")
				} else {
					sag("250-test\r\n250 AUTH PLAIN")
				}
			case "STARTTLS":
				sag("220 los")
				c, sicher = tls.Server(c, cfg), true
				r = bufio.NewReader(c)
			case "AUTH":
				sag("235 ok")
			case "RCPT":
				sag(rcpt)
			case "DATA":
				sag("354 los")
				for {
					z, err := r.ReadString('\n')
					if err != nil || z == ".\r\n" {
						break
					}
					alles.WriteString(z)
				}
				sag("250 ok")
			case "QUIT":
				sag("221 bye")
				return
			default:
				sag("250 ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, wurzeln, aus
}

func TestMail(t *testing.T) {
	t.Parallel()
	stelle := func(sicherheit string, kannTLS bool, rcpt string, vertraut bool) (*pruefling, chan string) {
		p := neu(t)
		port, w, aus := mailserver(t, sicherheit == vorgaben.TLS, kannTLS, rcpt)
		p.e.Mail = vorgaben.MailWeg{Server: "127.0.0.1", Port: port, Sicherheit: sicherheit, Benutzer: "ich", Von: "Blocker <b@beispiel.de>", Empfaenger: []string{"Jürgen <j@beispiel.de>"}}
		if vertraut {
			p.post.wurzeln = w
		}
		if err := p.SetzeGeheimnis(vorgaben.Mail, "pass wort"); err != nil {
			t.Fatal(err)
		}
		return p, aus
	}
	for _, s := range []string{vorgaben.TLS, vorgaben.STARTTLS} {
		p, aus := stelle(s, true, "250 ok", true)
		n := Nachricht{Titel: "Größe\r\nBcc: x@y.de", Text: "Grüße\n.\nEnde", HTML: "<p>Grüße</p>"}
		if err := p.maile(context.Background(), p.e.Mail, n, p.uhr); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
		alles := <-aus
		if !strings.Contains(alles, "AUTH PLAIN "+base64.StdEncoding.EncodeToString([]byte("\x00ich\x00pass wort"))) {
			t.Errorf("%s: keine Anmeldung\n%s", s, alles)
		}
		_, brief, _ := strings.Cut(alles, "DATA\r\n")
		m, err := mail.ReadMessage(strings.NewReader(brief))
		if err != nil {
			t.Fatal(err)
		}
		titel, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
		if titel != "Größe  Bcc: x@y.de" || m.Header.Get("Bcc") != "" {
			t.Errorf("%q %v", titel, m.Header)
		}
		_, x, _ := mime.ParseMediaType(m.Header.Get("Content-Type"))
		teile := multipart.NewReader(m.Body, x["boundary"])
		var inhalt []string
		for {
			teil, err := teile.NextRawPart()
			if err != nil {
				break
			}
			roh, _ := io.ReadAll(quotedprintable.NewReader(teil))
			inhalt = append(inhalt, strings.ReplaceAll(string(roh), "\r\n..", "\r\n."))
		}
		if len(inhalt) != 2 || strings.TrimSpace(inhalt[0]) != "Grüße\r\n.\r\nEnde" || strings.TrimSpace(inhalt[1]) != "<p>Grüße</p>" {
			t.Errorf("%q", inhalt)
		}
	}
	for name, x := range map[string]struct {
		kannTLS, vertraut bool
		rcpt, soll        string
	}{
		"ohne Verschlüsselung": {false, true, "250 ok", "bietet keine Verschlüsselung"},
		"falsches Zertifikat":  {true, false, "250 ok", "Zertifikat"},
		"abgelehnt":            {true, true, "550 nein", "lehnt die Nachricht ab (550)"},
		"voll":                 {true, true, "452 voll", "nimmt gerade nichts an (452)"},
	} {
		p, aus := stelle(vorgaben.STARTTLS, x.kannTLS, x.rcpt, x.vertraut)
		if err := p.Teste(context.Background(), vorgaben.Mail); err == nil || !strings.Contains(err.Error(), x.soll) {
			t.Errorf("%s: %v", name, err)
		}
		if alles := <-aus; !x.kannTLS && strings.Contains(alles, "AUTH") {
			t.Error("Passwort unverschlüsselt gesendet")
		}
	}
}
