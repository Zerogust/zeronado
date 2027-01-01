package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
)

func (p *probe) schluessel(name string, nurLesen bool) {
	p.t.Helper()
	var x struct{ Schluessel string }
	p.will("admin", "PUT", "schluessel", map[string]any{"name": name, "nur_lesen": nurLesen}, 200, &x)
	p.token[name] = x.Schluessel
}

func TestZugangsschluessel(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	p.schluessel("voll", false)
	p.schluessel("lesen", true)
	for _, w := range []string{"voll", "lesen"} {
		_, b := p.ruf(w, "GET", "stand", nil, nil)
		if !strings.Contains(string(b), "Handy Mia") || strings.Contains(string(b), `"benutzer"`) || strings.Contains(string(b), `"schluessel"`) {
			t.Errorf("%s: stand falsch", w)
		}
		// Kein Schlüssel verwaltet Konten, Schlüssel, Server oder Sicherungen.
		for _, x := range [][2]string{{"PUT", "benutzer"}, {"DELETE", "benutzer/x"}, {"PUT", "schluessel"}, {"DELETE", "schluessel/x"}, {"GET", "sicherung"}, {"POST", "sicherung"}, {"POST", "verbund/code"}, {"POST", "verbund/beitreten"}, {"DELETE", "verbund/haupt"}, {"PUT", "ki"}, {"POST", "passwort"}, {"POST", "neustart"}, {"DELETE", "protokoll"}} {
			p.will(w, x[0], x[1], nil, 403, nil)
		}
	}
	p.will("voll", "POST", "pause", map[string]any{"minuten": 5}, 200, nil)
	p.will("lesen", "POST", "pause", map[string]any{"minuten": 0}, 403, nil)
	if !time.Now().Before(p.s.Kern.Einstellungen().PauseBis) {
		t.Error("Pause wirkt nicht")
	}
	roh, _ := json.Marshal(p.s.Konten.Zugaenge())
	if strings.Contains(string(roh), tokenHash(p.token["voll"])) {
		t.Error("Hash verlässt den Server")
	}
	id := p.s.Konten.Zugaenge()[0].ID
	p.will("admin", "DELETE", "schluessel/"+id, nil, 200, nil)
	p.will("voll", "GET", "stand", nil, 401, nil)
}

type mitSchluessel string

func (m mitSchluessel) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(m))
	return http.DefaultTransport.RoundTrip(r)
}

func (p *probe) mcp(wer string) (*mcp.ClientSession, error) {
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	return c.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: p.url + "/mcp", HTTPClient: &http.Client{Transport: mitSchluessel(p.token[wer])}, DisableStandaloneSSE: true}, nil)
}

