package meldungen

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/meldungen/vorgaben"
	"dnsblocker/internal/regeln"
	"dnsblocker/internal/zeiten"
)

// post ist ein Testserver, der Nachrichten sammelt.
type post struct {
	*httptest.Server
	mu     sync.Mutex
	status int
	ziel   string // für Umleitungen
	inhalt []map[string]any
	kopf   []string
	wege   []string
}

func neuePost(t *testing.T) *post {
	p := &post{status: 200}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		roh, _ := io.ReadAll(r.Body)
		x := map[string]any{}
		_ = json.Unmarshal(roh, &x)
		p.inhalt, p.kopf, p.wege = append(p.inhalt, x), append(p.kopf, r.Header.Get("Authorization")), append(p.wege, r.URL.Path)
		if p.ziel != "" {
			w.Header().Set("Location", p.ziel)
		}
		w.WriteHeader(p.status)
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *post) zahl() int { p.mu.Lock(); defer p.mu.Unlock(); return len(p.inhalt) }
func (p *post) antworte(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status = n
}

type pruefling struct {
	*Dienst
	t      *testing.T
	ordner string
	e      vorgaben.Einstellungen
	uhr    time.Time
	regeln *regeln.Zustand
	buch   *zeiten.Buch
}

func neu(t *testing.T) *pruefling {
	p := &pruefling{t: t, ordner: t.TempDir(), e: vorgaben.Vorgabe(), uhr: time.Date(2026, 12, 30, 12, 0, 0, 0, time.Local)} // ein Mittwoch
	p.starte()
	return p
}

func (p *pruefling) starte() {
	p.t.Helper()
	d, err := Oeffne(p.ordner, func() *vorgaben.Einstellungen { return &p.e })
	if err != nil {
		p.t.Fatal(err)
	}
	d.Jetzt = func() time.Time { return p.uhr }
	if p.regeln != nil {
		d.Regeln = func() *regeln.Zustand { return p.regeln }
	}
	p.Dienst = d
	p.schritt(0)
}

func (p *pruefling) schritt(d time.Duration) {
	p.t.Helper()
	p.uhr = p.uhr.Add(d)
	p.arbeite(context.Background())
}

func (p *pruefling) hook(s *post) { p.e.Webhook = vorgaben.WebhookWeg{An: true, Adresse: s.URL} }

func (p *pruefling) will(s *post, n int) {
	p.t.Helper()
	if s.zahl() != n {
		p.t.Fatalf("%d Nachrichten statt %d: %v", s.zahl(), n, s.inhalt)
	}
}

func TestZusammenfassenUndNeustart(t *testing.T) {
	t.Parallel()
	p := neu(t)
	e := Ereignis{Art: vorgaben.Liste, Text: "gleich", Geraet: "l1"}
	p.Melde(e)
	p.Gelesen(p.Letzte(1)[0].ID)
	p.uhr = p.uhr.Add(time.Minute)
	p.Melde(e)
	p.Melde(Ereignis{Art: vorgaben.Fassung})
	p.Melde(Ereignis{Art: "gibt es nicht"})
	p.schritt(0)
	p.starte()
	l := p.Letzte(10)
	if len(l) != 2 || l[0].Titel != "Neue Programmfassung" || l[1].Anzahl != 2 || l[1].Gelesen || !l[1].Zeit.After(l[1].Seit) {
		t.Fatalf("%+v", l)
	}
	p.Gelesen(l[0].ID)
	if l = p.Letzte(1); !l[0].Gelesen {
		t.Error("nicht abgehakt")
	}
	for i := range 300 {
		p.uhr = p.uhr.Add(time.Hour)
		p.Melde(Ereignis{Art: vorgaben.Wunsch, Text: string(rune('A' + i%26)), Geraet: string(rune('a' + i))})
	}
	if n := len(p.Letzte(1000)); n != maxEreignisse {
		t.Errorf("%d Ereignisse aufgehoben", n)
	}
	p.e.Aus = []string{vorgaben.Fassung}
	p.Leere()
	p.Melde(Ereignis{Art: vorgaben.Fassung})
	if len(p.Letzte(9)) != 0 {
		t.Error("abgeschaltete Art gemeldet")
	}
}

func TestKeineFlut(t *testing.T) {
	t.Parallel()
	p := neu(t)
	for i := range 100 {
		p.Melde(Ereignis{Art: vorgaben.Wunsch, Text: "Bitte " + string(rune('A'+i)), Geraet: "mia"})
	}
	l := p.Letzte(1000)
	if len(l) != maxJeStunde || l[0].Anzahl != 91 {
		t.Errorf("%d Einträge, der letzte %d-mal", len(l), l[0].Anzahl)
	}
}

