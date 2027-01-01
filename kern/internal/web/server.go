// Package web enthält Oberfläche und Schnittstelle. Browser und Handy-App
// benutzen dieselben Adressen unter /api/.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"dnsblocker/internal/aktuell"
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
	"dnsblocker/internal/nutzung"
	"dnsblocker/internal/probelauf"
	"dnsblocker/internal/proxy"
	"dnsblocker/internal/schutzcheck"
	sicherungen "dnsblocker/internal/sicherung"
	"dnsblocker/internal/statistik"
	"dnsblocker/internal/verbund"
	"dnsblocker/internal/verschluesselt"
	"dnsblocker/internal/waechter"
	"dnsblocker/internal/zeiten"
)

//go:embed ui
var ui embed.FS

type fehler struct {
	Status int
	Text   string
}

func (f fehler) Error() string { return f.Text }

func falsch(s string) error { return fehler{http.StatusBadRequest, s} }

var (
	errUnbekannt = fehler{http.StatusNotFound, "Das gibt es nicht mehr."}
	errRecht     = fehler{http.StatusForbidden, "Dafür fehlt dir das Recht."}
	errAnmelden  = fehler{http.StatusUnauthorized, "Bitte melde dich an."}
)

type Server struct {
	Kern      *kern.Kern
	Konten    *Konten
	Anfragen  *Anfragen
	Statistik *statistik.Statistik
	Protokoll *dnsdienst.Protokoll
	Reserve   *dnsdienst.Reserve
	Speicher  *dnsdienst.Speicher // fehlt in Tests
	DHCP      *dhcp.Dienst
	KI        *ki.Dienst
	Start     time.Time
	Ablage    *dnsdienst.Ablage
	Erkennung *erkennung.Dienst
	Verbund   *verbund.Verbund
	Zeiten    *zeiten.Buch
	Nutzung   *nutzung.Buch
	Probe     *probelauf.Buch
	Ausfall   *ausfall.Dienst
	dnsTest   dnsTest
	tempo     tempoBuch
	Programm  string          // Fassung
	Aktuell   *aktuell.Dienst // fehlt in Tests
	Betrug    *betrug.Schutz
	Meldungen *meldungen.Dienst
	Waechter  *waechter.Dienst
	Check     *schutzcheck.Dienst
	IPv6      *ipv6.Dienst
	Sicherung *sicherungen.Dienst
	Unterwegs *verschluesselt.Dienst
	Webfilter *proxy.Dienst
	// Beginn ist der Stand, mit dem der DNS-Dienst gestartet ist.
	Beginn einstellungen.DNS
	// Neustart fehlt, wenn sich das Programm nicht selbst neu starten kann.
	Neustart func()

	port80      atomic.Bool
	seiteFehler atomic.Value // string
	nurSeite    http.Handler // für Port 80

	// Ordner ist der Datenordner, für die Anzeige des freien Platzes.
	Ordner string
	last   auslastung

	webprotokoll webprotokoll
	webregeln    atomic.Value // string, Fehler beim Laden

	auchLokal  bool // nur für Tests: Kopplung über 127.0.0.1
	mu         sync.Mutex
	fehlschlag map[netip.Addr]versuche
	pruefend   int // laufende und wartende Passwortprüfungen

	// Pflegebuch gehört zur Listenpflege durch die KI.
	Pflegebuch      *Pflegebuch
	kandidatenZeit  time.Time
	kandidatenListe []string
}

type versuche struct {
	zahl int
	bis  time.Time
}

const cookie = "dnsblocker"

// anfrage bündelt, was ein Handler braucht.
type anfrage struct {
	*http.Request
	w      http.ResponseWriter
	b      Benutzer
	token  string
	sichtb sicht
	zugang *Zugang // gesetzt, wenn ein Programm mit Schlüssel fragt
}

func (a *anfrage) lies(ziel any) error {
	d := json.NewDecoder(http.MaxBytesReader(a.w, a.Body, 64<<10))
	d.DisallowUnknownFields()
	if err := d.Decode(ziel); err != nil {
		return falsch("Die Anfrage ist unvollständig oder fehlerhaft.")
	}
	return nil
}

type handler func(*anfrage) (any, error)