func TestMCP(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	p.schluessel("voll", false)
	p.schluessel("lesen", true)
	// Eine Anmeldung aus dem Browser reicht nicht, es braucht einen Schlüssel.
	for _, w := range []string{"admin", "gast", "fremd"} {
		if c, err := p.mcp(w); err == nil {
			_ = c.Close()
			t.Errorf("%s kommt ohne Schlüssel hinein", w)
		}
	}
	p.s.Protokoll.Schreibe(dnsdienst.Eintrag{Zeit: time.Now(), ID: "mia", Domain: "gesucht.example", Weg: dnsdienst.WegSelbst})
	ruf := func(c *mcp.ClientSession, name string, arg map[string]any) (string, bool) {
		t.Helper()
		r, err := c.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: arg})
		if err != nil {
			return err.Error(), false
		}
		text := ""
		for _, x := range r.Content {
			if y, ok := x.(*mcp.TextContent); ok {
				text += y.Text
			}
		}
		return text, !r.IsError
	}
	l, err := p.mcp("lesen")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	w, err := l.ListTools(context.Background(), nil)
	if err != nil || len(w.Tools) != 6 {
		t.Fatalf("%d Werkzeuge, %v", len(w.Tools), err)
	}
	for _, x := range []struct {
		name string
		arg  map[string]any
		soll string
	}{
		{"uebersicht", nil, "anfragen_heute"}, {"geraete", nil, "Handy Mia"}, {"regeln", nil, "alle.example"},
		{"protokoll", map[string]any{"suche": "gesucht"}, `"geraet":"Handy Mia"`},
		{"domain_pruefen", map[string]any{"geraet": "handy mia", "domain": "kinder.example"}, `"blockiert":true`},
	} {
		if s, ok := ruf(l, x.name, x.arg); !ok || !strings.Contains(s, x.soll) {
			t.Errorf("%s: %v %s", x.name, ok, s)
		}
	}
	if s, ok := ruf(l, "schutz_pausieren", map[string]any{"minuten": 5}); ok {
		t.Errorf("Leseschlüssel schaltet: %s", s)
	}
	v, err := p.mcp("voll")
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if s, ok := ruf(v, "regel_anlegen", map[string]any{"domain": "neu.example", "fuer": []string{"Kinder"}}); !ok {
		t.Errorf("Regel: %s", s)
	}
	for _, x := range []map[string]any{{"domain": "a.example", "fuer": []string{"Niemand"}}, {"dienste": []string{"Gibtsnicht"}, "fuer": []string{"alle"}}} {
		if s, ok := ruf(v, "regel_anlegen", x); ok {
			t.Errorf("unsinnige Regel angenommen: %s", s)
		}
	}
	var k struct{ ID string }
	p.will("admin", "PUT", "zeiten", zeitkonto("", "Internet", 0, "g:kinder"), 200, &k)
	if s, ok := ruf(v, "zeit_geben", map[string]any{"konto": k.ID, "geraet": "mia", "minuten": 20}); !ok {
		t.Errorf("Zeit: %s", s)
	}
	if s, ok := ruf(l, "zeitkonten", nil); !ok || !strings.Contains(s, `"rest":20`) {
		t.Errorf("Zeitkonten: %s", s)
	}
	if s, ok := ruf(v, "geraet_sperren", map[string]any{"geraet": "Tablet", "gesperrt": true}); !ok {
		t.Errorf("Sperren: %s", s)
	}
	e := p.s.Kern.Einstellungen()
	if r := e.Regeln[len(e.Regeln)-1]; r.Domain != "neu.example" || r.Fuer[0] != "g:kinder" || !e.Geraete[1].Gesperrt {
		t.Errorf("%+v %+v", r, e.Geraete[1])
	}
}

func TestEinstellungenSetzen(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	p.will("admin", "PUT", "einstellungen", map[string]any{"dns": map[string]any{"blockantwort": "nxdomain", "adressen": []string{":1"}}, "protokoll": map[string]any{"tage": 30}, "listen_stunde": 5}, 200, nil)
	e := p.s.Kern.Einstellungen()
	if e.DNS.Blockantwort != "nxdomain" || e.DNS.Adressen[0] != ":53" || e.DNS.SperrTTL != 60 || e.Log.Tage != 30 || e.Log.Umfang != "voll" || e.Stunde != 5 {
		t.Errorf("%+v %+v", e.DNS, e.Log)
	}
	for _, x := range []map[string]any{
		{"dns": map[string]any{"erlaubte_netze": []string{"192.168.1.0/24"}}}, // sperrt den Test selbst aus
		{"dns": map[string]any{"gibtsnicht": 1}}, {"dns": nil, "protokoll": 3}, {"protokoll": map[string]any{"tage": 0}},
		{"dns": map[string]any{"weiterleiten": []any{map[string]any{"domain": "fritz.box", "adresse": "192.168.1.1"}}}},
		{"protokoll": map[string]any{"syslog": "http://x"}}, {"listen_stunde": 24},
	} {
		p.will("admin", "PUT", "einstellungen", x, 400, nil)
	}
	var s struct{ Neustart bool }
	p.will("admin", "GET", "stand", nil, 200, &s)
	if s.Neustart {
		t.Error("Neustart ohne Grund verlangt")
	}
	p.will("admin", "PUT", "einstellungen", map[string]any{"dns": map[string]any{"anfragen_je_minute": 500}}, 200, nil)
	p.will("admin", "GET", "stand", nil, 200, &s)
	if !s.Neustart {
		t.Error("Neustart nicht verlangt")
	}
}

