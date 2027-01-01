package web

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/proxy"
	"dnsblocker/internal/regeln"
	"dnsblocker/internal/verschluesselt"
)

// Zugang von unterwegs über DNS over HTTPS, TLS und QUIC

// FrageUnterwegs ordnet die Kennung dem Gerät zu und fragt den DNS-Dienst.
func (s *Server) FrageUnterwegs(frage func(context.Context, netip.Addr, string, *dns.Msg) (*dns.Msg, error)) verschluesselt.Frage {
	return func(ctx context.Context, ip netip.Addr, kennung string, m *dns.Msg) (*dns.Msg, error) {
		if kennung == "" {
			return frage(ctx, ip, "", m)
		}
		for _, z := range s.Kern.Einstellungen().Unterwegs.Zugaenge {
			if z.An && z.Kennung == kennung && z.Geraet != "" {
				return frage(ctx, ip, z.Geraet, m)
			}
		}
		return nil, errors.New("unbekannte Kennung")
	}
}

func (s *Server) unterwegsStand(*anfrage) (any, error) {
	e := s.Kern.Einstellungen().Unterwegs
	l := []map[string]any{}
	for _, z := range e.Zugaenge {
		x := map[string]any{"id": z.ID, "name": z.Name, "geraet": z.Geraet, "an": z.An, "doh": "", "android": "", "quic": ""}
		if e.Name != "" {
			x["doh"], x["android"], x["quic"] = e.DoHAdresse(z), e.AndroidName(z), "quic://"+e.AndroidName(z)
		}
		l = append(l, x)
	}
	e.Zugaenge = nil
	return map[string]any{"einstellungen": e, "zugaenge": l, "stand": s.Unterwegs.Zustand()}, nil
}

func (s *Server) unterwegsSetzen(a *anfrage) (any, error) {
	var x json.RawMessage
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	return nil, s.aendere(a, func(e *einst) error {
		z := e.Unterwegs.Zugaenge
		err := ersetze(&e.Unterwegs, x)
		e.Unterwegs.Zugaenge = z // dafür gibt es eigene Wege
		return err
	})
}

func (s *Server) zugangSetzen(a *anfrage) (any, error) {
	var x struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Geraet string `json:"geraet"`
		An     bool   `json:"an"`
		// Neu macht die alte Kennung ungültig, etwa nach einem Verlust.
		Neu bool `json:"neue_kennung"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	if err := pruefeName(&x.Name); err != nil {
		return nil, err
	}
	err := s.aendere(a, func(e *einst) error {
		l := slices.Clone(e.Unterwegs.Zugaenge)
		i := slices.IndexFunc(l, func(z verschluesselt.Zugang) bool { return z.ID == x.ID })
		if i < 0 {
			if x.ID != "" {
				return errUnbekannt
			}
			x.ID = einstellungen.NeueID()
			l, i = append(l, verschluesselt.Zugang{ID: x.ID, Kennung: verschluesselt.NeueKennung()}), len(l)
		} else if x.Neu {
			l[i].Kennung = verschluesselt.NeueKennung()
		}
		l[i].Name, l[i].Geraet, l[i].An = x.Name, x.Geraet, x.An
		e.Unterwegs.Zugaenge = l
		return nil
	})
	return map[string]string{"id": x.ID}, err
}

func (s *Server) zugangLoeschen(a *anfrage) (any, error) {
	id := a.PathValue("id")
	return nil, s.aendere(a, func(e *einst) error {
		n := len(e.Unterwegs.Zugaenge)
		e.Unterwegs.Zugaenge = slices.DeleteFunc(slices.Clone(e.Unterwegs.Zugaenge), func(z verschluesselt.Zugang) bool { return z.ID == id })
		if len(e.Unterwegs.Zugaenge) == n {
			return errUnbekannt
		}
		return nil
	})
}

// zugangProfil liefert die Datei für iPhone, iPad und Mac.
func (s *Server) zugangProfil(a *anfrage) (any, error) {
	var x struct {
		Art  string   `json:"art"`
		Heim []string `json:"wlans"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	e := s.Kern.Einstellungen().Unterwegs
	for _, z := range e.Zugaenge {
		if z.ID != a.PathValue("id") {
			continue
		}
		roh, err := e.Profil(z, x.Art, x.Heim)
		if err != nil {
			return nil, falsch(err.Error())
		}
		return rohAntwort(func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", verschluesselt.ProfilTyp)
			w.Header().Set("Content-Disposition", `attachment; filename="zeronado.mobileconfig"`)
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(roh)
		}), nil
	}
	return nil, errUnbekannt
}

