package web

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// totpCode rechnet unabhängig vom Paket einmalcode nach.
func totpCode(t *testing.T, geheimnis string, zeit time.Time) string {
	t.Helper()
	s, err := base32.StdEncoding.DecodeString(geheimnis)
	if err != nil {
		t.Fatal(err)
	}
	h := hmac.New(sha1.New, s)
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(zeit.Unix()/30)))
	x := h.Sum(nil)
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(x[x[19]&15:])&0x7fffffff%1000000)
}

type codeProbe struct {
	*probe
	uhr atomic.Int64
}

func (p *codeProbe) jetzt() time.Time       { return time.Unix(p.uhr.Load(), 0) }
func (p *codeProbe) weiter(d time.Duration) { p.uhr.Add(int64(d / time.Second)) }

func (p *codeProbe) id(name string) string {
	for _, b := range p.s.Konten.Alle() {
		if b.Name == name {
			return b.ID
		}
	}
	p.t.Fatal(name)
	return ""
}

func codeAufbau(t *testing.T) *codeProbe {
	t.Helper()
	p := &codeProbe{probe: aufbau(t)}
	p.uhr.Store(1_800_000_000)
	p.s.Konten.mu.Lock()
	p.s.Konten.jetzt = p.jetzt
	p.s.Konten.mu.Unlock()
	m := http.NewServeMux()
	m.Handle("/", p.s.Handler())
	jeder := []string{Admin, Eltern, Mitglied, Gast}
	m.HandleFunc("POST /api/anmelden", p.s.weg(nil, p.s.anmeldenMitCode, false))
	m.HandleFunc("GET /api/einmalcode", p.s.weg(jeder, p.s.einmalcodeStand, false))
	m.HandleFunc("POST /api/einmalcode", p.s.weg(jeder, p.s.einmalcodeNeu, false))
	m.HandleFunc("POST /api/einmalcode/bestaetigen", p.s.weg(jeder, p.s.einmalcodeBestaetigen, false))
	m.HandleFunc("POST /api/einmalcode/notfallcodes", p.s.weg(jeder, p.s.einmalcodeNotfall, false))
	m.HandleFunc("POST /api/einmalcode/aus", p.s.weg(jeder, p.s.einmalcodeAus, false))
	m.HandleFunc("DELETE /api/benutzer/{id}/einmalcode", p.s.weg([]string{Admin}, p.s.einmalcodeZuruecksetzen, false))
	h := httptest.NewServer(m)
	t.Cleanup(h.Close)
	p.url = h.URL
	return p
}

type m = map[string]any

// richteEin schaltet den Einmalcode ein. Der Code des laufenden Fensters ist
// danach verbraucht.
func (p *codeProbe) richteEin(wer string) (geheimnis string, notfall []string) {
	p.t.Helper()
	var x struct{ Geheimnis, Adresse, QR string }
	p.will(wer, "POST", "einmalcode", m{"passwort": pw}, 200, &x)
	if !strings.HasPrefix(x.QR, "<svg ") || !strings.HasPrefix(x.Adresse, "otpauth://totp/Zeronado:") || !strings.Contains(x.Adresse, x.Geheimnis) {
		p.t.Errorf("%+v", x)
	}
	var y struct{ Notfallcodes []string }
	p.will(wer, "POST", "einmalcode/bestaetigen", m{"code": totpCode(p.t, x.Geheimnis, p.jetzt())}, 200, &y)
	if len(y.Notfallcodes) != 10 {
		p.t.Fatalf("%v", y)
	}
	return x.Geheimnis, y.Notfallcodes
}