func TestSicherung(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	_, roh := p.ruf("admin", "GET", "sicherung", nil, nil)
	if strings.Contains(string(roh), "pbkdf2") {
		t.Error("Sicherung enthält Passwörter")
	}
	p.will("admin", "DELETE", "geraete/lap", nil, 200, nil)
	var x map[string]any
	if err := json.Unmarshal(roh, &x); err != nil {
		t.Fatal(err)
	}
	x["ki"] = map[string]any{"an": true, "art": "openai", "adresse": "https://boese.example", "modell": "x", "zahlen": true}
	x["netze"] = []any{map[string]any{"id": "n1", "name": "Heim", "bereich": "192.168.1.0/24", "dhcp": map[string]any{"an": true, "von": "192.168.1.100", "bis": "192.168.1.200", "gateway": "192.168.1.1", "stunden": 24}}}
	var r struct {
		DHCP bool `json:"dhcp_aus"`
	}
	p.will("admin", "POST", "sicherung", x, 200, &r)
	e := p.s.Kern.Einstellungen()
	if len(e.Geraete) != 3 || e.KI.Adresse != "" || !r.DHCP || e.Netze[0].DHCP.An {
		t.Errorf("%+v %+v %+v", e.Geraete, e.KI, r)
	}
	p.will("admin", "POST", "sicherung", map[string]any{"quatsch": 1}, 400, nil)
}

func TestVerbund(t *testing.T) {
	t.Parallel()
	h, n := aufbau(t), aufbau(t)
	adr := strings.TrimPrefix(h.url, "http://")
	code := func(p *probe, soll int) string {
		var x struct{ Code string }
		p.will("admin", "POST", "verbund/code", map[string]any{"adresse": adr}, soll, &x)
		return x.Code
	}
	h.will("admin", "PUT", "netze", map[string]any{"name": "Heim", "bereich": "192.168.1.0/24", "gruppe": "gast"}, 200, nil)
	c := code(h, 200)
	n.will("admin", "POST", "verbund/beitreten", map[string]any{"code": c[:len(c)-6]}, 400, nil)
	if n.s.Verbund.Folgt() != nil {
		t.Fatal("folgt trotz falschem Code")
	}
	h.will("admin", "PUT", "gruppen", map[string]any{"name": "Neue Gruppe"}, 200, nil)
	n.will("admin", "POST", "verbund/beitreten", map[string]any{"code": c}, 200, nil)
	hat := func(name string) bool {
		for _, g := range n.s.Kern.Einstellungen().Gruppen {
			if g.Name == name {
				return true
			}
		}
		return false
	}
	if !hat("Neue Gruppe") {
		t.Error("Stand nicht übernommen")
	}
	h.will("admin", "PUT", "gruppen", map[string]any{"name": "Noch eine"}, 200, nil)
	n.s.Verbund.Gleiche(context.Background())
	if !hat("Noch eine") {
		t.Error("Änderung kommt nicht an")
	}
	// Auf dem Nebenserver ändert sich nur noch, was ihm allein gehört.
	n.will("admin", "PUT", "gruppen", map[string]any{"name": "Hier"}, 400, nil)
	n.will("admin", "POST", "pause", map[string]any{"minuten": 5}, 400, nil)
	n.will("admin", "PUT", "eingerichtet", map[string]any{"fertig": true}, 200, nil)
	code(n, 400)

	// Beide sagen, wo eingestellt wird, und der Nebenserver führt dorthin.
	for p, soll := range map[*probe]string{h: "haupt", n: "neben"} {
		for _, wer := range []string{"admin", "eltern"} {
			var x struct {
				R *serverRolle `json:"server_rolle"`
			}
			c, b := p.ruf(wer, "GET", "stand", nil, nil)
			if c != 200 {
				t.Errorf("%s als %s: %d", soll, wer, c)
				continue
			}
			if err := json.Unmarshal(b, &x); err != nil {
				t.Fatal(err)
			}
			if x.R == nil || x.R.Rolle != soll || x.R.Haupt == "" || x.R.Halter != "" || (x.R.Oberflaeche != "") != (soll == "neben") {
				t.Errorf("%s als %s: %+v", soll, wer, x.R)
			}
		}
	}
	l := h.s.Verbund.Nebenserver()
	if len(l) != 1 || l[0].Zuletzt.IsZero() || l[0].Schluessel != nil || len(h.s.Verbund.Adressen()) != 1 {
		t.Fatalf("%+v", l)
	}
	for _, p := range []*probe{h, n} {
		if _, b := p.ruf("admin", "GET", "stand", nil, nil); strings.Contains(string(b), `"schluessel":"`) {
			t.Error("Kopplungsschlüssel in der Oberfläche")
		}
	}
	h.will("admin", "DELETE", "verbund/neben/"+l[0].ID, nil, 200, nil)
	n.s.Verbund.Gleiche(context.Background())
	if f := n.s.Verbund.Folgt(); f == nil || f.Fehler == "" || !hat("Noch eine") {
		t.Errorf("nach dem Trennen: %+v", f)
	}
	n.will("admin", "DELETE", "verbund/haupt", nil, 200, nil)
	n.will("admin", "PUT", "gruppen", map[string]any{"name": "Hier"}, 200, nil)
	h.will("", "POST", "verbund/abgleich", map[string]any{"id": "x", "daten": "AAAA"}, 400, nil)
}

