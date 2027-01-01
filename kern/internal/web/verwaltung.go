package web

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/verbund"
	"dnsblocker/internal/verschluesselt"
)

// ersetze übernimmt nur die Felder, die in neu stehen. Unbekannte lehnt es ab.
func ersetze[T any](ziel *T, neu json.RawMessage) error {
	if len(neu) == 0 {
		return nil
	}
	var teile, alle map[string]json.RawMessage
	if json.Unmarshal(neu, &teile) != nil || teile == nil {
		return falsch("Die Anfrage ist unvollständig oder fehlerhaft.")
	}
	roh, err := json.Marshal(*ziel)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(roh, &alle); err != nil {
		return err
	}
	for k, v := range teile {
		alle[k] = v
	}
	if roh, err = json.Marshal(alle); err != nil {
		return err
	}
	var x T
	d := json.NewDecoder(bytes.NewReader(roh))
	d.DisallowUnknownFields()
	if err := d.Decode(&x); err != nil {
		return falsch("Die Anfrage ist unvollständig oder fehlerhaft.")
	}
	*ziel = x
	return nil
}

func enthaelt(netze []string, ip netip.Addr) bool {
	return slices.ContainsFunc(netze, func(n string) bool {
		p, err := netip.ParsePrefix(n)
		return err == nil && p.Contains(ip)
	})
}