// Handler baut alle Wege auf.
func (s *Server) Handler() http.Handler {
	s.fehlschlag = map[netip.Addr]versuche{}
	if s.Pflegebuch == nil {
		s.Pflegebuch, _ = OeffnePflege("")
	}
	m := http.NewServeMux()
	offen := func(weg string, h handler) { m.HandleFunc(weg, s.weg(nil, h, false)) }
	fuer := func(weg string, h handler, rollen ...string) { m.HandleFunc(weg, s.weg(rollen, h, true)) }
	// mensch nimmt keine Schlüssel an, nur angemeldete Personen.
	mensch := func(weg string, h handler, rollen ...string) { m.HandleFunc(weg, s.weg(rollen, h, false)) }
	jeder := []string{Admin, Eltern, Mitglied, Gast}

	offen("GET /api/ich", s.ich)
	offen("POST /api/einrichten", s.einrichten)
	offen("POST /api/anmelden", s.anmeldenMitCode)
	mensch("GET /api/einmalcode", s.einmalcodeStand, jeder...)
	mensch("POST /api/einmalcode", s.einmalcodeNeu, jeder...)
	mensch("POST /api/einmalcode/bestaetigen", s.einmalcodeBestaetigen, jeder...)
	mensch("POST /api/einmalcode/notfallcodes", s.einmalcodeNotfall, jeder...)
	mensch("POST /api/einmalcode/aus", s.einmalcodeAus, jeder...)
	mensch("DELETE /api/benutzer/{id}/einmalcode", s.einmalcodeZuruecksetzen, Admin)
	mensch("POST /api/schutzcheck", s.checkBeginnen, jeder...)
	mensch("GET /api/schutzcheck/{token}", s.checkErgebnis, jeder...)
	fuer("GET /api/schutzcheck", s.checkStand, Admin)
	fuer("GET /api/geraete/vorschlaege", s.geraetVorschlaege, Admin)
	fuer("POST /api/geraete/{id}/mac", s.geraetMAC, Admin)
	fuer("GET /api/ipv6", s.ipv6Stand, Admin)
	mensch("PUT /api/ipv6", s.ipv6Setzen, Admin)
	fuer("POST /api/ipv6/pruefen", s.ipv6Pruefen, Admin)
	fuer("GET /api/stolperfallen", s.stolperfallen, Admin, Eltern)
	mensch("GET /api/autosicherung", s.autoSicherung, Admin)
	mensch("PUT /api/autosicherung", s.autoSicherungSetzen, Admin)
	mensch("POST /api/autosicherung/test", s.autoSicherungTun((*sicherungen.Dienst).Teste), Admin)
	mensch("POST /api/autosicherung/jetzt", s.autoSicherungTun((*sicherungen.Dienst).Jetzt), Admin)
	mensch("PUT /api/autosicherung/geheimnis/{art}", s.autoSicherungGeheimnis, Admin)
	mensch("POST /api/import", s.einfuhr, Admin)
	mensch("GET /api/unterwegs", s.unterwegsStand, Admin)
	mensch("PUT /api/unterwegs", s.unterwegsSetzen, Admin)
	mensch("PUT /api/unterwegs/zugaenge", s.zugangSetzen, Admin)
	mensch("DELETE /api/unterwegs/zugaenge/{id}", s.zugangLoeschen, Admin)
	mensch("POST /api/unterwegs/zugaenge/{id}/profil", s.zugangProfil, Admin)
	mensch("GET /api/webfilter", s.webfilterStand, Admin)
	mensch("PUT /api/webfilter", s.webfilterSetzen, Admin)
	mensch("GET /api/webfilter/zertifikat", s.webfilterZertifikat, Admin)
	mensch("POST /api/webfilter/zertifikat", s.webfilterErneuern, Admin)
	mensch("POST /api/abmelden", s.abmelden, jeder...)
	mensch("POST /api/passwort", s.passwort, jeder...)
	fuer("GET /api/stand", s.stand, jeder...)
	fuer("GET /api/statistik", s.statistik, Admin, Eltern, Mitglied)
	fuer("GET /api/apps", s.apps, Admin, Eltern, Mitglied)
	fuer("GET /api/protokoll", s.protokoll, Admin, Eltern, Mitglied)
	fuer("GET /api/pruefen", s.pruefen, Admin, Eltern, Mitglied)
	fuer("POST /api/anfragen", s.anfrageStellen, Mitglied)
	fuer("POST /api/anfragen/{id}", s.anfrageEntscheiden, Admin, Eltern)
	fuer("PUT /api/regeln", s.regelSetzen, Admin, Eltern)
	fuer("DELETE /api/regeln/{id}", s.regelLoeschen, Admin, Eltern)
	fuer("PUT /api/zeiten", s.zeitSetzen, Admin, Eltern)
	fuer("DELETE /api/zeiten/{id}", s.zeitLoeschen, Admin, Eltern)
	fuer("POST /api/zeiten/{id}/bonus", s.zeitBonus, Admin, Eltern)
	fuer("POST /api/lernen", s.befristet(func(k *einstellungen.Kinder) *[]einstellungen.Lernzeit { return &k.Lernen }), Admin, Eltern)
	fuer("POST /api/ruhe", s.befristet(func(k *einstellungen.Kinder) *[]einstellungen.Lernzeit { return &k.Ruhe }), Admin, Eltern)
	fuer("PUT /api/kinder", s.kinderSetzen, Admin, Eltern)
	offen("GET /api/hier", s.hier)
	offen("POST /api/hier/anfrage", s.hierAnfragen)
	fuer("POST /api/geraete/{id}/schutz", s.geraetSchutz, Admin, Eltern)
	fuer("PUT /api/geraete/{id}", s.geraetSetzen, Admin)
	fuer("DELETE /api/geraete/{id}", s.geraetLoeschen, Admin)
	fuer("PUT /api/gruppen", s.gruppeSetzen, Admin)
	fuer("DELETE /api/gruppen/{id}", s.gruppeLoeschen, Admin)
	fuer("PUT /api/netze", s.netzSetzen, Admin)
	fuer("DELETE /api/netze/{id}", s.netzLoeschen, Admin)
	fuer("POST /api/pause", s.pause, Admin)
	fuer("POST /api/frei", s.freigeben, Admin)
	fuer("DELETE /api/frei/{domain}", s.freiZurueck, Admin)
	fuer("PUT /api/listen", s.listeSetzen, Admin)
	fuer("POST /api/listen/laden", func(*anfrage) (any, error) { s.Kern.LadeNeu(); return nil, nil }, Admin)
	fuer("DELETE /api/listen/{id}", s.listeLoeschen, Admin)
	fuer("PUT /api/aufloesung", s.aufloesung, Admin)
	fuer("POST /api/aufloesung/ordnen", s.tempoJetzt, Admin)
	fuer("GET /api/zwischenspeicher", s.speicherStand, Admin)
	fuer("DELETE /api/zwischenspeicher", s.speicherLeeren, Admin)
	mensch("PUT /api/benutzer", s.benutzerSetzen, Admin)
	mensch("DELETE /api/benutzer/{id}", s.benutzerLoeschen, Admin)
	mensch("PUT /api/schluessel", s.schluesselNeu, Admin)
	mensch("DELETE /api/schluessel/{id}", s.schluesselLoeschen, Admin)
	fuer("PUT /api/einstellungen", s.einstellungenSetzen, Admin)
	fuer("GET /api/protokoll/export", s.protokollExport, Admin)
	mensch("DELETE /api/protokoll", s.protokollLoeschen, Admin)
	mensch("GET /api/sicherung", s.sicherung, Admin)
	mensch("POST /api/sicherung", s.sicherungEinspielen, Admin)
	mensch("GET /api/verlauf", s.verlauf, Admin)
	mensch("POST /api/verlauf/{id}", s.verlaufZurueck, Admin)
	fuer("GET /api/probe/{geraet}", s.probeStand, Admin, Eltern)
	fuer("POST /api/probe/{geraet}", s.probeStarten, Admin, Eltern)
	fuer("POST /api/probe/{geraet}/frei", s.probeFrei, Admin, Eltern)
	mensch("POST /api/neustart", s.neustart, Admin)
	mensch("POST /api/aktualisierung/pruefen", s.updatePruefen, Admin)
	mensch("PUT /api/aktualisierung", s.updateSetzen, Admin)
	mensch("POST /api/aktualisierung", s.updateStarten, Admin)
	mensch("POST /api/verbund/code", s.verbundCode, Admin)
	mensch("POST /api/verbund/beitreten", s.verbundBeitreten, Admin)
	mensch("POST /api/verbund/erneut", s.verbundErneut, Admin)
	mensch("DELETE /api/verbund/haupt", s.verbundTrennen, Admin)
	mensch("DELETE /api/verbund/neben/{id}", s.verbundEntfernen, Admin)
	mensch("POST /api/verbund/pruefung/{id}", s.verbundPruefen, Admin)
	mensch("DELETE /api/verbund/pruefung/{id}", s.verbundVerwerfen, Admin)
	fuer("GET /api/meldungen", s.meldungen, Admin)
	mensch("PUT /api/meldungen", s.meldungenSetzen, Admin)
	fuer("POST /api/meldungen/gelesen", s.meldungenGelesen, Admin)
	mensch("DELETE /api/meldungen", s.meldungenLeeren, Admin)
	mensch("POST /api/meldungen/{weg}/test", s.meldungenTesten, Admin)
	mensch("PUT /api/meldungen/{weg}/geheimnis", s.meldungenGeheimnis, Admin)
	fuer("GET /api/waechter", s.waechterStand, Admin)
	fuer("PUT /api/waechter", s.waechterSetzen, Admin)
	fuer("GET /api/waechter/{geraet}", s.waechterGeraet, Admin)
	fuer("POST /api/waechter/{geraet}", s.waechterTun, Admin)
	fuer("POST /api/waechter/{geraet}/erklaeren", s.waechterErklaeren, Admin)
	fuer("GET /api/betrug", s.betrugStand, Admin)
	fuer("PUT /api/betrug", s.betrugSetzen, Admin)
	fuer("GET /api/dns-test", s.dnsTestStand, Admin)
	fuer("POST /api/dns-test", s.dnsTesten, Admin)
	fuer("POST /api/dns-frage", s.dnsFrage, Admin)
	fuer("GET /api/ha", s.ha, Admin)
	mensch("PUT /api/ha", s.haSetzen, Admin)
	mensch("POST /api/ha/pruefen", s.haPruefen, Admin)
	mensch("POST /api/ha/uebergeben", s.haUebergeben, Admin)
	offen("POST /api/verbund/abgleich", s.verbundAbgleich) // prüft selbst den Kopplungsschlüssel
	fuer("GET /api/netzwerk", s.netzwerk, Admin)
	fuer("GET /api/router", s.router, Admin)
	fuer("POST /api/netzwerk/suche", s.dhcpSuche, Admin)
	mensch("PUT /api/eingerichtet", s.eingerichtet, Admin)
	mensch("PUT /api/ki", s.kiSetzen, Admin)
	fuer("POST /api/ki/modelle", s.kiModelle, Admin)
	fuer("POST /api/ki/test", s.kiTest, Admin)
	fuer("GET /api/pflege", s.pflegeLesen, Admin)
	mensch("PUT /api/pflege", s.pflegeSetzen, Admin)
	mensch("POST /api/pflege/jetzt", s.pflegeJetzt, Admin)
	fuer("GET /api/pflege/vorschau", s.pflegeVorschau, Admin)
	mensch("POST /api/pflege/vorschlaege", s.pflegeEntscheiden, Admin)
	mensch("DELETE /api/pflege/{domain}", s.pflegeEntfernen, Admin)
	fuer("GET /api/listen/nutzen", s.listenNutzen, Admin)
	fuer("POST /api/ki/erklaeren", s.kiErklaeren, Admin)
	fuer("POST /api/ki/fragen", s.kiFragen, Admin)
	fuer("POST /api/ki/vorschau", s.kiVorschau, Admin)
	m.HandleFunc("GET /api/dienstbild/{name}", s.dienstBild) // öffentliche Zeichen, nichts Eigenes
	m.Handle("/mcp", s.mcp(m))
	m.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { antworte(w, nil, errUnbekannt) })

	oberflaeche, err := fs.Sub(ui, "ui")
	if err != nil {
		panic(err)
	}
	m.Handle("/", dateien(oberflaeche))

	schutz := http.NewCrossOriginProtection()
	seite := schutz.Handler(s.seite(m))
	alles := schutz.Handler(m)
	s.nurSeite = s.rahmen(func(*http.Request) http.Handler { return seite })
	return s.rahmen(func(r *http.Request) http.Handler {
		if s.fuerSeite(r) {
			return seite
		}
		return alles
	})
}