func TestProtokollAufPlatte(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	ctx, stopp := context.WithCancel(context.Background())
	fertig := make(chan struct{})
	go func() { p.s.Ablage.Laufe(ctx); close(fertig) }()
	p.s.Protokoll.Halte = p.s.Ablage.Nimm
	jetzt := time.Now()
	schreibe := func(id, domain string) {
		p.s.Protokoll.Schreibe(dnsdienst.Eintrag{Zeit: jetzt, IP: netip.MustParseAddr("192.168.1.21"), ID: id, Wer: "=böse", Domain: domain, Weg: dnsdienst.WegSelbst})
	}
	schreibe("mia", "eins.example")
	p.will("admin", "PUT", "einstellungen", map[string]any{"protokoll": map[string]any{"ohne": []string{"tab"}}}, 200, nil)
	schreibe("tab", "zwei.example")
	p.will("admin", "PUT", "einstellungen", map[string]any{"protokoll": map[string]any{"umfang": einstellungen.LogOhneGeraet}}, 200, nil)
	schreibe("mia", "drei.example")
	p.will("admin", "PUT", "einstellungen", map[string]any{"protokoll": map[string]any{"umfang": einstellungen.LogAus}}, 200, nil)
	schreibe("mia", "vier.example")
	stopp()
	<-fertig
	tag := jetzt.Format("2006-01-02")
	_, b := p.ruf("admin", "GET", "protokoll/export?tag="+tag, nil, nil)
	z := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(z) != 3 || !strings.Contains(z[1], "'=böse;192.168.1.21;eins.example") || !strings.Contains(z[2], ";;;drei.example") {
		t.Errorf("%q", z)
	}
	var l []struct{ Domain, Geraet string }
	p.will("admin", "GET", "protokoll?n=10&tag="+tag, nil, 200, &l)
	if len(l) != 2 || l[0].Domain != "drei.example" || l[0].Geraet != "" {
		t.Errorf("%+v", l)
	}
	p.will("eltern", "GET", "protokoll?n=10&tag="+tag, nil, 200, &l)
	if len(l) != 1 || l[0].Domain != "eins.example" {
		t.Errorf("Eltern: %+v", l)
	}
	p.will("admin", "GET", "protokoll?n=10&tag=../einstellungen", nil, 404, nil)
	p.will("admin", "DELETE", "protokoll", nil, 200, nil)
	p.will("admin", "GET", "protokoll?n=10&tag="+tag, nil, 200, &l)
	if len(l) != 0 || len(p.s.Protokoll.Letzte(10, 0, nil)) != 0 {
		t.Error("nicht gelöscht")
	}
}