func TestBremse(t *testing.T) {
	t.Parallel()
	s, p := neuePost(t), neu(t)
	p.hook(s)
	for range 5 {
		p.Melde(Ereignis{Art: vorgaben.Umgehung, Text: "x", Geraet: "mia"})
	}
	p.Melde(Ereignis{Art: vorgaben.Umgehung, Text: "x", Geraet: "tom"})
	p.schritt(0)
	p.will(s, 2)
	p.starte() // die Bremse übersteht einen Neustart
	p.Melde(Ereignis{Art: vorgaben.Umgehung, Text: "y", Geraet: "mia"})
	p.schritt(5 * time.Hour)
	p.will(s, 2)
	p.schritt(time.Hour)
	p.will(s, 3)
	if x := s.inhalt[2]; x["anzahl"] != 5.0 || !strings.HasPrefix(x["text"].(string), "y\nDazu weitere Meldungen dieser Art: 4") {
		t.Errorf("%v", x)
	}
	p.schritt(24 * time.Hour)
	p.will(s, 3)
}

func TestRuhezeitUndBuendel(t *testing.T) {
	t.Parallel()
	s, p := neuePost(t), neu(t)
	p.e.Ntfy = vorgaben.NtfyWeg{An: true, Adresse: s.URL, Thema: "haus"}
	p.e.Ruhe.An = true
	p.uhr = time.Date(2026, 12, 30, 23, 0, 0, 0, time.Local)
	for _, g := range []string{"a", "b", "c", "d"} {
		p.Melde(Ereignis{Art: vorgaben.Zeit, Text: "Zeit " + g, Geraet: g})
	}
	p.schritt(0)
	p.will(s, 0)
	if err := p.Teste(context.Background(), vorgaben.Ntfy); err != nil {
		t.Fatal(err)
	}
	p.starte()
	p.schritt(7*time.Hour + 59*time.Minute)
	p.will(s, 1)
	p.schritt(time.Minute)
	p.will(s, 2)
	if x := s.inhalt[1]; x["title"] != "4 Meldungen" || x["topic"] != "haus" || !strings.Contains(x["message"].(string), "30.12. 23:00 Uhr: Zeit aufgebraucht. Zeit d") {
		t.Errorf("%v", x)
	}
	r := vorgaben.Ruhe{An: true, Von: "12:00", Bis: "13:00"}
	if !r.Gilt(p.uhr.Add(5*time.Hour)) || r.Gilt(p.uhr.Add(6*time.Hour)) {
		t.Error("Ruhezeit am Tag")
	}
}

func TestWiederholung(t *testing.T) {
	t.Parallel()
	s, p := neuePost(t), neu(t)
	p.hook(s)
	s.antworte(503)
	p.Melde(Ereignis{Art: vorgaben.Fassung})
	p.schritt(0)
	p.schritt(30 * time.Second)
	p.will(s, 1)
	if w := p.Wege()[vorgaben.Webhook]; w.Wartend != 1 || !strings.Contains(w.Fehler, "503") || w.FehlerZeit.IsZero() {
		t.Errorf("%+v", w)
	}
	p.starte()
	p.schritt(30 * time.Second)
	p.will(s, 2)
	s.antworte(200)
	p.schritt(5 * time.Minute)
	p.will(s, 3)
	if w := p.Wege()[vorgaben.Webhook]; w.Wartend != 0 || w.Fehler != "" || w.Erfolg.IsZero() {
		t.Errorf("%+v", w)
	}

	// Irgendwann ist Schluss.
	s.antworte(500)
	p.uhr = p.uhr.Add(48 * time.Hour)
	p.Melde(Ereignis{Art: vorgaben.Fassung})
	for range 12 {
		p.schritt(2 * time.Hour)
	}
	p.will(s, 3+1+len(warten))

	// Eine klare Absage wird nicht wiederholt.
	s.antworte(401)
	p.uhr = p.uhr.Add(48 * time.Hour)
	p.Melde(Ereignis{Art: vorgaben.Fassung})
	p.schritt(0)
	p.schritt(time.Hour)
	p.will(s, 3+2+len(warten))
}