// rahmen setzt die Schutz-Kopfzeilen und prüft das Netz.
func (s *Server) rahmen(weiter func(*http.Request) http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self' http://*."+schutzcheck.Domain+" https://*."+schutzcheck.Domain+"; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-cache")
		if !s.darfZugreifen(r) {
			http.Error(w, "Von dieser Adresse ist kein Zugriff erlaubt.", http.StatusForbidden)
			return
		}
		weiter(r).ServeHTTP(w, r)
	})
}

func adresse(r *http.Request) netip.Addr {
	a, _ := netip.ParseAddrPort(r.RemoteAddr)
	return a.Addr().Unmap().WithZone("")
}

// darfZugreifen lässt nur Netze zu, die auch DNS benutzen dürfen.
func (s *Server) darfZugreifen(r *http.Request) bool {
	ip := adresse(r)
	for _, n := range s.Kern.Einstellungen().DNS.Erlaubt {
		if p, err := netip.ParsePrefix(n); err == nil && p.Contains(ip) {
			return true
		}
	}
	return false
}

// weg prüft Anmeldung und Rolle, bevor h läuft. Ohne Rollen ist der Weg offen.
func (s *Server) weg(rollen []string, h handler, auchProgramme bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a := &anfrage{Request: r, w: w}
		if t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			a.token = t
			if z, ok := s.Konten.Zugang(t); ok {
				a.zugang = &z
			}
		} else if c, err := r.Cookie(cookie); err == nil {
			a.token = c.Value
		}
		angemeldet := false
		if a.zugang != nil {
			if rollen != nil && !auchProgramme {
				antworte(w, nil, fehler{http.StatusForbidden, "Das geht nur in der Oberfläche, nicht mit einem Zugangsschlüssel."})
				return
			}
			if a.zugang.NurLesen && r.Method != http.MethodGet {
				antworte(w, nil, fehler{http.StatusForbidden, "Dieser Schlüssel darf nur lesen."})
				return
			}
			a.b, angemeldet = Benutzer{ID: "schluessel:" + a.zugang.ID, Name: a.zugang.Name, Rolle: Admin}, true
		} else if a.token != "" {
			a.b, angemeldet = s.Konten.Wer(a.token)
		}
		if rollen != nil {
			if !angemeldet {
				antworte(w, nil, errAnmelden)
				return
			}
			erlaubt := false
			for _, x := range rollen {
				erlaubt = erlaubt || x == a.b.Rolle
			}
			if !erlaubt {
				antworte(w, nil, errRecht)
				return
			}
		}
		a.sichtb = sicht{a.b, s.Kern.Jetzt()}
		aus, err := h(a)
		if r.Method == http.MethodGet && nimmtGzip(r) {
			w = packer{w}
		}
		antworte(w, aus, err)
	}
}