// Webfilter: Proxy, den man im Gerät einträgt

// webprotokoll merkt sich die letzten Anfragen, nur im Arbeitsspeicher.
type webprotokoll struct {
	mu sync.Mutex
	l  []webeintrag
}

type webeintrag struct {
	proxy.Eintrag
	ID  string `json:"id"`
	Wer string `json:"wer"`
}

// VerbindeWebfilter gibt dem Proxy die Regeln von Zeronado. Namen schlägt
// er mit frage für das Gerät nach, das ihn benutzt.
func (s *Server) VerbindeWebfilter(p *proxy.Dienst, frage func(context.Context, netip.Addr, string, *dns.Msg) (*dns.Msg, error)) {
	s.Webfilter = p
	fragen := &webfragen{frage: frage, l: map[webfrage]*webantwort{}}
	p.Erlaubt = func(ip netip.Addr) bool { return enthaelt(s.Kern.Einstellungen().DNS.Erlaubt, ip) }
	p.Geraet = func(ip netip.Addr) string { return s.Kern.Jetzt().GeraetZu(ip) }
	p.Ausnahme = func(d string) bool {
		k := s.Kern.Jetzt().Entscheide(regeln.Wer{}, d, time.Now()).Kategorie
		return k == "Banken und Bezahlen"
	}
	p.Pruefe = func(ip netip.Addr, u *url.URL) (bool, string, string) {
		z := s.Kern.Jetzt()
		d := einstellungen.Domain(u.Hostname())
		if d == "" {
			return false, "", ""
		}
		x := z.Entscheide(z.Wer(ip), d, time.Now())
		a := fragen.hole(webfrage{ip, d, x.Blockiert})
		if !x.Blockiert && a.code != "" {
			return true, a.grund, a.code
		}
		return x.Blockiert, x.Grund, x.Code
	}
	p.Aufloesen = func(_ context.Context, ip netip.Addr, name string) ([]netip.Addr, error) {
		a := fragen.hole(webfrage{ip: ip, name: name})
		return a.ips, a.err
	}
	p.Sperrseite = func(x proxy.Sperre) []byte {
		var b strings.Builder
		seite := s.Kern.Einstellungen().Kinder.Seite
		ziel := ""
		if seite.An {
			ziel = "http://" + seite.Name + "/?domain=" + url.QueryEscape(x.Host)
		}
		_ = sperrseite.Execute(&b, map[string]string{"Host": x.Host, "Grund": x.Grund, "Code": x.Code, "Ziel": ziel})
		return []byte(b.String())
	}
	p.Protokoll = func(x proxy.Eintrag) {
		l := s.Kern.Einstellungen().Log
		w := s.Kern.Jetzt().Wer(x.Geraet)
		if l.Umfang == einstellungen.LogAus || slices.Contains(l.Ohne, w.Geraet) {
			return
		}
		y := webeintrag{x, w.Geraet, w.Name}
		if l.Umfang == einstellungen.LogOhneGeraet {
			y.ID, y.Wer, y.Geraet = "", "", netip.Addr{}
		}
		s.webprotokoll.mu.Lock()
		defer s.webprotokoll.mu.Unlock()
		if s.webprotokoll.l = append(s.webprotokoll.l, y); len(s.webprotokoll.l) > 600 {
			s.webprotokoll.l = slices.Clone(s.webprotokoll.l[300:])
		}
	}
}

var sperrseite = template.Must(template.New("").Parse(`<!doctype html>
<html lang="de"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Gesperrt</title>
<style>:root{color-scheme:light dark}body{font:16px/1.5 system-ui,sans-serif;max-width:34rem;margin:18vh auto 0;padding:0 1.25rem}h1{font-size:1.4rem;margin:0 0 .25rem}p{margin:.5rem 0;overflow-wrap:anywhere}small{opacity:.7}</style>
<h1>Diese Seite ist gesperrt</h1><p>{{.Host}}</p><p>{{.Grund}}</p>{{if .Ziel}}<p><a href="{{.Ziel}}">Warum und was nun?</a></p>{{end}}{{if .Code}}<p><small>Code {{.Code}}</small></p>{{end}}</html>`))

func (s *Server) webfilterStand(*anfrage) (any, error) {
	e := s.Kern.Einstellungen()
	s.webprotokoll.mu.Lock()
	l := slices.Clone(s.webprotokoll.l)
	s.webprotokoll.mu.Unlock()
	slices.Reverse(l)
	if l == nil {
		l = []webeintrag{}
	}
	fehler, _ := s.webregeln.Load().(string)
	return map[string]any{"einstellungen": e.Webfilter, "listen": e.WebfilterListen, "listen_fehler": fehler, "stand": s.Webfilter.Zustand(), "protokoll": l[:min(len(l), 200)]}, nil
}

