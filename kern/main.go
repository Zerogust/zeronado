// Zeronado: löst selbst auf, blockiert nach Listen und eigenen Regeln.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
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
	mvorgaben "dnsblocker/internal/meldungen/vorgaben"
	"dnsblocker/internal/nutzung"
	"dnsblocker/internal/probelauf"
	"dnsblocker/internal/proxy"
	"dnsblocker/internal/schutzcheck"
	"dnsblocker/internal/sicherung"
	svorgaben "dnsblocker/internal/sicherung/vorgaben"
	"dnsblocker/internal/statistik"
	"dnsblocker/internal/verbund"
	"dnsblocker/internal/verschluesselt"
	"dnsblocker/internal/waechter"
	wvorgaben "dnsblocker/internal/waechter/vorgaben"
	"dnsblocker/internal/web"
	"dnsblocker/internal/zeiten"
)

func main() {
	log.SetFlags(log.Ltime)
	// Der Hinweis auf kleine UDP-Puffer hilft hier niemandem, DNS braucht sie nicht.
	_ = os.Setenv("QUIC_GO_DISABLE_RECEIVE_BUFFER_WARNING", "true")
	ordner := flag.String("daten", "daten", "Ordner für Einstellungen und Listen")
	zeige := flag.Bool("protokoll", false, "jede Anfrage in der Konsole zeigen")
	pruefe := flag.String("pruefe", "", "nur prüfen: <Geräte-IP>,<Domain>")
	zurueck := flag.String("passwort-zuruecksetzen", "", "gibt dem Konto mit diesem Namen ein neues Passwort und schaltet seinen Einmalcode aus")
	version := flag.Bool("version", false, "Fassung zeigen")
	aktualisiere := flag.String("aktualisieren", "", "als root: „netz“ holt die neueste Version, sonst der Pfad eines geladenen Programms")
	flag.Parse()
	if *version {
		fmt.Println("Zeronado", fassung)
		return
	}
	if *aktualisiere != "" {
		if err := tauscheProgramm(*ordner, *aktualisiere); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *zurueck != "" {
		neu, err := web.PasswortZuruecksetzen(*ordner, *zurueck)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("Neues Passwort für %s: %s\nÄndere es nach dem Anmelden.\n", *zurueck, neu)
		return
	}
	err := lauf(*ordner, *zeige, *pruefe)
	if errors.Is(err, errNeustart) {
		err = starteNeu()
	}
	if err != nil {
		log.Fatal(err)
	}
}

// fassung zeigt der HA-Tab für beide Server. Beim Veröffentlichen setzt sie
// der Bau: -ldflags "-X main.fassung=1.2.3".
var fassung = "entwicklung"

func tauscheProgramm(ordner, woher string) error {
	ctx, stopp := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopp()
	w := aktuell.NeuerWechsel(ordner)
	if woher == "netz" {
		return w.AusNetz(ctx)
	}
	return w.AusDatei(ctx, woher)
}

var errNeustart = errors.New("Neustart gewünscht")

func lauf(ordner string, zeige bool, pruefe string) error {
	k, err := kern.Oeffne(ordner)
	if err != nil {
		return err
	}
	if pruefe != "" {
		return pruefeEinmal(k, pruefe)
	}
	st, err := statistik.Oeffne(filepath.Join(ordner, "statistik"), time.Now)
	if err != nil {
		return err
	}
	konten, err := web.OeffneKonten(ordner)
	if err != nil {
		return err
	}
	wuensche, err := web.OeffneAnfragen(ordner)
	if err != nil {
		return err
	}

	dh, err := dhcp.Oeffne(ordner, k.Einstellungen)
	if err != nil {
		return err
	}
	ai, err := ki.Oeffne(ordner)
	if err != nil {
		return err
	}

	er := erkennung.Oeffne(ordner, k.Einstellungen)
	er.Vergaben, er.Hersteller = dh.Vergaben, k.Hersteller
	k.SetzeUmfeld(er)
	sc := schutzcheck.Neu()
	sc.MAC, sc.Router, er.Gesehen = er.MAC, er.Router, sc.Gesehen
	zt, err := zeiten.Oeffne(ordner, k.Jetzt)
	if err != nil {
		return err
	}
	k.SetzeZeiten(zt)
	nu, err := nutzung.Oeffne(ordner, k.Einstellungen)
	if err != nil {
		return err
	}
	pl := probelauf.Neu()
	k.SetzeProbe(pl)
	vb, err := verbund.Oeffne(ordner)
	if err != nil {
		return err
	}
	vb.MitPruefung = true
	verbund.Verbinde(vb, k, ai.FuerVerbund, ai.SetzeSchluessel)
	ln := &listenNetz{einst: k.Einstellungen}
	bt, err := betrug.NeuerSchutz(filepath.Join(ordner, "betrug"), ln.client(""))
	if err != nil {
		return err
	}
	k.SetzeBetrug(func(d string) string {
		if b, da := bt.Pruefe(d); da && b.Stufe == betrug.StufeBlockieren {
			return b.Text
		}
		return ""
	})
	dh.WeitereDNS = vb.Adressen
	ms, err := meldungen.Oeffne(ordner, func() *mvorgaben.Einstellungen { return &k.Einstellungen().Meldungen })
	if err != nil {
		return err
	}
	wt, err := waechter.Oeffne(ordner, func() *wvorgaben.Einstellungen { return &k.Einstellungen().Waechter })
	if err != nil {
		return err
	}
	ab, err := dnsdienst.NeueAblage(filepath.Join(ordner, "protokoll"), k.Einstellungen)
	if err != nil {
		return err
	}

	ctx, stopp := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopp()
	prot := dnsdienst.NeuesProtokoll(10000)
	prot.Fuelle(ab.Letzte(10000))
	prot.Filter, prot.Halte = ab.Filter, ab.Nimm
	// Meldungen und Wächter brauchen Angaben, die erst der Webteil liefert.
	var bereit atomic.Bool
	prot.Melde = func(x dnsdienst.Eintrag) {
		st.Nimm(x)
		er.Nimm(x)
		if x.IP.IsValid() {
			sc.Gefragt(x.ID, x.IP, x.Zeit)
		}
		zt.Nimm(x)
		nu.Nimm(x)
		pl.Nimm(x)
		if bereit.Load() {
			ms.Nimm(x)
			wt.Nimm(x)
		}
		if zeige {
			log.Printf("%-16s %-5s %-40s %-16s %5d ms %s %s", x.Wer, x.Typ, x.Domain, x.Weg, x.Dauer.Milliseconds(), x.Ergebnis, x.Grund)
		}
	}
	e := k.Einstellungen()
	d, err := dnsdienst.Starte(ctx, ordner, k.Zustand(), prot, sc.Nimm)
	if err != nil {
		return err
	}
	ln.reserve.Store(d.Reserve)
	log.Printf("DNS läuft auf %s, Modus %s", strings.Join(e.DNS.Adressen, ", "), e.Aufloesung.Modus)
	// Erst jetzt, denn sdns bemisst beim Start auch seine Arbeiter danach.
	begrenzeSpeicher()

	s := &web.Server{Kern: k, Konten: konten, Anfragen: wuensche, Statistik: st, Protokoll: prot, Reserve: d.Reserve, Speicher: d.Speicher, DHCP: dh, KI: ai, Start: time.Now(), Ablage: ab, Erkennung: er, Verbund: vb, Beginn: e.DNS, Zeiten: zt, Nutzung: nu, Probe: pl, Programm: fassung + pruefsumme(), Betrug: bt}
	s.Check = sc
	s.Ordner = ordner
	s.Aktuell = aktuell.Oeffne(ordner, fassung, ln.client(""))
	if s.Pflegebuch, err = web.OeffnePflege(filepath.Join(ordner, "listenpflege.json")); err != nil {
		return err
	}
	if s.Sicherung, err = sicherung.Oeffne(ordner, func() *svorgaben.Einstellungen { return &k.Einstellungen().Sicherung }, func() ([]byte, error) { return json.MarshalIndent(k.Einstellungen(), "", "  ") }); err != nil {
		return err
	}
	s.Sicherung.Zustand = func(gestoert bool, text string) { ms.Zustand(mvorgaben.Sicherung, "", text, gestoert) }
	s.Unterwegs = verschluesselt.Neu(filepath.Join(ordner, "zertifikate"), s.FrageUnterwegs(d.Frage))
	wf, err := proxy.Oeffne(ordner, e.Webfilter)
	if err != nil {
		return err
	}
	s.VerbindeWebfilter(wf, d.Frage)
	s.VerbindeMeldungen(ms)
	s.VerbindeWaechter(wt)
	bereit.Store(true)
	af := ausfall.Neu(func() ausfall.Einstellungen { return k.Einstellungen().Ausfall }, vb.Gegenueber, ausfall.PruefeDNS(func() string { return e.DNS.Adressen[0] }, d.Reserve.Gestoert))
	af.DNSAdressen = func() []string { return k.Einstellungen().DNS.Adressen }
	af.Nachpruefen = d.Reserve.PruefeBald
	af.Programm = s.Programm
	if af.Name, err = os.Hostname(); err != nil {
		af.Name = "Zeronado"
	}
	if err := af.Lade(filepath.Join(ordner, "ausfall-verlauf.json")); err != nil {
		log.Printf("Verlauf der gemeinsamen Adresse: %v", err)
	}
	af.Wechsel = func(haelt bool) {
		if haelt {
			ms.Melde(meldungen.Ereignis{Art: mvorgaben.Server, Titel: "Gemeinsame Adresse übernommen", Name: af.Name, Text: af.Name + " beantwortet jetzt die DNS-Anfragen."})
		}
	}
	af.ImDHCP = func(ip netip.Addr) string { return imDHCP(k.Einstellungen(), dh, ip) }
	s.Ausfall = af
	s.IPv6 = ipv6.Neu(func() ipv6.Einstellungen { return k.Einstellungen().IPv6 })
	s.IPv6.Hersteller, s.IPv6.DarfNennen = er.HerstellerZu, af.DarfDHCP
	s.IPv6.Eigene = vb.AndereIPv6
	s.IPv6.Gemeinsam = func() (netip.Addr, bool) {
		a := k.Einstellungen().Ausfall
		if !a.An {
			return netip.Addr{}, false
		}
		return a.Adresse6, af.Zustand().PartnerDa
	}
	vb.Melde = s.Meldung
	s.VerbindeVerbund(vb)
	var neu atomic.Bool
	if kannNeuStarten {
		s.Neustart = func() { neu.Store(true); stopp() }
	}
	if err := s.Laufe(ctx, e.Web.Adresse); err != nil {
		return fmt.Errorf("Oberfläche startet nicht: %w", err)
	}
	log.Printf("Oberfläche läuft auf %s", e.Web.Adresse)

	// Erst über den eigenen Server laden, sonst über den des Systems. So
	// klappt es auch, wenn der Rechner selbst diesen Blocker als DNS nutzt.
	var fertig sync.WaitGroup
	fertig.Go(func() { k.Pflege(ctx, ln.client(e.DNS.Adressen[0]), client("")) })
	fertig.Go(func() { st.Laufe(ctx) })
	fertig.Go(func() { dh.Laufe(ctx) })
	fertig.Go(func() { er.Laufe(ctx) })
	fertig.Go(func() { ab.Laufe(ctx) })
	fertig.Go(func() { pflegeSpeicher(ctx, k, d.Speicher) })
	fertig.Go(func() { vb.Laufe(ctx) })
	fertig.Go(func() { zt.Laufe(ctx) })
	fertig.Go(func() { nu.Laufe(ctx) })
	fertig.Go(func() { s.LaufeSeite(ctx) })
	// Beide geben beim Beenden Adressen ab. Bis dahin muss DNS noch antworten.
	var abgabe sync.WaitGroup
	abgabe.Go(func() { af.Laufe(ctx) })
	abgabe.Go(func() { s.IPv6.Laufe(ctx) })
	fertig.Go(func() { s.Sicherung.Laufe(ctx) })
	fertig.Go(func() { s.Unterwegs.Laufe(ctx) })
	fertig.Go(func() { wf.Laufe(ctx) })
	fertig.Go(func() { s.Pflege(ctx, ordner, ln.client("")) })
	fertig.Go(func() { ms.Laufe(ctx) })
	fertig.Go(func() { wt.Laufe(ctx) })
	fertig.Go(func() { s.Beobachte(ctx) })
	fertig.Go(func() { s.LaufePflege(ctx) })
	fertig.Go(func() { s.LaufeTempo(ctx) })
	fertig.Go(func() { s.Aktuell.Laufe(ctx) })
	fertig.Go(func() { pflegeBetrug(ctx, k, bt) })
	<-ctx.Done()
	log.Print("Wird beendet")
	abgabe.Wait()
	d.Beende()
	fertig.Wait()
	if neu.Load() {
		return errNeustart
	}
	return nil
}

// imDHCP nennt den Grund, warum sich eine Adresse nicht als gemeinsame eignet.
func imDHCP(e *einstellungen.Einstellungen, dh *dhcp.Dienst, ip netip.Addr) string {
	for _, v := range dh.Vergaben() {
		if v.IP == ip {
			return "Die Adresse ist schon an ein Gerät verteilt."
		}
	}
	for _, n := range e.Netze {
		if n.DHCP == nil || !n.DHCP.An {
			continue
		}
		von, err1 := netip.ParseAddr(n.DHCP.Von)
		bis, err2 := netip.ParseAddr(n.DHCP.Bis)
		if err1 == nil && err2 == nil && ip.Is4() && !ip.Less(von) && !bis.Less(ip) {
			return "Die Adresse liegt im Bereich, den der DHCP-Server im Netz " + n.Name + " verteilt."
		}
	}
	return ""
}

// pflegeSpeicher übernimmt Änderungen am Zwischenspeicher, auch solche vom
// Hauptserver oder aus der Datei.
func pflegeSpeicher(ctx context.Context, k *kern.Kern, s *dnsdienst.Speicher) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.Setze(&k.Einstellungen().DNS); err != nil {
				log.Printf("Zwischenspeicher: %v", err)
			}
		}
	}
}

