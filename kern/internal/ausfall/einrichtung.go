package ausfall

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"net/netip"

	"github.com/miekg/dns"
)

// PruefName fragt die Gesundheitsprüfung ab. Der DNS-Dienst kann ihn selbst
// beantworten und aus dem Protokoll heraushalten.
const PruefName = "ausfall-pruefung.invalid"

// PruefeDNS stellt dem DNS-Dienst unter adresse() eine echte Anfrage. gestoert
// darf fehlen und meldet, dass das Auflösen gerade durchgehend scheitert.
func PruefeDNS(adresse func() string, gestoert func() bool) func(context.Context) Guete {
	return func(ctx context.Context) Guete {
		host, port, err := net.SplitHostPort(adresse())
		if err != nil {
			return Stumm
		}
		if ip, err := netip.ParseAddr(host); host == "" || err == nil && ip.IsUnspecified() {
			host = "127.0.0.1"
		}
		m := new(dns.Msg)
		m.SetQuestion(PruefName+".", dns.TypeA)
		a, _, err := new(dns.Client).ExchangeContext(ctx, m, net.JoinHostPort(host, port))
		switch {
		case err != nil || a.Rcode == dns.RcodeRefused:
			return Stumm
		case a.Rcode == dns.RcodeServerFailure || gestoert != nil && gestoert():
			return Begrenzt
		}
		return Gesund
	}
}

// Ergebnisse eines Schritts der Einrichtung.
const (
	Gut     = "gut"
	Offen   = "offen" // zeigt sich erst nach dem Einschalten
	Warnung = "warnung"
	Schlimm = "fehler"
)

// Schritt der geführten Einrichtung.
type Schritt struct {
	ID    string `json:"id"` // kopplung, system, adresse, dns, herzschlag, uebernahme
	Titel string `json:"titel"`
	Stand string `json:"stand"`
	Text  string `json:"text"`
	Hilfe string `json:"hilfe,omitempty"`
}

// Pruefe geht die Schritte der Einrichtung mit den gewünschten Einstellungen
// durch. Einschalten darf man, wenn keiner den Stand "fehler" hat. Das dauert
// bis zu zwei Sekunden und ist auf beiden Servern sinnvoll.
func (d *Dienst) Pruefe(ctx context.Context, e Einstellungen) []Schritt {
	z, laeuft := d.Zustand(), d.Einstellungen()
	laeuft.An = laeuft.An && laeuft.Adresse == e.Adresse && laeuft.Adresse6 == e.Adresse6 && len(z.Adressen) > 0
	aus := []Schritt{}
	nimm := func(id, titel, gut string, err error, hilfe string) {
		s := Schritt{ID: id, Titel: titel, Stand: Gut, Text: gut}
		if err != nil {
			s.Stand, s.Text, s.Hilfe = Schlimm, err.Error(), hilfe
		}
		aus = append(aus, s)
	}
	partner, _, _, ok := d.Gegenueber(e.Partner)
	var err error
	if !ok {
		err = Fehler("Dieser Server ist nicht mit dem ausgewählten gekoppelt.")
	} else if !partner.IsValid() {
		err = Fehler("Die Adresse des anderen Servers ist noch nicht bekannt.")
	} else if partner == e.Adresse || partner == e.Adresse6 {
		err = Fehler("Die Kopplung läuft über die gemeinsame Adresse selbst.")
	}
	nimm("kopplung", "Zwei gekoppelte Server", "Der andere Server hat die Adresse "+partner.String()+".", err,
		"Kopple beide Server zuerst über ihre eigenen Adressen und bestätige den Fingerabdruck.")

	nimm("system", "Rechte auf diesem Server", "Das Programm darf Adressen eintragen.", rechte(),
		"Im LXC oder auf einer VM braucht der systemd-Dienst CAP_NET_ADMIN und CAP_NET_RAW. In Docker sind das Netz des Hosts (network_mode: host) und cap_add: NET_ADMIN nötig. Docker Desktop kann es nicht.")

	aus = append(aus, d.pruefeAdresse(ctx, e, partner, laeuft.An))

	err = nil
	if d.DNSAdressen != nil && !lauschtUeberall(d.DNSAdressen()) {
		err = Fehler("Der DNS-Dienst lauscht nur auf bestimmten Adressen.")
	}
	nimm("dns", "DNS auf der gemeinsamen Adresse", "Der DNS-Dienst nimmt Anfragen auf allen Adressen an.", err,
		"Trage beim DNS-Dienst als Adresse :53 ein und starte ihn neu.")

	s := Schritt{ID: "herzschlag", Titel: "Verbindung zwischen den Servern", Stand: Offen, Text: "Zeigt sich nach dem Einschalten auf beiden Servern."}
	if laeuft.An && z.PartnerDa {
		s.Stand, s.Text = Gut, "Beide Server hören sich."
	} else if laeuft.An {
		s.Stand, s.Text = Warnung, "Vom anderen Server kommt nichts an."
		s.Hilfe = fmt.Sprintf("Schalte die gemeinsame Adresse auch dort ein und lass den UDP-Port %d in beide Richtungen durch.", e.port())
	}
	aus = append(aus, s)

	s = Schritt{ID: "uebernahme", Titel: "Probe", Stand: Offen, Text: "Übergib die Adresse einmal in jede Richtung und rufe dabei eine Webseite auf."}
	if laeuft.An && len(z.Hinweise) > 0 {
		s.Stand, s.Text = Warnung, z.Hinweise[0]
	} else if laeuft.An && z.PartnerDa && z.Guete == Gesund && z.Partner == Gesund {
		s.Text = "Alles bereit. " + s.Text
	}
	return append(aus, s)
}

