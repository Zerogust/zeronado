package ipv6

import (
	"net/netip"
	"strings"
	"time"
)

const allgemein = "Trage im Router als DNSv6-Server die IPv6-Adresse dieses Servers ein oder schalte dort ab, dass er über IPv6 einen DNS-Server bekannt gibt. Trenne die Geräte danach kurz vom Netz oder warte, bis die alte Angabe abläuft, und prüfe hier neu."

// bewerte füllt Stufe, Text und Rat. seit ist die Zeit seit der ersten Frage.
func (z *Zustand) bewerte(seit time.Duration, selbstIPv6 bool, fehler string) {
	hinweis := func(s string) { z.Hinweise = append(z.Hinweise, s) }
	var fremde, dhcp []string
	unsere := false
	for _, r := range z.Router {
		if len(r.Fremd) > 0 {
			fremde = append(fremde, r.nenne()+" nennt "+liste(r.Fremd))
		}
		if r.DHCPv6 {
			dhcp = append(dhcp, r.nenne())
		}
		unsere = unsere || len(r.DNS) > len(r.Fremd)
		if len(r.Fremd) > 0 || r.DHCPv6 {
			for _, a := range anleitungen(r.Hersteller) {
				if !enthaelt(z.Anleitungen, a) {
					z.Anleitungen = append(z.Anleitungen, a)
				}
			}
		}
	}
	switch {
	case len(fremde) > 0:
		z.Stufe = HatLuecke
		z.Text = "Geräte können über IPv6 am Blocker vorbei: " + strings.Join(fremde, ", ") + " als DNS-Server."
		z.Rat = allgemein
		hinweis("Fragt der Router selbst bei diesem Server nach, wird trotzdem gefiltert. Alle Geräte erscheinen dann aber als der Router, und eigene Regeln je Gerät greifen nicht.")
		if len(z.Genannt) > 0 {
			hinweis("Dieser Server nennt sich zusätzlich selbst. Solange auch der Router einen DNS-Server nennt, wählen die Geräte frei zwischen beiden.")
		}
	case len(z.Router) == 0 && fehler != "":
		z.Stufe, z.Text = Unklar, fehler
	case len(z.Router) == 0 && seit < frist:
		z.Stufe, z.Text = Prueft, "Die Router im Netz werden gerade gefragt."
	case len(z.Router) == 0 && selbstIPv6:
		z.Stufe, z.Text = Unklar, "Dieser Server hat eine IPv6-Adresse, hört aber keinen Router."
		z.Rat = "Prüfe, ob eine Firewall oder ein Switch Router-Ankündigungen (ICMPv6) zu diesem Server sperrt."
	case len(z.Router) == 0:
		z.Stufe, z.Text = KeinIPv6, "In diesem Netz kündigt kein Router IPv6 an. Die Geräte fragen nur über IPv4 nach Namen."
	case len(dhcp) > 0:
		z.Stufe = Unklar
		z.Text = strings.Join(dhcp, ", ") + " verweist die Geräte auf DHCPv6. Ob dort ein anderer DNS-Server steht, ist durch Zuhören nicht zu erkennen."
		z.Rat = "Sieh im Router bei DHCPv6 nach, welchen DNS-Server er verteilt. Dort sollte dieser Server stehen oder keiner."
	case unsere:
		z.Stufe, z.Text = AllesGut, "Auch über IPv6 nennt der Router nur diesen Blocker als DNS-Server."
	default:
		z.Stufe, z.Text = AllesGut, "Der Router nennt über IPv6 keinen DNS-Server. Die Geräte fragen über IPv4 und damit hier."
	}
	if z.Stufe != Unklar && fehler != "" && len(z.Router) > 0 {
		hinweis(fehler)
	}
}

func (r Router) nenne() string {
	s := "Der Router "
	if r.Hersteller != "" {
		s += r.Hersteller + " "
	}
	return s + r.Adresse.String()
}

func liste(l []netip.Addr) string {
	s := make([]string, len(l))
	for i, a := range l {
		s[i] = a.String()
	}
	return strings.Join(s, " und ")
}