// pflegeBetrug übernimmt geänderte Einstellungen und lädt fällige Quellen.
func pflegeBetrug(ctx context.Context, k *kern.Kern, b *betrug.Schutz) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	var alt []byte
	naechste := time.Time{}
	for {
		e := k.Einstellungen()
		x := e.Betrug
		// Geräte hängen die Endung des Heimnetzes an: paypal.com.fritz.box.
		x.Ausnahmen = append([]string{"fritz.box", "speedport.ip", "home.arpa", "lan", "local", "internal", "home", e.DNS.Heimname}, x.Ausnahmen...)
		for _, w := range e.DNS.Weiter {
			x.Ausnahmen = append(x.Ausnahmen, strings.TrimPrefix(w.Domain, "*."))
		}
		if roh, _ := json.Marshal(x); string(roh) != string(alt) {
			alt, naechste = roh, time.Time{}
			if err := b.Setze(x); err != nil {
				log.Printf("Betrugsschutz: %v", err)
			}
		}
		if time.Now().After(naechste) {
			naechste = time.Now().Add(time.Hour)
			if err := b.Erneuere(ctx); err != nil && ctx.Err() == nil {
				log.Printf("Betrugsschutz: %v", err)
				naechste = time.Now().Add(5 * time.Minute)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// pruefsumme unterscheidet zwei Stände derselben Fassung.
func pruefsumme() string {
	pfad, err := os.Executable()
	if err != nil {
		return ""
	}
	f, err := os.Open(pfad)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return fmt.Sprintf(" (%x)", h.Sum(nil)[:4])
}

func pruefeEinmal(k *kern.Kern, was string) error {
	ipText, domain, _ := strings.Cut(was, ",")
	ip, err := netip.ParseAddr(ipText)
	name := einstellungen.Domain(domain)
	if err != nil || name == "" {
		return errors.New("erwartet wird zum Beispiel -pruefe 192.168.1.20,beispiel.de")
	}
	w := k.Jetzt().Wer(ip)
	d := k.Jetzt().Entscheide(w, name, time.Now())
	fmt.Printf("%s für %s: %s %s\n", name, w.Name, map[bool]string{true: "blockiert", false: "erlaubt"}[d.Blockiert], d.Grund)
	return nil
}

func client(dnsAdresse string) *http.Client {
	w := &net.Dialer{Timeout: 10 * time.Second}
	if dnsAdresse != "" {
		host, port, _ := net.SplitHostPort(dnsAdresse)
		if ip, err := netip.ParseAddr(host); host == "" || err == nil && ip.IsUnspecified() {
			host = "127.0.0.1"
		}
		w.Resolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, netz, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, netz, net.JoinHostPort(host, port))
		}}
	}
	return &http.Client{
		Timeout:   5 * time.Minute,
		Transport: &http.Transport{DialContext: w.DialContext, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 30 * time.Second, ForceAttemptHTTP2: true},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if r.URL.Scheme != "https" || len(via) > 5 {
				return fmt.Errorf("unerlaubte Weiterleitung nach %s", r.URL)
			}
			return nil
		},
	}
}
