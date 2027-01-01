package web

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"syscall"
	"time"

	"github.com/miekg/dns"

	"dnsblocker/internal/ausfall"
	"dnsblocker/internal/einstellungen"
)

const (
	testServerWarten = 2 * time.Second
	testWarten       = 10 * time.Second
)

// Arten einer Zeile im DNS-Test.
const (
	testSelbst    = "selbst"
	testAnbieter  = "anbieter"
	testServer    = "server"
	testGemeinsam = "gemeinsam"
)

// dnsZeile ist das Ergebnis für einen DNS-Server.
type dnsZeile struct {
	Art      string  `json:"art"`
	Name     string  `json:"name"`
	Adresse  string  `json:"adresse"`
	An       bool    `json:"an"`       // wird benutzt
	Geprueft bool    `json:"geprueft"` // ausgeschaltete Anbieter nur auf Wunsch
	Ok       bool    `json:"ok"`
	Ms       float64 `json:"ms"`
	Text     string  `json:"text,omitempty"` // was nicht stimmt
	// Ersatzweise heißt: QUIC oder HTTP/3 kam nicht durch, es ging über TCP.
	Ersatzweise bool   `json:"ersatzweise,omitempty"`
	Protokoll   string `json:"protokoll,omitempty"`
	Klartext    bool   `json:"unverschluesselt,omitempty"`
}

type dnsErgebnis struct {
	Zeit   time.Time  `json:"zeit"`
	Zeilen []dnsZeile `json:"zeilen"`
}

// dnsTest hält das letzte Ergebnis. Es läuft immer nur ein Test.
type dnsTest struct {
	laeuft  sync.Mutex
	mu      sync.Mutex
	zuletzt dnsErgebnis
}

func (s *Server) dnsTestStand(*anfrage) (any, error) {
	s.dnsTest.mu.Lock()
	defer s.dnsTest.mu.Unlock()
	return s.dnsTest.zuletzt, nil
}

// dnsTesten fragt alle DNS-Server ab, auf die sich dieser hier verlässt.
func (s *Server) dnsTesten(a *anfrage) (any, error) {
	var x struct {
		NurAn bool `json:"nur_an"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	s.dnsTest.laeuft.Lock()
	defer s.dnsTest.laeuft.Unlock()
	stand, err := s.ha(a)
	if err != nil {
		return nil, err
	}
	m, _ := stand.(map[string]any)
	server, _ := m["server"].([]haServer)

	ctx, stopp := context.WithTimeout(a.Context(), testWarten)
	defer stopp()
	erg := dnsErgebnis{Zeit: time.Now(), Zeilen: s.dnsZeilen(ctx, server, x.NurAn)}
	if err := a.Context().Err(); err != nil {
		return nil, err
	}
	s.dnsTest.mu.Lock()
	s.dnsTest.zuletzt = erg
	s.dnsTest.mu.Unlock()
	return erg, nil
}

func (s *Server) dnsZeilen(ctx context.Context, server []haServer, nurAn bool) []dnsZeile {
	e := s.Kern.Einstellungen()
	type probe struct {
		zeile dnsZeile
		f     func(context.Context) (time.Duration, error)
		// ersatz sagt danach, ob es nur ersatzweise über TCP ging.
		ersatz func() bool
	}
	var l []probe
	if e.Aufloesung.Modus != einstellungen.ModusAnbieter {
		l = append(l, probe{zeile: dnsZeile{Art: testSelbst, Name: "Eigenes Auflösen", An: true}, f: s.Reserve.TesteSelbst})
	}
	for _, x := range e.Aufloesung.Anbieter {
		an := x.An && e.Aufloesung.Modus != einstellungen.ModusSelbst
		p := probe{zeile: dnsZeile{Art: testAnbieter, Name: x.Name, Adresse: x.Adresse, An: an, Protokoll: x.Protokoll, Klartext: x.Klartext}}
		if an || !nurAn {
			p.f = func(ctx context.Context) (time.Duration, error) { return s.Reserve.Teste(ctx, x) }
			p.ersatz = func() bool { return s.Reserve.OhneUDP(x) }
		}
		l = append(l, p)
	}
	port, hier := "53", "127.0.0.1"
	if len(s.Beginn.Adressen) > 0 {
		if h, p, err := net.SplitHostPort(s.Beginn.Adressen[0]); err == nil {
			port = p
			if ip, err := netip.ParseAddr(h); err == nil && !ip.IsUnspecified() {
				hier = h
			}
		}
	}
	halter := ""
	for _, x := range server {
		adresse := x.Adresse
		if x.Hier {
			adresse = hier
		}
		if x.Haelt {
			halter = x.Name
		}
		p := probe{zeile: dnsZeile{Art: testServer, Name: x.Name, Adresse: x.Adresse, An: true}}
		p.f = func(ctx context.Context) (time.Duration, error) { return frageServer(ctx, adresse, port) }
		l = append(l, p)
	}
	if e.Ausfall.An {
		for _, ip := range []netip.Addr{e.Ausfall.Adresse, e.Ausfall.Adresse6} {
			if ip.IsValid() {
				l = append(l, probe{zeile: dnsZeile{Art: testGemeinsam, Name: halter, Adresse: ip.String(), An: true}, f: func(ctx context.Context) (time.Duration, error) { return frageServer(ctx, ip.String(), port) }})
			}
		}
	}

	zeilen := make([]dnsZeile, len(l))
	var offen sync.WaitGroup
	for i, p := range l {
		zeilen[i] = p.zeile
		if p.f == nil {
			continue
		}
		offen.Go(func() {
			dauer, err := p.f(ctx)
			z := &zeilen[i]
			z.Geprueft, z.Ok = true, err == nil
			if err != nil {
				z.Text = warumNicht(err)
				return
			}
			z.Ms = float64(dauer.Microseconds()) / 1000
			z.Ersatzweise = p.ersatz != nil && p.ersatz()
		})
	}
	offen.Wait()
	return zeilen
}

var errAbgelehnt, errGestoert = errors.New("abgelehnt"), errors.New("gestört")

// frageServer nimmt den Namen der Gesundheitsprüfung, der steht in keinem Protokoll.
func frageServer(ctx context.Context, adresse, port string) (time.Duration, error) {
	if adresse == "" {
		return 0, errors.New("ohne Adresse")
	}
	ctx, stopp := context.WithTimeout(ctx, testServerWarten)
	defer stopp()
	start := time.Now()
	m, _, err := new(dns.Client).ExchangeContext(ctx, new(dns.Msg).SetQuestion(ausfall.PruefName+".", dns.TypeA), net.JoinHostPort(adresse, port))
	switch {
	case err != nil:
		return 0, err
	case m.Rcode == dns.RcodeRefused:
		return 0, errAbgelehnt
	case m.Rcode == dns.RcodeServerFailure:
		return 0, errGestoert
	}
	return time.Since(start), nil
}

func warumNicht(err error) string {
	var zeit net.Error
	var zert *tls.CertificateVerificationError
	switch {
	case errors.Is(err, errAbgelehnt):
		return "Weist diesen Server ab"
	case errors.Is(err, errGestoert):
		return "Antwortet, kann aber gerade nichts auflösen"
	case errors.As(err, &zert):
		return "Das Zertifikat passt nicht"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &zeit) && zeit.Timeout():
		return "Keine Antwort"
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF):
		return "Verbindung abgelehnt"
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "Nicht erreichbar"
	}
	return "Keine brauchbare Antwort"
}
