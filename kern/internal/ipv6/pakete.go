package ipv6

import (
	"encoding/binary"
	"net"
	"net/netip"
	"strings"
	"time"
)

const (
	typAnfrage       = 133 // Router Solicitation
	typAnkuendigung  = 134 // Router Advertisement
	optMAC           = 1
	optNetz          = 3
	optDNS           = 25  // RDNSS, RFC 8106
	optDomains       = 31  // DNSSL, RFC 8106
	optVerschluesse  = 144 // Encrypted DNS, RFC 9463
	maxJeAnsage      = 16
	flagVerwaltet    = 0x80 // M: Adressen über DHCPv6
	flagWeitere      = 0x40 // O: weitere Angaben über DHCPv6
	sekunde          = time.Second
	kopfAnkuendigung = 16
)

var (
	alleGeraete = netip.IPv6LinkLocalAllNodes()
	alleRouter  = netip.IPv6LinkLocalAllRouters()
)

// ankuendigung ist, was von einer Router-Ankündigung übrig bleibt.
type ankuendigung struct {
	flags   byte
	dauer   time.Duration // als Router, null heißt: kein Router
	mac     string
	netz    bool // verteilt Adressen
	dns     []angabe[netip.Addr]
	domains []angabe[string]
}

type angabe[T any] struct {
	wert  T
	dauer time.Duration
}

// lies zerlegt eine Ankündigung nach RFC 4861, Abschnitt 4.2 und 6.1.2.
func lies(b []byte) (a ankuendigung, ok bool) {
	if len(b) < kopfAnkuendigung || b[0] != typAnkuendigung || b[1] != 0 {
		return a, false
	}
	a.flags = b[5]
	a.dauer = time.Duration(binary.BigEndian.Uint16(b[6:])) * sekunde
	for o := b[kopfAnkuendigung:]; len(o) > 0; {
		if len(o) < 2 || o[1] == 0 || len(o) < int(o[1])*8 {
			return a, false
		}
		x := o[:int(o[1])*8]
		o = o[len(x):]
		dauer := time.Duration(binary.BigEndian.Uint32(x[4:])) * sekunde
		switch x[0] {
		case optMAC:
			if len(x) == 8 {
				a.mac = net.HardwareAddr(x[2:8]).String()
			}
		case optNetz:
			a.netz = a.netz || len(x) == 32 && dauer > 0
		case optDNS:
			a.nimmDNS(x[8:], dauer)
		case optVerschluesse:
			a.nimmDNS(adressenAus(x), dauer)
		case optDomains:
			for _, d := range domains(x[8:]) {
				if len(a.domains) < maxJeAnsage {
					a.domains = append(a.domains, angabe[string]{d, dauer})
				}
			}
		}
	}
	return a, true
}

func (a *ankuendigung) nimmDNS(b []byte, dauer time.Duration) {
	for ; len(b) >= 16 && len(a.dns) < maxJeAnsage; b = b[16:] {
		if ip := netip.AddrFrom16([16]byte(b)); !ip.IsUnspecified() && !ip.IsMulticast() {
			a.dns = append(a.dns, angabe[netip.Addr]{ip, dauer})
		}
	}
}

// adressenAus holt die Adressen aus der Option für verschlüsseltes DNS. Dort
// steht zuerst der Name, dann die Länge der Adressen, dann die Adressen.
func adressenAus(x []byte) []byte {
	if len(x) < 10 {
		return nil
	}
	name := int(binary.BigEndian.Uint16(x[8:]))
	if len(x) < 12+name {
		return nil
	}
	laenge := int(binary.BigEndian.Uint16(x[10+name:]))
	if x = x[12+name:]; len(x) < laenge {
		return nil
	}
	return x[:laenge]
}

func domains(b []byte) (aus []string) {
	var teile []string
	for len(b) > 0 {
		n := int(b[0])
		if b = b[1:]; n == 0 {
			if teile == nil {
				return aus // Rest ist Füllung
			}
			aus, teile = append(aus, strings.Join(teile, ".")), nil
			continue
		}
		if n > 63 || n > len(b) {
			return aus
		}
		teile = append(teile, harmlos(string(b[:n])))
		b = b[n:]
	}
	return aus
}

func harmlos(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '?'
	}, s)
}

func macOption(b []byte, mac net.HardwareAddr) []byte {
	if len(mac) != 6 {
		return b
	}
	return append(append(b, optMAC, 1), mac...)
}

// anfrage bittet die Router, sich gleich zu melden. Die Prüfsumme setzt der Kernel.
func anfrage(mac net.HardwareAddr) []byte {
	return macOption([]byte{typAnfrage, 0, 0, 0, 0, 0, 0, 0}, mac)
}

// ansage nennt dns als DNS-Server. Router Lifetime ist immer 0: Dieser Server
// ist kein Router und wird so auch keiner. Alles, was er nicht weiß, bleibt
// "nicht angegeben". dauer 0 nimmt die Ansage zurück.
func ansage(flags byte, mac net.HardwareAddr, dns netip.Addr, dauer time.Duration) []byte {
	b := make([]byte, kopfAnkuendigung)
	b[0], b[5] = typAnkuendigung, flags&(flagVerwaltet|flagWeitere)
	b = append(macOption(b, mac), optDNS, 3, 0, 0)
	b = binary.BigEndian.AppendUint32(b, uint32(dauer/sekunde))
	return append(b, dns.AsSlice()...)
}