func (s *Server) webfilterSetzen(a *anfrage) (any, error) {
	var x struct {
		Filter json.RawMessage `json:"einstellungen"`
		Listen *[]string       `json:"listen"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	return nil, s.aendere(a, func(e *einst) error {
		if x.Listen != nil {
			e.WebfilterListen = *x.Listen
		}
		return ersetze(&e.Webfilter, x.Filter)
	})
}

func (s *Server) webfilterZertifikat(a *anfrage) (any, error) {
	roh, typ, name := s.Webfilter.ZertifikatPEM(), "application/x-pem-file", "zeronado.pem"
	if a.FormValue("form") == "crt" {
		roh, typ, name = s.Webfilter.ZertifikatDER(), "application/x-x509-ca-cert", "zeronado.crt"
	}
	if len(roh) == 0 {
		return nil, falsch("Das Zertifikat entsteht erst, wenn die HTTPS-Prüfung eingeschaltet ist.")
	}
	return rohAntwort(func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", typ)
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		_, _ = w.Write(roh)
	}), nil
}

func (s *Server) webfilterErneuern(*anfrage) (any, error) { return nil, s.Webfilter.ErneuereStelle() }

// Pflege übernimmt geänderte Einstellungen für den Zugang von unterwegs und den
// Webfilter und lädt dessen Regeln einmal am Tag.
func (s *Server) Pflege(ctx context.Context, ordner string, c *http.Client) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	var altU, altW, altL string
	naechste := time.Time{}
	text := func(x any) string { b, _ := json.Marshal(x); return string(b) }
	for {
		e := s.Kern.Einstellungen()
		if x := text(e.Unterwegs); x != altU {
			altU = x
			if err := s.Unterwegs.Setze(e.Unterwegs); err != nil {
				log.Printf("Zugang von unterwegs: %v", err)
			}
		}
		if x := text(e.Webfilter); x != altW {
			altW = x
			if err := s.Webfilter.Setze(e.Webfilter); err != nil {
				log.Printf("Webfilter: %v", err)
			}
		}
		if x := text(e.WebfilterListen); x != altL {
			altL, naechste = x, time.Time{}
		}
		if e.Webfilter.An && time.Now().After(naechste) {
			naechste = time.Now().Add(24 * time.Hour)
			err := s.ladeWebregeln(ctx, filepath.Join(ordner, "webfilter"), c, e.WebfilterListen)
			f := ""
			if err != nil {
				f, naechste = err.Error(), time.Now().Add(15*time.Minute)
				log.Printf("Webfilter: %v", err)
			}
			s.webregeln.Store(f)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

const maxWebliste = 20 << 20

// ladeWebregeln nimmt für jede Liste, die sich nicht laden lässt, die letzte
// gespeicherte Fassung.
func (s *Server) ladeWebregeln(ctx context.Context, ordner string, c *http.Client, listen []string) error {
	if err := os.MkdirAll(ordner, 0o700); err != nil {
		return err
	}
	w := proxy.NeuesRegelwerk()
	var f []error
	for _, adr := range listen {
		datei := filepath.Join(ordner, fmt.Sprintf("%x.txt", sha256.Sum256([]byte(adr)))[:16])
		roh, err := hole(ctx, c, adr)
		if err == nil {
			err = os.WriteFile(datei, roh, 0o600)
		} else {
			f = append(f, fmt.Errorf("%s: %w", adr, err))
			roh, err = os.ReadFile(datei)
		}
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			err = w.Lies(strings.NewReader(string(roh)))
		}
		if err != nil {
			f = append(f, fmt.Errorf("%s: %w", adr, err))
		}
	}
	s.Webfilter.SetzeRegeln(w)
	return errors.Join(f...)
}

func hole(ctx context.Context, c *http.Client, adr string) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, adr, nil)
	if err != nil {
		return nil, err
	}
	a, err := c.Do(r)
	if err != nil {
		return nil, err
	}
	defer a.Body.Close()
	if a.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("der Server antwortet mit %s", a.Status)
	}
	roh, err := io.ReadAll(io.LimitReader(a.Body, maxWebliste+1))
	if err == nil && len(roh) > maxWebliste {
		err = errors.New("die Liste ist zu groß")
	}
	return roh, err
}