func TestEinmalcode(t *testing.T) {
	t.Parallel()
	p := codeAufbau(t)
	an := func(code string) m { return m{"name": "mitglied", "passwort": pw, "app": true, "code": code} }

	// Ohne bestätigten Code ändert sich nichts.
	p.will("mitglied", "POST", "einmalcode", m{"passwort": "falsch"}, 400, nil)
	p.will("mitglied", "POST", "einmalcode/bestaetigen", m{"code": "123456"}, 400, nil)
	var x struct{ Geheimnis string }
	p.will("mitglied", "POST", "einmalcode", m{"passwort": pw}, 200, &x)
	p.will("mitglied", "POST", "einmalcode/bestaetigen", m{"code": totpCode(t, x.Geheimnis, p.jetzt().Add(5*time.Minute))}, 400, nil)
	p.weiter(11 * time.Minute)
	p.will("mitglied", "POST", "einmalcode/bestaetigen", m{"code": totpCode(t, x.Geheimnis, p.jetzt())}, 400, nil)
	var a struct {
		Token      string
		CodeNoetig bool `json:"code_noetig"`
	}
	p.will("", "POST", "anmelden", an(""), 200, &a)
	if a.Token == "" || a.CodeNoetig {
		t.Fatal("vor dem Bestätigen schon ein Code nötig")
	}

	g, notfall := p.richteEin("mitglied")
	p.will("mitglied", "GET", "stand", nil, 200, nil) // Sitzung bleibt gültig
	p.will("mitglied", "POST", "einmalcode", m{"passwort": pw}, 409, nil)
	a.Token = ""
	p.will("", "POST", "anmelden", an(""), 200, &a)
	if a.Token != "" || !a.CodeNoetig {
		t.Errorf("ohne Code: %+v", a)
	}
	p.will("", "POST", "anmelden", m{"name": "mitglied", "passwort": "falsch", "code": notfall[9]}, 401, nil)
	p.will("", "POST", "anmelden", an(totpCode(t, g, p.jetzt())), 401, nil) // beim Einrichten verbraucht
	p.weiter(30 * time.Second)
	code := totpCode(t, g, p.jetzt())
	p.will("", "POST", "anmelden", an(code[:3]+" "+code[3:]), 200, &a)
	if a.Token == "" {
		t.Error("kein Token")
	}
	p.will("", "POST", "anmelden", an(code), 401, nil)
	p.will("", "POST", "anmelden", an(strings.ToLower(notfall[0])), 200, nil)
	p.will("", "POST", "anmelden", an(notfall[0]), 401, nil)
	var st struct {
		An           bool
		Notfallcodes int
	}
	if p.will("mitglied", "GET", "einmalcode", nil, 200, &st); !st.An || st.Notfallcodes != 9 {
		t.Errorf("%+v", st)
	}

	// Nichts Geheimes nach außen, Notfallcodes auch nicht in der Datei.
	_, roh := p.ruf("admin", "GET", "stand", nil, nil)
	if !bytes.Contains(roh, []byte(`"einmalcode":true`)) || bytes.Contains(roh, []byte(g)) || bytes.Contains(roh, []byte(`"totp"`)) {
		t.Error("Stand zeigt zu viel oder zu wenig")
	}
	roh, _ = os.ReadFile(filepath.Join(p.ordner, "benutzer.json"))
	if bytes.Contains(roh, []byte(notfall[1])) || bytes.Contains(roh, []byte(strings.ReplaceAll(notfall[1], "-", ""))) {
		t.Error("Notfallcode im Klartext gespeichert")
	}

	// Ein Neustart macht verbrauchte Codes nicht wieder gültig.
	k, err := OeffneKonten(p.ordner)
	if err != nil {
		t.Fatal(err)
	}
	k.jetzt = p.jetzt
	if _, err := k.BeginneMitCode(p.id("mitglied"), code); err != errCode {
		t.Errorf("nach dem Neustart: %v", err)
	}
	if _, err := k.Beginne(p.id("mitglied")); err == nil {
		t.Error("Beginne umgeht den Einmalcode")
	}

	// Ändert ein Admin das Konto, bleibt der Einmalcode.
	p.will("admin", "PUT", "benutzer", m{"id": p.id("mitglied"), "name": "mitglied", "rolle": "mitglied", "geraete": []string{"mia"}}, 200, nil)
	if an, _ := p.s.Konten.Einmalcode(p.id("mitglied")); !an {
		t.Error("beim Ändern verloren")
	}

	p.weiter(time.Minute)
	var y struct{ Notfallcodes []string }
	p.will("mitglied", "POST", "einmalcode/notfallcodes", m{"passwort": pw, "code": totpCode(t, g, p.jetzt())}, 200, &y)
	p.will("mitglied", "POST", "einmalcode/aus", m{"passwort": pw, "code": notfall[2]}, 400, nil)
	p.will("mitglied", "POST", "einmalcode/aus", m{"passwort": "falsch", "code": y.Notfallcodes[0]}, 400, nil)
	p.will("mitglied", "POST", "einmalcode/aus", m{"passwort": pw}, 400, nil)
	p.will("mitglied", "POST", "einmalcode/aus", m{"passwort": pw, "code": y.Notfallcodes[0]}, 200, nil)
	a.Token = ""
	if p.will("", "POST", "anmelden", an(""), 200, &a); a.Token == "" {
		t.Error("nach dem Ausschalten kein Token")
	}
	p.will("mitglied", "POST", "einmalcode/aus", m{"passwort": pw, "code": "123456"}, 400, nil)
}