func TestGeheimnisBleibtBeimHost(t *testing.T) {
	t.Parallel()
	s, fremd, p := neuePost(t), neuePost(t), neu(t)
	ctx := context.Background()
	if err := p.SetzeGeheimnis(vorgaben.Webhook, "streng-geheim"); err == nil {
		t.Error("Geheimnis ohne Adresse angenommen")
	}
	p.hook(s)
	if err := p.SetzeGeheimnis(vorgaben.Webhook, " streng-geheim\n"); err != nil {
		t.Fatal(err)
	}
	p.starte()
	if err := p.Teste(ctx, vorgaben.Webhook); err != nil || s.kopf[0] != "Bearer streng-geheim" || s.inhalt[0]["art"] != "test" {
		t.Fatalf("%v %v", err, s.kopf)
	}

	s.ziel, s.status = fremd.URL, http.StatusTemporaryRedirect
	if err := p.Teste(ctx, vorgaben.Webhook); err == nil {
		t.Error("Umleitung nicht gemeldet")
	}
	p.hook(fremd)
	if err := p.Teste(ctx, vorgaben.Webhook); err == nil {
		t.Error("anderer Host nicht gemeldet")
	}
	p.will(fremd, 0)

	s.ziel, s.status = "", 200
	p.e.Webhook.Adresse = s.URL + "/api/webhook/{geheim}"
	if err := p.Teste(ctx, vorgaben.Webhook); err != nil || s.wege[2] != "/api/webhook/streng-geheim" || s.kopf[2] != "" {
		t.Errorf("%v %v %v", err, s.wege, s.kopf)
	}
	s.Close()
	err := p.Teste(ctx, vorgaben.Webhook)
	roh, _ := json.Marshal(p.Wege())
	if err == nil || strings.Contains(err.Error()+string(roh), "streng") || !p.Wege()[vorgaben.Webhook].Hinterlegt {
		t.Errorf("%v %s", err, roh)
	}
	f, err := os.Stat(filepath.Join(p.ordner, "meldungen-geheim.json"))
	if err != nil || runtime.GOOS != "windows" && f.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", f, err)
	}
	if err := p.SetzeGeheimnis(vorgaben.Webhook, ""); err != nil || p.Wege()[vorgaben.Webhook].Hinterlegt {
		t.Error("Geheimnis nicht entfernt")
	}
}

func TestDomainsBleibenHier(t *testing.T) {
	t.Parallel()
	s, p := neuePost(t), neu(t)
	p.hook(s)
	e := Ereignis{Art: vorgaben.Wunsch, Text: "Mia bittet um Spiele.Beispiel.de für heute.", Domain: "spiele.beispiel.de", Geraet: "mia"}
	p.Melde(e)
	p.schritt(0)
	if roh, _ := json.Marshal(s.inhalt[0]); strings.Contains(strings.ToLower(string(roh)), "beispiel") || !strings.Contains(string(roh), "[Domain] für heute.") {
		t.Errorf("%s", roh)
	}
	if p.Letzte(1)[0].Domain == "" {
		t.Error("in der Oberfläche fehlt die Domain")
	}
	p.e.MitDomains = true
	p.uhr = p.uhr.Add(time.Hour)
	p.Melde(e)
	p.schritt(0)
	if s.inhalt[1]["domain"] != "spiele.beispiel.de" {
		t.Errorf("%v", s.inhalt[1])
	}
}

func (p *pruefling) frage(ip, id, domain, code, kat string) {
	weg := dnsdienst.WegSelbst
	if code != "" {
		weg = dnsdienst.WegBlockiert
	}
	p.Nimm(dnsdienst.Eintrag{Zeit: p.uhr, IP: netip.MustParseAddr(ip), ID: id, Wer: "Mia", Domain: domain, Weg: weg, Code: code, Kategorie: kat})
}