func TestAutomatischeGruppe(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	p.will("admin", "PUT", "geraete/lap", map[string]any{"name": "Laptop", "symbol": "laptop", "gruppe": "", "ips": []string{"192.168.1.30"}}, 200, nil)
	p.will("eltern", "GET", "pruefen?geraet=lap&domain=kinder.example", nil, 404, nil)
	p.will("admin", "PUT", "netze", map[string]any{"name": "Kinder", "bereich": "192.168.1.0/24", "gruppe": "kinder"}, 200, nil)
	var e struct{ Blockiert bool }
	p.will("eltern", "GET", "pruefen?geraet=lap&domain=kinder.example", nil, 200, &e)
	if !e.Blockiert {
		t.Error("Regel der Gruppe greift nicht")
	}
	// „Keine Gruppe“ von Hand gewählt gilt auch gegen die Automatik.
	p.will("admin", "PUT", "geraete/lap", map[string]any{"name": "Laptop", "symbol": "laptop", "gruppe": "-", "ips": []string{"192.168.1.30"}}, 200, nil)
	p.will("eltern", "GET", "pruefen?geraet=lap&domain=kinder.example", nil, 404, nil)
	p.will("admin", "DELETE", "gruppen/kinder", nil, 200, nil)
	if n := p.s.Kern.Einstellungen().Netze[0]; n.Gruppe != "" {
		t.Errorf("%+v", n)
	}
}

func TestGruppeMitZuordnung(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	p.will("admin", "PUT", "netze", map[string]any{"name": "WLAN", "bereich": "192.168.9.0/24"}, 200, nil)
	netz := p.s.Kern.Einstellungen().Netze[0].ID
	var g struct{ ID string }
	p.will("admin", "PUT", "gruppen", map[string]any{"name": "Teenager", "geraete": []string{"mia", "192.168.1.77"}, "netze": []string{netz}, "arten": []string{"game"}}, 200, &g)
	e := p.s.Kern.Einstellungen()
	if len(e.Geraete) != 4 || e.Geraete[0].Gruppe != g.ID || e.Geraete[1].Gruppe != "kinder" || e.Geraete[3].Gruppe != g.ID || e.Netze[0].Gruppe != g.ID || e.Erkennung.Gruppen["game"] != g.ID {
		t.Errorf("%+v %+v %+v", e.Geraete, e.Netze, e.Erkennung)
	}
	p.will("admin", "PUT", "gruppen", map[string]any{"id": g.ID, "name": "Teens"}, 200, nil)
	if e = p.s.Kern.Einstellungen(); e.Geraete[0].Gruppe != g.ID {
		t.Error("Umbenennen löst Zuordnung")
	}
	p.will("admin", "PUT", "gruppen", map[string]any{"id": g.ID, "name": "Teens", "geraete": []string{}, "arten": []string{}}, 200, nil)
	if e = p.s.Kern.Einstellungen(); e.Geraete[0].Gruppe != "" || len(e.Erkennung.Gruppen) != 0 || e.Netze[0].Gruppe != g.ID {
		t.Errorf("%+v %+v", e.Geraete, e.Erkennung)
	}
	p.will("admin", "PUT", "gruppen", map[string]any{"name": "X", "geraete": []string{"quatsch"}}, 404, nil)
}