func TestEinmalcodeBremse(t *testing.T) {
	t.Parallel()
	p := codeAufbau(t)
	g, _ := p.richteEin("gast")
	k, id := p.s.Konten, p.id("gast")
	p.weiter(time.Minute)

	// Gleichzeitige Anmeldungen mit demselben Code: Genau eine gelingt.
	code := totpCode(t, g, p.jetzt())
	var ok atomic.Int32
	var alle sync.WaitGroup
	for range 4 {
		alle.Go(func() {
			if _, err := k.BeginneMitCode(id, code); err == nil {
				ok.Add(1)
			}
		})
	}
	if alle.Wait(); ok.Load() != 1 {
		t.Errorf("%d Anmeldungen mit einem Code", ok.Load())
	}

	p.weiter(time.Minute)
	status := func() int {
		_, err := k.BeginneMitCode(id, totpCode(t, g, p.jetzt()))
		if f, ok := err.(fehler); ok {
			return f.Status
		}
		return 200
	}
	falsche := func(n int) {
		for range n {
			_, _ = k.BeginneMitCode(id, "falsch")
		}
	}
	if status() != 200 { // setzt die Fehlversuche von eben zurück
		t.Fatal("richtiger Code abgelehnt")
	}
	p.weiter(time.Minute)
	falsche(5)
	if s := status(); s != 429 {
		t.Errorf("nach fünf Fehlern: %d", s)
	}
	p.will("", "POST", "anmelden", m{"name": "gast", "passwort": pw, "code": "000000"}, 429, nil)
	p.weiter(time.Minute)
	falsche(1)
	p.weiter(time.Minute)
	if s := status(); s != 429 {
		t.Errorf("Wartezeit wächst nicht: %d", s)
	}
	p.weiter(time.Minute)
	if s := status(); s != 200 {
		t.Errorf("nach der Wartezeit: %d", s)
	}
	// Auch nach sehr vielen Fehlern höchstens eine Stunde.
	for range 80 {
		p.weiter(time.Hour)
		falsche(1)
	}
	p.weiter(time.Hour)
	if s := status(); s != 200 {
		t.Errorf("nach einer Stunde: %d", s)
	}
}