func TestNeueGeraete(t *testing.T) {
	t.Parallel()
	p := neu(t)
	macs := map[string]string{}
	verbinde := func() {
		p.Kennung = func(a netip.Addr) (string, string) { return macs[a.String()], "tablet" }
	}
	verbinde()
	frage := func(ip string) int {
		p.frage(ip, ip, "a.example", "", "")
		p.uhr = p.uhr.Add(pruefen + time.Second)
		p.frage(ip, ip, "a.example", "", "")
		p.schritt(0)
		return len(p.Letzte(99))
	}
	macs["192.168.1.10"] = "aa:00:00:00:00:10"
	frage("192.168.1.10")
	if n := frage("192.168.1.11"); n != 0 {
		t.Fatal("vorhandene Geräte gemeldet")
	}
	p.uhr = p.uhr.Add(25 * time.Hour)
	p.starte()
	verbinde()
	macs["192.168.1.77"] = "aa:00:00:00:00:10" // bekanntes Gerät, neue Adresse
	macs["192.168.1.11"] = "aa:00:00:00:00:11" // MAC erst jetzt bekannt
	for _, ip := range []string{"192.168.1.10", "192.168.1.11", "192.168.1.77", "127.0.0.1", "2001:db8::5"} {
		if n := frage(ip); n != 0 {
			t.Fatalf("%s gemeldet: %+v", ip, p.Letzte(9))
		}
	}
	p.frage("192.168.1.30", "x123", "a.example", "", "") // von Hand angelegt
	if n := frage("192.168.1.20"); n != 1 || !strings.Contains(p.Letzte(1)[0].Text, "„tablet“ (192.168.1.20)") {
		t.Errorf("%+v", p.Letzte(9))
	}
	macs["192.168.1.10"] = "aa:00:00:00:00:99" // anderes Gerät mit alter Adresse
	if n := frage("192.168.1.10"); n != 2 {
		t.Errorf("%+v", p.Letzte(9))
	}
	p.starte()
	verbinde()
	if n := frage("192.168.1.20"); n != 2 {
		t.Error("nach Neustart noch einmal gemeldet")
	}
}

func TestUmgehungUndZeit(t *testing.T) {
	t.Parallel()
	p := neu(t)
	fragen := func(n int, domain, code, kat string) int {
		for range n {
			for range 20 {
				p.frage("192.168.1.21", "mia", domain, code, kat)
			}
			p.uhr = p.uhr.Add(time.Minute)
		}
		return len(p.Letzte(99))
	}
	for i, n := range []int{
		fragen(1, "vpn.example", regeln.CodeRegel, einstellungen.KatVPN),
		fragen(9, "vpn.example", "", einstellungen.KatVPN),                   // erlaubt
		fragen(9, "vpn.example", regeln.CodeGesperrt, einstellungen.KatVPN),  // ohnehin alles gesperrt
		fragen(9, "mask.icloud.com", regeln.CodeRegel, einstellungen.KatVPN), // fragt jedes iPhone
		fragen(9, "nichtdns.google", regeln.CodeListe, "Social Media"),       // nur ähnlich
	} {
		if n != 0 {
			t.Fatalf("Fall %d gemeldet: %+v", i, p.Letzte(9))
		}
	}
	p.uhr = p.uhr.Add(time.Hour)
	if n := fragen(3, "x.dns.google", regeln.CodeListe, ""); n != 1 || p.Letzte(1)[0].Domain != "x.dns.google" {
		t.Fatalf("%+v", p.Letzte(9))
	}
	p.Protokolliert = func(string) bool { return false }
	if n := fragen(3, "vpn.example", regeln.CodeRegel, einstellungen.KatVPN); n != 1 || p.Letzte(1)[0].Domain != "" || p.Letzte(1)[0].Anzahl != 2 {
		t.Errorf("%+v", p.Letzte(9))
	}
	p.Leere()
	p.konten(konto("v", 2, "", "", "Streaming"), konto("w", 0, "", "", "Spiele"))
	p.nutze(2, "Streaming", "mia")
	if n := fragen(2, "spiel.example", regeln.CodeZeit, "Spiele"); n != 0 {
		t.Errorf("gesperrter Tag gemeldet: %+v", p.Letzte(9))
	}
	if n := fragen(2, "video.example", regeln.CodeUhrzeit, "Streaming"); n != 0 {
		t.Errorf("Uhrzeit gemeldet: %+v", p.Letzte(9))
	}
	fragen(2, "video.example", regeln.CodeZeit, "Streaming")
	p.schritt(0)
	p.starte()
	if n := fragen(2, "video.example", regeln.CodeZeit, "Streaming"); n != 1 || p.Letzte(1)[0].Text != "„Konto v“ ist für Mia heute aufgebraucht." || p.Letzte(1)[0].Anzahl != 1 {
		t.Errorf("%+v", p.Letzte(9))
	}
}

func TestZustand(t *testing.T) {
	t.Parallel()
	p := neu(t)
	p.Zustand(vorgaben.Aufloesung, "", "", false)
	for range 3 {
		p.Zustand(vorgaben.Aufloesung, "", "", true)
	}
	p.schritt(0)
	p.starte()
	p.Zustand(vorgaben.Aufloesung, "", "", true)
	p.Zustand(vorgaben.Aufloesung, "", "", false)
	if l := p.Letzte(9); len(l) != 2 || l[0].Titel != "Auflösung läuft wieder" || l[1].Anzahl != 1 {
		t.Errorf("%+v", l)
	}
}