// rohAntwort schreibt selbst, zum Beispiel eine Datei zum Herunterladen.
type rohAntwort func(http.ResponseWriter)

func antworte(w http.ResponseWriter, aus any, err error) {
	status := http.StatusOK
	if err != nil {
		var f fehler
		var e kern.Eingabefehler
		var kf ki.Fehler
		var vf verbund.Fehler
		var af ausfall.Fehler
		var mf meldungen.Fehler
		var sf sicherungen.Fehler
		var cf schutzcheck.Fehler
		var pf proxy.Fehler
		switch {
		case errors.As(err, &f):
		case errors.As(err, &e):
			f = fehler{http.StatusBadRequest, e.Error()}
		case errors.As(err, &kf):
			f = fehler{http.StatusBadGateway, kf.Error()}
		case errors.As(err, &vf):
			f = fehler{http.StatusBadRequest, vf.Error()}
		case errors.As(err, &af):
			f = fehler{http.StatusBadRequest, af.Error()}
		case errors.As(err, &mf):
			f = fehler{http.StatusBadRequest, mf.Error()}
		case errors.As(err, &sf):
			f = fehler{http.StatusBadRequest, sf.Error()}
		case errors.As(err, &cf):
			f = fehler{http.StatusTooManyRequests, cf.Error()}
		case errors.As(err, &pf):
			f = fehler{http.StatusBadRequest, pf.Error()}
		default:
			log.Printf("Oberfläche: %v", err)
			f = fehler{http.StatusInternalServerError, "Das hat nicht geklappt. Näheres steht im Protokoll des Servers."}
		}
		status, aus = f.Status, map[string]string{"fehler": f.Text}
	}
	if roh, ok := aus.(rohAntwort); ok {
		if p, ok := w.(packer); ok {
			w = p.ResponseWriter
		}
		roh(w)
		return
	}
	if aus == nil {
		aus = map[string]bool{"ok": true}
	}
	schreibeJSON(w, status, aus)
}