func TestEinmalcodeRechte(t *testing.T) {
	t.Parallel()
	p := codeAufbau(t)
	_, notfall := p.richteEin("eltern")
	weg := "benutzer/" + p.id("eltern") + "/einmalcode"
	for _, wer := range []string{"eltern", "mitglied", "gast"} {
		p.will(wer, "DELETE", weg, nil, 403, nil)
	}
	p.will("", "DELETE", weg, nil, 401, nil)
	for _, w := range []string{"einmalcode", "einmalcode/bestaetigen", "einmalcode/notfallcodes", "einmalcode/aus"} {
		p.will("", "POST", w, m{"passwort": pw}, 401, nil)
	}
	// Zugangsschlüssel kommen an Konten nicht heran, arbeiten aber wie bisher.
	t1, err := p.s.Konten.NeuerZugang("x", false)
	if err != nil {
		t.Fatal(err)
	}
	p.token["schluessel"] = t1
	p.will("schluessel", "GET", "einmalcode", nil, 403, nil)
	p.will("schluessel", "DELETE", weg, nil, 403, nil)
	p.will("schluessel", "GET", "stand", nil, 200, nil)

	p.will("admin", "DELETE", "benutzer/"+p.id("Robin")+"/einmalcode", nil, 400, nil)
	p.will("admin", "DELETE", "benutzer/x/einmalcode", nil, 404, nil)
	p.will("admin", "DELETE", "benutzer/"+p.id("gast")+"/einmalcode", nil, 400, nil)
	p.will("admin", "DELETE", weg, nil, 200, nil)
	p.will("eltern", "GET", "stand", nil, 401, nil)
	var a struct{ Token string }
	if p.will("", "POST", "anmelden", m{"name": "eltern", "passwort": pw, "app": true, "code": notfall[0]}, 200, &a); a.Token == "" {
		t.Error("nach dem Zurücksetzen kein Token")
	}
}

// Der Server läuft weiter, während auf der Konsole zurückgesetzt wird.
func TestPasswortZuruecksetzen(t *testing.T) {
	t.Parallel()
	p := codeAufbau(t)
	p.richteEin("admin")
	if _, err := PasswortZuruecksetzen(p.ordner, "niemand"); err == nil || !strings.Contains(err.Error(), "Robin (admin)") {
		t.Errorf("unbekannter Name: %v", err)
	}
	neu, err := PasswortZuruecksetzen(p.ordner, " robin ")
	if err != nil || len(neu) != 16 {
		t.Fatal(neu, err)
	}
	p.will("admin", "GET", "stand", nil, 401, nil)
	p.will("gast", "GET", "stand", nil, 200, nil)
	p.will("", "POST", "anmelden", m{"name": "Robin", "passwort": pw}, 401, nil)
	var a struct{ Token string }
	p.will("", "POST", "anmelden", m{"name": "Robin", "passwort": neu, "app": true}, 200, &a)
	p.token["admin"] = a.Token
	p.will("admin", "GET", "stand", nil, 200, nil)
	// Die Änderung ist auch nach dem nächsten Schreiben noch da.
	var d kontenDatei
	roh, _ := os.ReadFile(filepath.Join(p.ordner, "benutzer.json"))
	if err := json.Unmarshal(roh, &d); err != nil || d.Benutzer[0].TOTP != nil || !stimmt(d.Benutzer[0].Hash, neu) || len(d.Benutzer) != 4 {
		t.Errorf("Datei falsch: %v", err)
	}
	if l, _ := filepath.Glob(filepath.Join(p.ordner, "benutzer.json.*")); len(l) != 0 {
		t.Errorf("übrig: %v", l)
	}
	if _, err := PasswortZuruecksetzen(t.TempDir(), "Robin"); err == nil {
		t.Error("leerer Ordner angenommen")
	}
}

// Dateien von früher kennen keinen Einmalcode.
func TestAlteKontenDatei(t *testing.T) {
	t.Parallel()
	o := t.TempDir()
	h, err := hashe(pw)
	if err != nil {
		t.Fatal(err)
	}
	alt := fmt.Sprintf(`{"benutzer":[{"id":"a","name":"Robin","rolle":"admin","gruppen":null,"geraete":null,"hash":%q}],"sitzungen":{%q:{"benutzer":"a","bis":%q}}}`, h, tokenHash("tok"), time.Now().Add(time.Hour).Format(time.RFC3339))
	if err := os.WriteFile(filepath.Join(o, "benutzer.json"), []byte(alt), 0o600); err != nil {
		t.Fatal(err)
	}
	k, err := OeffneKonten(o)
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := k.Wer("tok"); !ok || b.Einmalcode {
		t.Error("Sitzung ungültig")
	}
	if b, ok := k.Pruefe("robin", pw); !ok || b.TOTP != nil {
		t.Error("Passwort ungültig")
	}
	if _, err := k.Beginne("a"); err != nil {
		t.Error(err)
	}
}
