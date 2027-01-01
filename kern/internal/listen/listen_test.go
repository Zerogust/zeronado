package listen

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTreffer(t *testing.T) {
	x := NeuerIndex(2)
	a := "[Adblock Plus]\r\n! Kommentar\r\n||werbung.example^\r\n@@||gut.werbung.example^\r\n||wichtig.example^$important\r\n||typ.example^$dnstype=A\r\n||stern-*.example^\r\n/regex/\r\n|genau.example^\r\n"
	b := "# Hosts\n127.0.0.1 localhost\n0.0.0.0 hosts.example # Notiz\nplain.example\n*.wild.example\nwerbung.example\nwerbung.example\n"
	for i, s := range []string{a, b} {
		if err := x.Lies(i, strings.NewReader(s)); err != nil {
			t.Fatal(err)
		}
	}
	for name, soll := range map[string]uint32{
		"werbung.example": 3, "a.b.werbung.example": 3, "nichtwerbung.example": 0, "example": 0,
		"gut.werbung.example": 2, "x.gut.werbung.example": 2, // Ausnahme gilt nur für die eigene Liste
		"wichtig.example": 1, "typ.example": 0, "genau.example": 1, "unter.genau.example": 0,
		"hosts.example": 2, "unter.hosts.example": 0, "plain.example": 2, "x.plain.example": 2, "x.wild.example": 2, "localhost": 0,
	} {
		if ist := x.Treffer(name); ist != soll {
			t.Errorf("%s: %b statt %b", name, ist, soll)
		}
	}
	if x.Anzahl[0] != 3 || x.Anzahl[1] != 4 || x.Ausgel[0] != 3 {
		t.Errorf("gezählt %v, ausgelassen %v", x.Anzahl, x.Ausgel)
	}
}

func TestPruefeListeMitIPs(t *testing.T) {
	if err := PruefeListe(strings.NewReader("||a.example^\n||192.0.2.1^\n||192.0.2.2^\n192.0.2.3\n")); err != nil {
		t.Error(err)
	}
	if PruefeListe(strings.NewReader("||192.0.2.1^\n")) == nil {
		t.Error("nur IP-Adressen angenommen")
	}
}

func TestKategorien(t *testing.T) {
	k, err := LiesKategorien(strings.NewReader(`{"blocked_services":[{"name":"Video","group":"streaming","rules":["||video.example^","||cdn-*.example^"]},{"name":"Egal","group":"cdn","rules":["||egal.example^"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for name, soll := range map[string]string{"video.example": "Streaming", "m.video.example": "Streaming", "notvideo.example": "", "egal.example": ""} {
		if ist, _ := k.Von(name); ist != soll {
			t.Errorf("%s: %q", name, ist)
		}
	}
	if err := k.LiesListe("Glücksspiel", strings.NewReader("||wette.example^\n||video.example^\n")); err != nil {
		t.Fatal(err)
	}
	if kat, d := k.Von("m.video.example"); kat != "Streaming" || d != "Video" {
		t.Errorf("Dienst verdrängt: %q %q", kat, d)
	}
	if kat, _ := k.Von("www.wette.example"); kat != "Glücksspiel" {
		t.Errorf("Liste fehlt: %q", kat)
	}
	if kat, _ := (*Kategorien)(nil).Von("x.example"); kat != "" {
		t.Error(kat)
	}
}

type umleitung func(*http.Request) (*http.Response, error)

func (u umleitung) RoundTrip(r *http.Request) (*http.Response, error) { return u(r) }

// Fällt GitHub aus, kommt HaGeZis Liste vom Spiegel und liegt trotzdem unter
// der eingestellten Adresse. Fremde Adressen gehen nie an einen Spiegel.
func TestHoleVomSpiegel(t *testing.T) {
	var gefragt []string
	c := &http.Client{Transport: umleitung(func(r *http.Request) (*http.Response, error) {
		gefragt = append(gefragt, r.URL.Host)
		a := &http.Response{StatusCode: 404, Status: "404 Not Found", Body: io.NopCloser(strings.NewReader("")), Request: r}
		if r.URL.String() == "https://codeberg.org/hagezi/mirror2/raw/branch/main/dns-blocklists/adblock/pro.txt" {
			a.StatusCode, a.Body = 200, io.NopCloser(strings.NewReader("||a.example^\n"))
		}
		return a, nil
	})}
	l := &Lager{Ordner: t.TempDir(), Clients: []*http.Client{c}}
	adresse := "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/pro.txt"
	if err := l.Hole(context.Background(), adresse, PruefeListe); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.Alter(adresse); !ok || strings.Join(gefragt, " ") != "raw.githubusercontent.com gitlab.com codeberg.org" {
		t.Error(ok, gefragt)
	}
	gefragt = nil
	if l.Hole(context.Background(), "https://raw.githubusercontent.com/anders/liste/main/x.txt", PruefeListe) == nil || len(gefragt) != 1 {
		t.Error(gefragt)
	}
}

func TestHoleBehaeltAlteFassung(t *testing.T) {
	inhalt := "||a.example^\n"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, inhalt) }))
	defer s.Close()
	l := &Lager{Ordner: t.TempDir(), Clients: []*http.Client{s.Client()}}
	if err := l.Hole(context.Background(), s.URL, PruefeListe); err != nil {
		t.Fatal(err)
	}
	for _, inhalt = range []string{"", "<html><body>Fehler</body></html>\n"} {
		if l.Hole(context.Background(), s.URL, PruefeListe) == nil {
			t.Errorf("%q wurde angenommen", inhalt)
		}
	}
	f, err := l.Oeffne(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if b, _ := io.ReadAll(f); string(b) != "||a.example^\n" {
		t.Errorf("alte Fassung verloren: %q", b)
	}
}