// Laufe öffnet den Port und bedient ihn, bis ctx endet.
func (s *Server) Laufe(ctx context.Context, adr string) error {
	ln, err := net.Listen("tcp", adr)
	if err != nil {
		return err
	}
	h := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute}
	go func() {
		<-ctx.Done()
		ende, stopp := context.WithTimeout(context.Background(), 3*time.Second)
		defer stopp()
		_ = h.Shutdown(ende)
	}()
	go func() {
		if err := h.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			log.Printf("Oberfläche beendet: %v", err)
		}
	}()
	return nil
}

func (s *Server) ich(a *anfrage) (any, error) {
	return map[string]any{"eingerichtet": !s.Konten.Leer(), "angemeldet": a.b.ID != "", "name": a.b.Name, "rolle": a.b.Rolle}, nil
}

func (s *Server) eroeffne(a *anfrage, b Benutzer, app bool) (any, error) {
	t, err := s.Konten.Beginne(b.ID)
	if err != nil {
		return nil, err
	}
	return s.gibSitzung(a, b, t, app), nil
}

type anmeldung struct {
	Name     string `json:"name"`
	Passwort string `json:"passwort"`
	App      bool   `json:"app"`
}

func (s *Server) einrichten(a *anfrage) (any, error) {
	var x anmeldung
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	if !s.Konten.Leer() {
		return nil, fehler{http.StatusConflict, "Der Server ist schon eingerichtet."}
	}
	b, err := s.Konten.ErsterAdmin(x.Name, x.Passwort)
	if err != nil {
		return nil, err
	}
	return s.eroeffne(a, b, x.App)
}