func (s *Server) einstellungenSetzen(a *anfrage) (any, error) {
	var x struct {
		DNS       json.RawMessage `json:"dns"`
		Log       json.RawMessage `json:"protokoll"`
		Erkennung json.RawMessage `json:"erkennung"`
		Stunde    *int            `json:"listen_stunde"`
		Seite     json.RawMessage `json:"seite"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	return nil, s.aendere(a, func(e *einst) error {
		adressen := e.DNS.Adressen
		if err := errors.Join(ersetze(&e.DNS, x.DNS), ersetze(&e.Log, x.Log), ersetze(&e.Erkennung, x.Erkennung), ersetze(&e.Kinder.Seite, x.Seite)); err != nil {
			return err
		}
		e.DNS.Adressen = adressen // Ein falscher Port sperrt alle aus, das bleibt der Datei vorbehalten.
		if !enthaelt(e.DNS.Erlaubt, adresse(a.Request)) {
			return falsch("Damit würdest du dich selbst aussperren. Lass das Netz erlaubt, aus dem du gerade zugreifst.")
		}
		if x.Stunde != nil {
			e.Stunde = *x.Stunde
		}
		return nil
	})
}

func (s *Server) speicherStand(*anfrage) (any, error) {
	if s.Speicher == nil {
		return nil, falsch("Der Zwischenspeicher ist gerade nicht verfügbar.")
	}
	return s.Speicher.Stand(), nil
}

// speicherLeeren vergisst alles oder mit ?domain= nur eine Domain.
func (s *Server) speicherLeeren(a *anfrage) (any, error) {
	if s.Speicher == nil {
		return nil, falsch("Der Zwischenspeicher ist gerade nicht verfügbar.")
	}
	if !a.URL.Query().Has("domain") {
		if err := s.Speicher.Leere(); err != nil {
			return nil, err
		}
		return s.Speicher.Stand(), nil
	}
	d := einstellungen.Domain(a.URL.Query().Get("domain"))
	if d == "" {
		return nil, falsch("Gib eine gültige Domain ein, zum Beispiel beispiel.de.")
	}
	s.Speicher.Vergiss(d)
	return s.Speicher.Stand(), nil
}

// neustartNoetig: Diese Angaben liest der DNS-Dienst nur beim Start.
func (s *Server) neustartNoetig(d *einstellungen.DNS) bool {
	b := &s.Beginn
	return b.DNSSEC != d.DNSSEC || b.Limit != d.Limit || !slices.Equal(b.Erlaubt, d.Erlaubt)
}

func (s *Server) neustart(*anfrage) (any, error) {
	if s.Neustart == nil {
		return nil, falsch("Hier kann sich das Programm nicht selbst neu starten. Beende es und starte es noch einmal.")
	}
	time.AfterFunc(300*time.Millisecond, s.Neustart) // die Antwort soll noch ankommen
	return nil, nil
}

// Zugangsschlüssel

func (s *Server) schluesselNeu(a *anfrage) (any, error) {
	var x struct {
		Name     string `json:"name"`
		NurLesen bool   `json:"nur_lesen"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	if err := pruefeName(&x.Name); err != nil {
		return nil, err
	}
	t, err := s.Konten.NeuerZugang(x.Name, x.NurLesen)
	if err != nil {
		return nil, err
	}
	return map[string]string{"schluessel": t}, nil
}

func (s *Server) schluesselLoeschen(a *anfrage) (any, error) {
	return nil, s.Konten.EntferneZugang(a.PathValue("id"))
}

// Protokoll auf der Platte

// harmlos verhindert, dass eine Tabellenkalkulation den Text als Formel liest.
func harmlos(t string) string {
	if t != "" && strings.ContainsRune("=+-@\t\r", rune(t[0])) {
		return "'" + t
	}
	return t
}

func (s *Server) protokollExport(a *anfrage) (any, error) {
	tage := s.Ablage.Tage()
	name := "protokoll"
	if tag := a.FormValue("tag"); tag != "" {
		if !slices.Contains(tage, tag) {
			return nil, errUnbekannt
		}
		tage, name = []string{tag}, "protokoll-"+tag
	}
	slices.Reverse(tage) // Tage kommen mit dem neuesten zuerst
	alsJSON := a.FormValue("form") == "json"
	return rohAntwort(func(w http.ResponseWriter) {
		// Ein ganzer Monat kann länger dauern als eine gewöhnliche Antwort.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(15 * time.Minute))
		h := w.Header()
		h.Set("Content-Type", "text/csv; charset=utf-8")
		endung := ".csv"
		if alsJSON {
			h.Set("Content-Type", "application/x-ndjson")
			endung = ".jsonl"
		}
		h.Set("Content-Disposition", `attachment; filename="`+name+endung+`"`)
		c, j := csv.NewWriter(w), json.NewEncoder(w)
		c.Comma = ';'
		if !alsJSON {
			_, _ = io.WriteString(w, "\ufeff") // sonst zeigt Excel Umlaute falsch
			_ = c.Write([]string{"Zeit", "Gerät", "IP", "Domain", "Typ", "Weg", "Grund", "Kategorie", "Dienst", "Ergebnis"})
		}
		for _, t := range tage {
			err := s.Ablage.Lies(t, func(e dnsdienst.Eintrag) bool {
				if alsJSON {
					return j.Encode(e) == nil
				}
				ip := ""
				if e.IP.IsValid() {
					ip = e.IP.String()
				}
				return c.Write([]string{e.Zeit.Format("2006-01-02 15:04:05"), harmlos(e.Wer), ip, harmlos(e.Domain), e.Typ, e.Weg, harmlos(e.Grund), harmlos(e.Kategorie), harmlos(e.Dienst), e.Ergebnis}) == nil && a.Context().Err() == nil
			})
			if err != nil {
				log.Printf("Export: %v", err)
			}
		}
		c.Flush()
	}), nil
}

func (s *Server) protokollLoeschen(*anfrage) (any, error) {
	s.Protokoll.Leere()
	s.Meldungen.Leere() // auch darin stehen Domains
	s.webprotokoll.mu.Lock()
	s.webprotokoll.l = nil
	s.webprotokoll.mu.Unlock()
	// Die geschätzte Nutzung zeigt ebenfalls, wer wann was benutzt hat.
	return nil, errors.Join(s.Nutzung.Leere(), s.Ablage.Loesche())
}

// Sicherung der Einstellungen. Konten, Schlüssel und Kopplung gehören nicht
// dazu, sie sind geheim.

func (s *Server) sicherung(*anfrage) (any, error) {
	roh, err := json.MarshalIndent(s.Kern.Einstellungen(), "", "  ")
	if err != nil {
		return nil, err
	}
	return rohAntwort(func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="zeronado-`+time.Now().Format("2006-01-02")+`.json"`)
		_, _ = w.Write(roh)
	}), nil
}

func (s *Server) sicherungEinspielen(a *anfrage) (any, error) {
	roh, err := io.ReadAll(http.MaxBytesReader(a.w, a.Body, 8<<20+4<<10))
	if err != nil {
		return nil, falsch("Die Datei ist zu groß oder kam nicht vollständig an.")
	}
	if roh, err = oeffneSicherung(a, roh); err != nil {
		return nil, err
	}
	neu, err := einstellungen.Lies(roh)
	if err != nil {
		return nil, falsch("Das ist keine gültige Sicherung: " + err.Error())
	}
	return s.spieleEin(a, neu)
}

// spieleEin ersetzt die Einstellungen durch eine Sicherung oder einen früheren
// Stand. Was zu diesem Gerät gehört, bleibt.
func (s *Server) spieleEin(a *anfrage, neu *einst) (any, error) {
	if !enthaelt(neu.DNS.Erlaubt, adresse(a.Request)) {
		return nil, falsch("Mit dieser Sicherung würdest du dich selbst aussperren, dein Netz ist darin nicht erlaubt.")
	}
	dhcpAus := false
	err := s.aendere(a, func(e *einst) error {
		lief := slices.ContainsFunc(e.Netze, func(n einstellungen.Netz) bool { return n.DHCP != nil && n.DHCP.An })
		// Ports gehören zum Gerät, der hinterlegte KI-Schlüssel zu seinem Dienst.
		neu.DNS.Adressen, neu.Web, neu.KI, neu.Ausfall, neu.Eingerichtet = e.DNS.Adressen, e.Web, e.KI, e.Ausfall, true
		neu.IPv6, neu.Sicherung, neu.Unterwegs = e.IPv6, e.Sicherung, e.Unterwegs
		// Die Zugänge und der Webfilter dürfen kein Gerät nennen, das es nicht mehr gibt.
		da := func(id string) bool {
			return slices.ContainsFunc(neu.Geraete, func(g einstellungen.Geraet) bool { return g.ID == id })
		}
		neu.Unterwegs.Zugaenge = slices.DeleteFunc(slices.Clone(neu.Unterwegs.Zugaenge), func(z verschluesselt.Zugang) bool { return !da(z.Geraet) })
		for i := range neu.Netze {
			if d := neu.Netze[i].DHCP; d != nil && d.An && !lief {
				d.An, dhcpAus = false, true
			}
		}
		*e = *neu
		return nil
	})
	return map[string]bool{"dhcp_aus": dhcpAus}, err
}

// Mehrere Server

// Meldung ist das, was dieser Server seinem Hauptserver über sich mitteilt.
func (s *Server) Meldung() verbund.Meldung {
	_, port, _ := net.SplitHostPort(s.Kern.Einstellungen().Web.Adresse)
	m := verbund.Meldung{Name: rechnername(), Programm: s.Programm, System: runtime.GOOS + "/" + runtime.GOARCH, Seit: s.Start, Gestoert: s.Reserve.Gestoert(), Port: port, Kandidaten: s.kandidatenMelden()}
	for _, x := range s.Statistik.Heute() {
		m.Anfragen, m.Blockiert = m.Anfragen+x.Alle, m.Blockiert+x.Blockiert
	}
	return m
}

func (s *Server) verbundCode(a *anfrage) (any, error) {
	var x struct {
		Adresse string `json:"adresse"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(x.Adresse))
	ip, ipErr := netip.ParseAddr(host)
	if err != nil || port == "" || host == "" || strings.EqualFold(host, "localhost") || ipErr == nil && ip.IsLoopback() && !s.auchLokal {
		return nil, falsch("Gib die Adresse an, unter der andere Server diesen hier erreichen, zum Beispiel 192.168.1.2:8080.")
	}
	c, err := s.Verbund.NeuerCode(net.JoinHostPort(host, port))
	if err != nil {
		return nil, err
	}
	return map[string]string{"code": c}, nil
}

func (s *Server) verbundBeitreten(a *anfrage) (any, error) {
	var x struct {
		Code string `json:"code"`
	}
	if err := a.lies(&x); err != nil {
		return nil, err
	}
	// Bricht der Browser ab, soll die Kopplung trotzdem ganz oder gar nicht gelten.
	return nil, s.Verbund.Tritt(context.WithoutCancel(a.Context()), x.Code)
}

func (s *Server) verbundTrennen(*anfrage) (any, error) { return nil, s.Verbund.Trenne() }

func (s *Server) verbundEntfernen(a *anfrage) (any, error) {
	return nil, s.Verbund.Entferne(a.PathValue("id"))
}

func (s *Server) verbundAbgleich(a *anfrage) (any, error) {
	var u verbund.Umschlag
	// Mit den Zeitkonten vieler Geräte wird das größer als andere Anfragen.
	if json.NewDecoder(http.MaxBytesReader(a.w, a.Body, 4<<20)).Decode(&u) != nil {
		return nil, falsch("Die Anfrage ist unvollständig oder fehlerhaft.")
	}
	return s.Verbund.Beantworte(u, adresse(a.Request))
}
