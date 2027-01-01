package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"

	"dnsblocker/internal/ausfall"
	"dnsblocker/internal/betrug"
	"dnsblocker/internal/dhcp"
	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/erkennung"
	"dnsblocker/internal/ipv6"
	"dnsblocker/internal/kern"
	"dnsblocker/internal/ki"
	"dnsblocker/internal/meldungen"
	mv "dnsblocker/internal/meldungen/vorgaben"
	"dnsblocker/internal/nutzung"
	"dnsblocker/internal/probelauf"
	"dnsblocker/internal/proxy"
	"dnsblocker/internal/schutzcheck"
	sicherungen "dnsblocker/internal/sicherung"
	sv "dnsblocker/internal/sicherung/vorgaben"
	"dnsblocker/internal/statistik"
	"dnsblocker/internal/verbund"
	"dnsblocker/internal/verschluesselt"
	"dnsblocker/internal/waechter"
	wv "dnsblocker/internal/waechter/vorgaben"
	"dnsblocker/internal/zeiten"
)

type probe struct {
	t      *testing.T
	s      *Server
	url    string
	ordner string
	token  map[string]string
}

const pw = "geheim-test"

func aufbau(t *testing.T) *probe {
	t.Helper()
	o := t.TempDir()
	e := einstellungen.Vorgabe()
	e.Listen, e.Kategorien = nil, ""
	e.Geraete = []einstellungen.Geraet{
		{ID: "mia", Name: "Handy Mia", Gruppe: "kinder", IPs: []string{"192.168.1.21"}},
		{ID: "tab", Name: "Tablet", Gruppe: "kinder", IPs: []string{"192.168.1.22"}},
		{ID: "lap", Name: "Laptop", Gruppe: "arbeit", IPs: []string{"192.168.1.30"}},
	}
	e.Regeln = []einstellungen.Regel{
		{ID: "alle", Domain: "alle.example", Fuer: []string{"alle"}, An: true},
		{ID: "gemischt", Domain: "gemischt.example", Fuer: []string{"d:mia", "d:lap"}, An: true},
		{ID: "arbeit", Domain: "arbeit.example", Fuer: []string{"g:arbeit"}, An: true},
		{ID: "kinder", Domain: "kinder.example", Fuer: []string{"g:kinder"}, An: true},
	}
	if err := einstellungen.Sichere(filepath.Join(o, "einstellungen.json"), e); err != nil {
		t.Fatal(err)
	}
	k, err := kern.Oeffne(o)
	if err != nil {
		t.Fatal(err)
	}
	konten, err := OeffneKonten(o)
	if err != nil {
		t.Fatal(err)
	}
	anfr, _ := OeffneAnfragen(o)
	st, err := statistik.Oeffne(filepath.Join(o, "statistik"), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	p := dnsdienst.NeuesProtokoll(100)
	nu, err := nutzung.Oeffne(o, k.Einstellungen)
	if err != nil {
		t.Fatal(err)
	}
	p.Melde = func(x dnsdienst.Eintrag) { st.Nimm(x); nu.Nimm(x) }
	dh, err := dhcp.Oeffne(o, k.Einstellungen)
	if err != nil {
		t.Fatal(err)
	}
	ai, err := ki.Oeffne(o)
	if err != nil {
		t.Fatal(err)
	}
	er := erkennung.Oeffne(o, k.Einstellungen)
	er.Vergaben, er.Hersteller = dh.Vergaben, k.Hersteller
	k.SetzeUmfeld(er)
	ab, err := dnsdienst.NeueAblage(filepath.Join(o, "protokoll"), k.Einstellungen)
	if err != nil {
		t.Fatal(err)
	}
	p.Filter = ab.Filter
	vb, err := verbund.Oeffne(o)
	if err != nil {
		t.Fatal(err)
	}
	verbund.Verbinde(vb, k, ai.FuerVerbund, ai.SetzeSchluessel)
	zt, err := zeiten.Oeffne(o, k.Jetzt)
	if err != nil {
		t.Fatal(err)
	}
	k.SetzeZeiten(zt)
	pl := probelauf.Neu()
	k.SetzeProbe(pl)
	s := &Server{Zeiten: zt, Nutzung: nu, Probe: pl, DHCP: dh, KI: ai, Ablage: ab, Erkennung: er, Verbund: vb, Beginn: k.Einstellungen().DNS, auchLokal: true, Kern: k, Konten: konten, Anfragen: anfr, Statistik: st, Protokoll: p, Reserve: new(dnsdienst.Reserve), Start: time.Now()}
	s.Ausfall = ausfall.Neu(func() ausfall.Einstellungen { return k.Einstellungen().Ausfall }, vb.Gegenueber, func(context.Context) ausfall.Guete { return ausfall.Gesund })
	ms, err := meldungen.Oeffne(o, func() *mv.Einstellungen { return &k.Einstellungen().Meldungen })
	if err != nil {
		t.Fatal(err)
	}
	s.Check, s.IPv6 = schutzcheck.Neu(), ipv6.Neu(func() ipv6.Einstellungen { return k.Einstellungen().IPv6 })
	if s.Sicherung, err = sicherungen.Oeffne(o, func() *sv.Einstellungen { return &k.Einstellungen().Sicherung }, func() ([]byte, error) { return json.Marshal(k.Einstellungen()) }); err != nil {
		t.Fatal(err)
	}
	s.Unterwegs = verschluesselt.Neu(o, s.FrageUnterwegs(func(context.Context, netip.Addr, string, *dns.Msg) (*dns.Msg, error) { return nil, nil }))
	wf, err := proxy.Oeffne(o, k.Einstellungen().Webfilter)
	if err != nil {
		t.Fatal(err)
	}
	s.VerbindeWebfilter(wf, func(context.Context, netip.Addr, string, *dns.Msg) (*dns.Msg, error) { return nil, nil })
	s.VerbindeMeldungen(ms)
	wt, err := waechter.Oeffne(o, func() *wv.Einstellungen { return &k.Einstellungen().Waechter })
	if err != nil {
		t.Fatal(err)
	}
	s.VerbindeWaechter(wt)
	if s.Betrug, err = betrug.NeuerSchutz(filepath.Join(o, "betrug"), http.DefaultClient); err != nil {
		t.Fatal(err)
	}
	vb.Melde = s.Meldung
	s.VerbindeVerbund(vb)
	h := httptest.NewServer(s.Handler())
	t.Cleanup(h.Close)
	x := &probe{t: t, s: s, url: h.URL, ordner: o, token: map[string]string{}}

	var a struct{ Token string }
	x.will("", "POST", "einrichten", map[string]any{"name": "Robin", "passwort": pw, "app": true}, 200, &a)
	x.token["admin"] = a.Token
	for _, b := range []Benutzer{{Name: "eltern", Rolle: Eltern, Gruppen: []string{"kinder"}}, {Name: "mitglied", Rolle: Mitglied, Geraete: []string{"mia"}}, {Name: "gast", Rolle: Gast}} {
		x.will("admin", "PUT", "benutzer", map[string]any{"name": b.Name, "rolle": b.Rolle, "gruppen": b.Gruppen, "geraete": b.Geraete, "passwort": pw}, 200, nil)
		x.will("", "POST", "anmelden", map[string]any{"name": b.Name, "passwort": pw, "app": true}, 200, &a)
		x.token[b.Name] = a.Token
	}
	return x
}

func (p *probe) ruf(wer, methode, weg string, body any, kopf map[string]string) (int, []byte) {
	p.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(methode, p.url+"/api/"+weg, r)
	if err != nil {
		p.t.Fatal(err)
	}
	if wer != "" {
		req.Header.Set("Authorization", "Bearer "+p.token[wer])
	}
	for k, v := range kopf {
		req.Header.Set(k, v)
	}
	a, err := http.DefaultClient.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer a.Body.Close()
	b, _ := io.ReadAll(a.Body)
	return a.StatusCode, b
}

func (p *probe) will(wer, methode, weg string, body any, soll int, ziel any) {
	p.t.Helper()
	st, b := p.ruf(wer, methode, weg, body, nil)
	if st != soll {
		p.t.Errorf("%s %s als %q: %d statt %d, %s", methode, weg, wer, st, soll, bytes.TrimSpace(b))
	}
	if ziel != nil && st == 200 {
		if err := json.Unmarshal(b, ziel); err != nil {
			p.t.Fatal(err)
		}
	}
}

// Jeder Weg wird mit jeder Rolle und ohne Anmeldung geprüft.
func TestRechteJeWeg(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	rollen := []string{"admin", "eltern", "mitglied", "gast"}
	for _, f := range []struct {
		methode, weg string
		darf         string // Anfangsbuchstaben der erlaubten Rollen
	}{
		{"GET", "stand", "aemg"}, {"GET", "statistik", "aem"}, {"GET", "apps", "aem"}, {"GET", "protokoll", "aem"}, {"GET", "pruefen?geraet=mia&domain=x.example", "aem"},
		{"POST", "anfragen", "m"}, {"POST", "anfragen/x", "ae"}, {"PUT", "regeln", "ae"}, {"DELETE", "regeln/x", "ae"}, {"POST", "geraete/mia/schutz", "ae"},
		{"PUT", "geraete/mia", "a"}, {"DELETE", "geraete/x", "a"}, {"PUT", "gruppen", "a"}, {"DELETE", "gruppen/x", "a"}, {"PUT", "netze", "a"}, {"DELETE", "netze/x", "a"},
		{"POST", "pause", "a"}, {"POST", "frei", "a"}, {"DELETE", "frei/x.example", "a"}, {"PUT", "listen", "a"}, {"DELETE", "listen/x", "a"}, {"PUT", "aufloesung", "a"}, {"POST", "aufloesung/ordnen", "a"}, {"GET", "zwischenspeicher", "a"}, {"DELETE", "zwischenspeicher", "a"},
		{"PUT", "benutzer", "a"}, {"DELETE", "benutzer/x", "a"},
		{"GET", "netzwerk", "a"}, {"GET", "router", "a"}, {"PUT", "eingerichtet", "a"}, {"PUT", "ki", "a"}, {"POST", "ki/erklaeren", "a"}, {"POST", "ki/fragen", "a"}, {"POST", "ki/vorschau", "a"}, {"GET", "meldungen", "a"}, {"PUT", "meldungen", "a"}, {"POST", "meldungen/gelesen", "a"}, {"DELETE", "meldungen", "a"}, {"PUT", "meldungen/ntfy/geheimnis", "a"}, {"GET", "waechter", "a"}, {"PUT", "waechter", "a"}, {"GET", "waechter/x", "a"}, {"POST", "waechter/x", "a"}, {"POST", "waechter/x/erklaeren", "a"}, {"GET", "betrug", "a"}, {"GET", "einmalcode", "aemg"}, {"POST", "einmalcode", "aemg"}, {"POST", "einmalcode/bestaetigen", "aemg"}, {"POST", "einmalcode/notfallcodes", "aemg"}, {"POST", "einmalcode/aus", "aemg"}, {"DELETE", "benutzer/x/einmalcode", "a"},
		{"POST", "schutzcheck", "aemg"}, {"GET", "schutzcheck/x", "aemg"}, {"GET", "schutzcheck", "a"}, {"GET", "geraete/vorschlaege", "a"}, {"POST", "geraete/x/mac", "a"}, {"GET", "ipv6", "a"}, {"PUT", "ipv6", "a"}, {"POST", "ipv6/pruefen", "a"}, {"GET", "stolperfallen", "ae"},
		{"GET", "autosicherung", "a"}, {"PUT", "autosicherung", "a"}, {"POST", "autosicherung/test", "a"}, {"POST", "autosicherung/jetzt", "a"}, {"PUT", "autosicherung/geheimnis/webdav", "a"}, {"POST", "import", "a"},
		{"GET", "unterwegs", "a"}, {"PUT", "unterwegs", "a"}, {"PUT", "unterwegs/zugaenge", "a"}, {"DELETE", "unterwegs/zugaenge/x", "a"}, {"POST", "unterwegs/zugaenge/x/profil", "a"}, {"GET", "webfilter", "a"}, {"PUT", "webfilter", "a"}, {"GET", "webfilter/zertifikat", "a"}, {"POST", "webfilter/zertifikat", "a"},
		{"PUT", "betrug", "a"}, {"GET", "ha", "a"}, {"GET", "dns-test", "a"}, {"POST", "dns-test", "a"}, {"PUT", "ha", "a"}, {"POST", "ha/pruefen", "a"}, {"POST", "ha/uebergeben", "a"}, {"POST", "verbund/pruefung/x", "a"}, {"DELETE", "verbund/pruefung/x", "a"},
		{"POST", "ki/modelle", "a"}, {"POST", "ki/test", "a"}, {"GET", "pflege", "a"}, {"PUT", "pflege", "a"}, {"POST", "pflege/jetzt", "a"}, {"GET", "pflege/vorschau", "a"}, {"POST", "pflege/vorschlaege", "a"}, {"DELETE", "pflege/x.example", "a"}, {"GET", "listen/nutzen", "a"}, {"POST", "netzwerk/suche", "a"}, {"PUT", "einstellungen", "a"}, {"POST", "listen/laden", "a"}, {"PUT", "schluessel", "a"}, {"DELETE", "schluessel/x", "a"},
		{"GET", "protokoll/export", "a"}, {"DELETE", "protokoll", "a"}, {"GET", "sicherung", "a"}, {"POST", "sicherung", "a"}, {"POST", "neustart", "a"}, {"GET", "verlauf", "a"}, {"POST", "verlauf/x", "a"}, {"GET", "probe/mia", "ae"}, {"POST", "probe/mia", "ae"}, {"POST", "probe/mia/frei", "ae"},
		{"PUT", "zeiten", "ae"}, {"DELETE", "zeiten/x", "ae"}, {"POST", "zeiten/x/bonus", "ae"}, {"POST", "lernen", "ae"}, {"POST", "ruhe", "ae"}, {"PUT", "kinder", "ae"},
		{"POST", "verbund/code", "a"}, {"POST", "verbund/beitreten", "a"}, {"DELETE", "verbund/haupt", "a"}, {"DELETE", "verbund/neben/x", "a"},
	} {
		// Leere Eingaben: Wer das Recht hat, scheitert höchstens am Inhalt.
		if st, _ := p.ruf("", f.methode, f.weg, nil, nil); st != 401 {
			t.Errorf("%s %s ohne Anmeldung: %d", f.methode, f.weg, st)
		}
		for _, r := range rollen {
			st, b := p.ruf(r, f.methode, f.weg, nil, nil)
			if darf := strings.Contains(f.darf, r[:1]); darf == (st == 403) || st == 401 || st >= 500 && f.weg != "ki/modelle" {
				t.Errorf("%s %s als %s: %d %s", f.methode, f.weg, r, st, bytes.TrimSpace(b))
			}
		}
	}
	p.will("admin", "GET", "gibtsnicht", nil, 404, nil)
}

func TestElternNurEigeneGruppen(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	r := func(id string, fuer ...string) map[string]any {
		return map[string]any{"id": id, "domain": "neu.example", "fuer": fuer, "an": true}
	}
	p.will("eltern", "PUT", "regeln", r("", "g:kinder", "d:tab"), 200, nil)
	for _, f := range [][]string{{"alle"}, {"g:arbeit"}, {"d:lap"}, {"g:kinder", "d:lap"}, {"n:x"}, {"d:gibtsnicht"}, {"g:"}, {"kinder"}, {}} {
		p.will("eltern", "PUT", "regeln", r("", f...), 403, nil)
	}
	// Fremde und gemischte Regeln lassen sich auch nicht durch Umschreiben kapern.
	for _, id := range []string{"alle", "arbeit", "gemischt"} {
		p.will("eltern", "PUT", "regeln", r(id, "g:kinder"), 403, nil)
		p.will("eltern", "DELETE", "regeln/"+id, nil, 403, nil)
	}
	p.will("eltern", "DELETE", "regeln/kinder", nil, 200, nil)
	p.will("eltern", "POST", "geraete/tab/schutz", map[string]any{"gesperrt": true}, 200, nil)
	p.will("eltern", "POST", "geraete/lap/schutz", map[string]any{"gesperrt": true}, 403, nil)
	for _, g := range p.s.Kern.Einstellungen().Geraete {
		if g.Gesperrt != (g.ID == "tab") {
			t.Errorf("%s gesperrt=%v", g.ID, g.Gesperrt)
		}
	}
}

func TestSichtbareDaten(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	for i, id := range []string{"mia", "tab", "lap", "192.168.1.99"} {
		e := dnsdienst.Eintrag{Zeit: time.Now(), ID: id, Wer: id, Domain: id + ".geheim.example", Typ: "A", Weg: dnsdienst.WegSelbst, Ergebnis: "NOERROR"}
		if i == 0 {
			e.Weg, e.Grund = dnsdienst.WegBlockiert, "Liste: Werbung"
		}
		p.s.Protokoll.Schreibe(e)
	}
	namen := map[string][]string{"mia": {"mia.geheim", "Handy Mia"}, "tab": {"tab.geheim", "Tablet"}, "lap": {"lap.geheim", "Laptop", "arbeit.example"}, "neu": {"192.168.1.99"}}
	for rolle, darf := range map[string][]string{"admin": {"mia", "tab", "lap", "neu"}, "eltern": {"mia", "tab"}, "mitglied": {"mia"}, "gast": {}} {
		alles := ""
		for _, w := range []string{"stand", "statistik?tage=1", "statistik?tage=7", "apps", "apps?tage=30", "protokoll?n=100"} {
			st, b := p.ruf(rolle, "GET", w, nil, nil)
			if rolle != "gast" && st != 200 {
				t.Errorf("%s als %s: %d", w, rolle, st)
			}
			alles += string(b)
		}
		for g, texte := range namen {
			for _, x := range texte {
				if strings.Contains(alles, x) != slices.Contains(darf, g) {
					t.Errorf("%s: %q sichtbar=%v", rolle, x, strings.Contains(alles, x))
				}
			}
		}
		if strings.Contains(alles, "pbkdf2") {
			t.Errorf("%s bekommt Passwort-Hashes", rolle)
		}
		if rolle != "admin" && (strings.Contains(alles, `"benutzer":[`) || strings.Contains(alles, `"aufloesung"`)) {
			t.Errorf("%s bekommt Verwaltungsdaten", rolle)
		}
	}
	p.will("eltern", "GET", "pruefen?geraet=lap&domain=x.example", nil, 404, nil)
	p.will("mitglied", "GET", "pruefen?geraet=tab&domain=x.example", nil, 404, nil)
	p.will("mitglied", "GET", "pruefen?geraet=192.168.1.30&domain=x.example", nil, 404, nil)

	// Benennen führt die bisherigen Zahlen weiter.
	p.will("admin", "PUT", "geraete/192.168.1.99", map[string]any{"name": "Drucker", "symbol": "server", "gruppe": "", "ips": []string{"192.168.1.99"}}, 200, nil)
	_, b := p.ruf("admin", "GET", "statistik", nil, nil)
	if strings.Contains(string(b), `"192.168.1.99":`) || !strings.Contains(string(b), "192.168.1.99.geheim.example") {
		t.Errorf("Zahlen nicht übernommen: %s", b)
	}
}

func TestFreigabeAnfragen(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	p.will("mitglied", "POST", "anfragen", map[string]any{"geraet": "tab", "domain": "x.example"}, 403, nil)
	p.will("mitglied", "POST", "anfragen", map[string]any{"geraet": "mia", "domain": "alle.example"}, 200, nil)
	p.will("mitglied", "POST", "anfragen", map[string]any{"geraet": "mia", "domain": "alle.example"}, 200, nil)
	l := p.s.Anfragen.Alle()
	if len(l) != 1 {
		t.Fatalf("%d Anfragen", len(l))
	}
	var e struct{ Blockiert bool }
	p.will("mitglied", "GET", "pruefen?geraet=mia&domain=alle.example", nil, 200, &e)
	if !e.Blockiert {
		t.Fatal("war schon erlaubt")
	}
	p.will("eltern", "POST", "anfragen/"+l[0].ID, map[string]any{"erlauben": true}, 200, nil)
	p.will("mitglied", "GET", "pruefen?geraet=mia&domain=alle.example", nil, 200, &e)
	if e.Blockiert || len(p.s.Anfragen.Alle()) != 0 {
		t.Error("Freigabe wirkt nicht")
	}
	p.will("eltern", "GET", "pruefen?geraet=tab&domain=alle.example", nil, 200, &e)
	if !e.Blockiert {
		t.Error("Freigabe gilt auch für andere Geräte")
	}
	// Eltern entscheiden nicht über fremde Geräte.
	if err := p.s.Anfragen.Stelle(Benutzer{ID: "z"}, Wunsch{Geraet: "lap", Domain: "y.example"}); err != nil {
		t.Fatal(err)
	}
	p.will("eltern", "POST", "anfragen/"+p.s.Anfragen.Alle()[0].ID, map[string]any{"erlauben": true}, 403, nil)
}

func TestKonten(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	p.will("", "POST", "einrichten", map[string]any{"name": "Zweiter", "passwort": pw}, 409, nil)
	alle := p.s.Konten.Alle()
	id := func(n string) string {
		return alle[slices.IndexFunc(alle, func(b Benutzer) bool { return b.Name == n })].ID
	}
	p.will("admin", "PUT", "benutzer", map[string]any{"name": "GAST", "rolle": "gast", "passwort": pw}, 400, nil)
	p.will("admin", "PUT", "benutzer", map[string]any{"name": "kurz", "rolle": "gast", "passwort": "1234567"}, 400, nil)
	p.will("admin", "PUT", "benutzer", map[string]any{"name": "x", "rolle": "chef", "passwort": pw}, 400, nil)
	p.will("admin", "PUT", "benutzer", map[string]any{"id": id("Robin"), "name": "Robin", "rolle": "gast"}, 400, nil)
	p.will("admin", "DELETE", "benutzer/"+id("Robin"), nil, 400, nil)

	// Eine geänderte Rolle gilt sofort, ein entfernter Benutzer ist sofort draußen.
	p.will("admin", "PUT", "benutzer", map[string]any{"id": id("eltern"), "name": "eltern", "rolle": "gast"}, 200, nil)
	p.will("eltern", "GET", "protokoll", nil, 403, nil)
	p.will("admin", "DELETE", "benutzer/"+id("eltern"), nil, 200, nil)
	p.will("eltern", "GET", "stand", nil, 401, nil)

	p.will("mitglied", "POST", "passwort", map[string]any{"alt": "falsch", "neu": "neues-passwort"}, 400, nil)
	p.will("mitglied", "POST", "passwort", map[string]any{"alt": pw, "neu": "neues-passwort"}, 200, nil)
	p.will("mitglied", "GET", "stand", nil, 200, nil)
	p.will("", "POST", "anmelden", map[string]any{"name": "mitglied", "passwort": pw}, 401, nil)

	// Anmeldungen überstehen einen Neustart, liegen aber nicht lesbar in der Datei.
	roh, _ := os.ReadFile(filepath.Join(p.ordner, "benutzer.json"))
	if bytes.Contains(roh, []byte(p.token["admin"])) || bytes.Contains(roh, []byte(pw)) {
		t.Error("Token oder Passwort steht im Klartext in der Datei")
	}
	k, err := OeffneKonten(p.ordner)
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := k.Wer(p.token["admin"]); !ok || b.Rolle != Admin {
		t.Error("nach dem Neustart abgemeldet")
	}
	p.will("admin", "POST", "abmelden", nil, 200, nil)
	p.will("admin", "GET", "stand", nil, 401, nil)
}

func TestAnmeldenBremstUndFremdeSeiten(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	if st, _ := p.ruf("admin", "POST", "pause", map[string]any{"minuten": 5}, map[string]string{"Origin": "https://boese.example"}); st != 403 {
		t.Errorf("fremde Seite durfte schalten: %d", st)
	}
	for range 5 {
		p.will("", "POST", "anmelden", map[string]any{"name": "Robin", "passwort": "falsch"}, 401, nil)
	}
	p.will("", "POST", "anmelden", map[string]any{"name": "Robin", "passwort": pw}, 429, nil)
}

func TestVerwalten(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	p.will("admin", "PUT", "netze", map[string]any{"name": "Gast", "bereich": "192.168.20.7/24"}, 200, nil)
	p.will("admin", "PUT", "netze", map[string]any{"name": "Kaputt", "bereich": "192.168.20"}, 400, nil)
	if n := p.s.Kern.Einstellungen().Netze; len(n) != 1 || n[0].Bereich != "192.168.20.0/24" {
		t.Errorf("%+v", n)
	}
	p.will("admin", "PUT", "geraete/neu", map[string]any{"name": "Doppelt", "symbol": "tv", "gruppe": "", "ips": []string{"192.168.1.21"}}, 400, nil)
	p.will("admin", "PUT", "aufloesung", map[string]any{"modus": "anbieter", "wartezeit_ms": 2000, "anbieter": []any{}}, 400, nil)
	p.will("admin", "PUT", "listen", map[string]any{"adresse": "http://unsicher.example/x"}, 400, nil)
	p.will("admin", "PUT", "listen", map[string]any{"katalog": "oisd"}, 200, nil)
	p.will("admin", "PUT", "listen", map[string]any{"katalog": "oisd"}, 400, nil)
	p.will("admin", "DELETE", "gruppen/kinder", nil, 200, nil)
	p.will("admin", "DELETE", "geraete/lap", nil, 200, nil)
	e := p.s.Kern.Einstellungen()
	if len(e.Geraete) != 2 || e.Geraete[0].Gruppe != "" || slices.ContainsFunc(e.Regeln, func(r einstellungen.Regel) bool { return r.ID == "kinder" }) {
		t.Errorf("Reste der Gruppe: %+v %+v", e.Geraete, e.Regeln)
	}
	i := slices.IndexFunc(e.Regeln, func(r einstellungen.Regel) bool { return r.ID == "gemischt" })
	if i < 0 || !slices.Equal(e.Regeln[i].Fuer, []string{"d:mia"}) {
		t.Errorf("gemischte Regel: %+v", e.Regeln)
	}
	p.will("admin", "POST", "frei", map[string]any{"domain": "alle.example", "minuten": 10}, 200, nil)
	if f := p.s.Kern.Einstellungen().Frei; len(f) != 1 || f[0].Bis.IsZero() {
		t.Errorf("%+v", f)
	}
	// Alles steht auch nach einem Neustart in der Datei.
	k, err := kern.Oeffne(p.ordner)
	if err != nil || len(k.Einstellungen().Geraete) != 2 || len(k.Einstellungen().Listen) != 1 {
		t.Errorf("%v", err)
	}
}