// pruefePasswort bremst nach fünf Fehlschlägen für eine Minute.
func (s *Server) pruefePasswort(a *anfrage, name, passwort string) (Benutzer, error) {
	ip := adresse(a.Request)
	if !s.beginnePruefung(ip) {
		return Benutzer{}, fehler{http.StatusTooManyRequests, "Zu viele Versuche. Warte eine Minute und versuche es noch einmal."}
	}
	ok := false
	defer func() { s.beendePruefung(ip, ok) }()
	var b Benutzer
	if b, ok = s.Konten.Pruefe(name, passwort); ok {
		return b, nil
	}
	return b, fehler{http.StatusUnauthorized, "Name oder Passwort stimmt nicht."}
}

const (
	maxFehlversuche = 5 // danach ist für eine Minute Schluss
	// Eine Prüfung rechnet absichtlich lange, und es läuft immer nur eine.
	maxPruefend = 4
	maxGemerkt  = 1000 // Adressen, ab dann werden abgelaufene vergessen
)

// beginnePruefung zählt den Versuch schon vor der langsamen Prüfung. Sonst
// kämen beliebig viele gleichzeitige durch.
func (s *Server) beginnePruefung(ip netip.Addr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	jetzt := time.Now()
	v := s.fehlschlag[ip]
	if jetzt.After(v.bis) {
		v.zahl = 0
	}
	if v.zahl >= maxFehlversuche || s.pruefend >= maxPruefend {
		return false
	}
	if len(s.fehlschlag) >= maxGemerkt {
		maps.DeleteFunc(s.fehlschlag, func(_ netip.Addr, v versuche) bool { return jetzt.After(v.bis) })
	}
	s.pruefend++
	s.fehlschlag[ip] = versuche{v.zahl + 1, jetzt.Add(time.Minute)}
	return true
}

func (s *Server) beendePruefung(ip netip.Addr, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruefend--
	if ok {
		delete(s.fehlschlag, ip)
	}
}

func (s *Server) abmelden(a *anfrage) (any, error) {
	http.SetCookie(a.w, &http.Cookie{Name: cookie, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return nil, s.Konten.Beende(a.token)
}

func (s *Server) passwort(a *anfrage) (any, error) {
	var x struct {
		Alt string `json:"alt"`
		Neu string `json:"neu"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	if _, err := s.pruefePasswort(a, a.b.Name, x.Alt); err != nil {
		var f fehler
		if errors.As(err, &f) && f.Status == http.StatusUnauthorized {
			return nil, falsch("Das bisherige Passwort stimmt nicht.")
		}
		return nil, err
	}
	return nil, s.Konten.NeuesPasswort(a.b.ID, x.Neu, a.token)
}