// Melde und Nimm dürfen auch bei hängendem Empfänger nie warten.
func TestBlockiertNie(t *testing.T) {
	t.Parallel()
	halt := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-halt }))
	defer s.Close()
	defer close(halt)
	p := neu(t)
	p.e.Webhook = vorgaben.WebhookWeg{An: true, Adresse: s.URL}
	ctx, stopp := context.WithCancel(context.Background())
	fertig := make(chan struct{})
	go func() { p.Laufe(ctx); close(fertig) }()
	p.Melde(Ereignis{Art: vorgaben.Fassung})
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	var w sync.WaitGroup
	for range 8 {
		w.Go(func() {
			for range 200 {
				p.Melde(Ereignis{Art: vorgaben.Umgehung, Geraet: "mia"})
				p.Letzte(5)
				p.Wege()
			}
		})
	}
	w.Wait()
	if n := time.Since(start); n > 2*time.Second {
		t.Errorf("hat %s gewartet", n)
	}
	stopp()
	select {
	case <-fertig:
	case <-time.After(5 * time.Second):
		t.Fatal("beendet sich nicht")
	}
	// Nur öffnen, ein neuer Versuch würde wieder hängen.
	d, err := Oeffne(p.ordner, func() *vorgaben.Einstellungen { return &p.e })
	if err != nil || d.Wege()[vorgaben.Webhook].Wartend == 0 {
		t.Errorf("beim Beenden abgebrochene Nachricht ist verloren: %v", err)
	}
}

func TestBeschaedigteDatei(t *testing.T) {
	t.Parallel()
	o := t.TempDir()
	if err := os.WriteFile(filepath.Join(o, "meldungen.json"), []byte(`{"ereignisse":[{"id":"a"},7`), 0o600); err != nil {
		t.Fatal(err)
	}
	v := vorgaben.Vorgabe()
	d, err := Oeffne(o, func() *vorgaben.Einstellungen { return &v })
	if err != nil || len(d.Letzte(9)) != 0 {
		t.Error(err)
	}
	if v.Pruefe() != nil {
		t.Error("Vorgabe ist ungültig")
	}
	for _, aendere := range []func(*vorgaben.Einstellungen){
		func(e *vorgaben.Einstellungen) { e.Aus = []string{"x"} },
		func(e *vorgaben.Einstellungen) { e.Ntfy.An = true },
		func(e *vorgaben.Einstellungen) { e.Ntfy.Adresse = "https://ntfy.sh/thema" },
		func(e *vorgaben.Einstellungen) { e.Webhook.Adresse = "ftp://x" },
		func(e *vorgaben.Einstellungen) { e.Webhook.Adresse = "https://{geheim}.example/" },
		func(e *vorgaben.Einstellungen) { e.Webhook.Adresse = "https://a:b@example.com/" },
		func(e *vorgaben.Einstellungen) { e.Mail.An = true },
		func(e *vorgaben.Einstellungen) { e.Mail.Von = "a@b.de\r\nBcc: x@y.de" },
		func(e *vorgaben.Einstellungen) { e.Mail.Sicherheit = "keine" },
		func(e *vorgaben.Einstellungen) { e.Bericht.Tag = 7 },
		func(e *vorgaben.Einstellungen) { e.Ruhe.Von = "25:00" },
	} {
		x := vorgaben.Vorgabe()
		aendere(&x)
		if x.Pruefe() == nil {
			t.Errorf("angenommen: %+v", x)
		}
	}
}

// Ein später Eintrag des Vortags darf nach Mitternacht nichts doppelt melden.
func TestHeuteNeu(t *testing.T) {
	d := &Dienst{}
	d.s.Zeiten = map[string]string{"alt": "2026-12-01", "a": "2026-12-30", "b": "2026-12-30"}
	for _, x := range []struct {
		k, tag string
		soll   bool
	}{
		{"a", "2026-12-31", true}, {"a", "2026-12-31", false}, {"a", "2026-12-30", false},
		{"b", "2026-12-30", false}, {"b", "2026-12-31", true}, {"a", "2027-01-01", true},
		{"a", "2026-06-01", true}, // Uhr weit zurückgestellt
	} {
		if ist := d.heuteNeu(x.k, x.tag); ist != x.soll {
			t.Errorf("%s am %s: %v", x.k, x.tag, ist)
		}
	}
	if _, da := d.s.Zeiten["alt"]; da {
		t.Error("alte Tage bleiben liegen")
	}
}