func (d *Dienst) pruefeAdresse(ctx context.Context, e Einstellungen, partner netip.Addr, laeuft bool) Schritt {
	s := Schritt{ID: "adresse", Titel: "Gemeinsame Adresse", Stand: Schlimm,
		Hilfe: "Nimm eine unbenutzte Adresse aus demselben Netz, die der Router nicht per DHCP verteilt."}
	if !e.Adresse.Is4() {
		s.Text = "Trage eine IPv4-Adresse ein."
		return s
	}
	if e.Adresse6.IsValid() && (!e.Adresse6.Is6() || e.Adresse6.Is4In6() || e.Adresse6.Zone() != "") {
		s.Text = "Die zweite Adresse muss eine IPv6-Adresse sein."
		return s
	}
	if p := e.port(); p < 1 || p > 65535 {
		s.Text = "Der Port für den Herzschlag ist ungültig."
		return s
	}
	i, _, err := anschluss(e.Schnittstelle, e.Adresse)
	for _, a := range e.adressen() {
		var p netip.Prefix
		if err == nil {
			_, p, err = anschluss(i.Name, a)
		}
		if err == nil {
			err = passt(a, p, partner)
		}
		if err == nil && d.ImDHCP != nil {
			if grund := d.ImDHCP(a); grund != "" {
				err = Fehler(grund)
			}
		}
	}
	if err != nil {
		s.Text = err.Error()
		return s
	}
	if !laeuft {
		n, err := d.netzwerk(i.Name, e.adressen())
		if err != nil {
			s.Text = err.Error()
			return s
		}
		defer n.schliesse()
		for _, a := range e.adressen() {
			mac, err := n.vergeben(ctx, a)
			if err != nil {
				s.Text = err.Error()
				return s
			}
			if mac != "" {
				s.Text = fmt.Sprintf("%s benutzt schon ein Gerät mit der MAC-Adresse %s.", a, mac)
				return s
			}
		}
	}
	s.Stand, s.Text, s.Hilfe = Gut, text(e.adressen())+" passt ins Netz und ist frei.", "Achte darauf, dass auch der Router sie nicht per DHCP verteilt."
	if laeuft {
		s.Text = text(e.adressen()) + " ist in Betrieb."
	}
	return s
}

// passt prüft eine Adresse gegen das Netz p, in dem der Server eine eigene hat.
func passt(a netip.Addr, p netip.Prefix, partner netip.Addr) error {
	if a == p.Addr() {
		return Fehler(a.String() + " gehört schon diesem Server. Gebraucht wird eine dritte, zusätzliche Adresse.")
	}
	if a == partner {
		return Fehler(a.String() + " gehört schon dem anderen Server. Gebraucht wird eine dritte, zusätzliche Adresse.")
	}
	if partner.BitLen() == a.BitLen() && !p.Contains(partner) {
		return Fehler("Der andere Server " + partner.String() + " steht nicht im selben Netz " + p.Masked().String() + ".")
	}
	if a == p.Masked().Addr() || a.Is4() && !p.Contains(a.Next()) {
		return Fehler(a.String() + " ist im Netz " + p.Masked().String() + " reserviert.")
	}
	return nil
}

func lauschtUeberall(adressen []string) bool {
	for _, x := range adressen {
		host, port, err := net.SplitHostPort(x)
		ip, ipErr := netip.ParseAddr(host)
		if err == nil && port == "53" && (host == "" || ipErr == nil && ip.IsUnspecified()) {
			return true
		}
	}
	return false
}

// anschluss sucht die Schnittstelle, in deren Netz a liegt, und die eigene
// Adresse dort. name darf leer sein.
func anschluss(name string, a netip.Addr) (net.Interface, netip.Prefix, error) {
	alle, err := net.Interfaces()
	if err != nil {
		return net.Interface{}, netip.Prefix{}, err
	}
	for _, i := range alle {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || name != "" && i.Name != name {
			continue
		}
		adr, _ := i.Addrs()
		for _, x := range adr {
			// Eine frühere gemeinsame Adresse hat die volle Maske und zählt nicht.
			if p, err := netip.ParsePrefix(x.String()); err == nil && !p.IsSingleIP() && p.Contains(a) {
				return i, p, nil
			}
		}
	}
	return net.Interface{}, netip.Prefix{}, Fehler(fmt.Sprintf("%s liegt in keinem Netz an %s.", a, cmp.Or(name, "diesem Server")))
}
