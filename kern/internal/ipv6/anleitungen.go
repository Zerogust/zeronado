package ipv6

import (
	"slices"
	"strings"
)

// Anleitung führt durch die Umstellung eines Routers. Aufgenommen ist nur, was
// in der Dokumentation des Herstellers steht.
type Anleitung struct {
	Router   string   `json:"router"`
	Schritte []string `json:"schritte"`
	Quelle   string   `json:"quelle"`

	marken []string // so nennt sich der Hersteller zur MAC-Adresse
}

var alleAnleitungen = []Anleitung{
	{"FRITZ!Box", []string{
		"Öffne Heimnetz > Netzwerk > Netzwerkeinstellungen und dort „Erweiterte Netzwerkeinstellungen ändern“, dann die Registerkarte „IPv6“.",
		"Trage unter „DNSv6-Server im Heimnetz“ bei „Lokaler DNSv6-Server“ die IPv6-Adresse dieses Servers ein.",
		"Lass „DNSv6-Server auch über Router Advertisement bekanntgeben (RFC 5006)“ eingeschaltet und klicke auf „Übernehmen“.",
		"Laut AVM ist die Oberfläche danach womöglich nur noch über die IP-Adresse der FRITZ!Box erreichbar, nicht mehr über fritz.box.",
	}, "https://fritz.com/apps/knowledge-base/FRITZ-Box-7590/165_Andere-DNS-Server-in-FRITZ-Box-einrichten/", []string{"avm", "fritz"}},
	{"Speedport Smart 4 Plus", []string{
		"Das Handbuch beschreibt keine Einstellung für den DNS-Server, den der Speedport den Geräten über IPv6 nennt.",
		"„DNS-Server eintragen“ im Bereich Internet legt nur fest, wo der Speedport selbst nachfragt.",
	}, "https://www.telekom.de/hilfe/downloads/bedienungsanleitung-speedport-smart-4-plus.pdf", []string{"telekom", "speedport", "arcadyan", "sercomm"}},
	{"TP-Link Archer (VR300)", []string{
		"Öffne LAN Settings > IPv6.",
		"Schalte bei „RADVD“ das Häkchen „Enable RDNSS“ aus. Ein eigener DNS-Server lässt sich laut Handbuch nicht eintragen.",
	}, "https://www.tp-link.com/us/user-guides/Archer-VR300_V1.2/chapter-13-specify-your-network-settings", []string{"tp-link", "tplink"}},
	{"MikroTik", []string{
		"Trage unter /ipv6 nd beim Netz für „dns“ die IPv6-Adresse dieses Servers ein oder setze „advertise-dns=no“.",
		"Verteilt der Router auch über /ipv6 dhcp-server DNS-Server, stelle das dort ebenso um.",
	}, "https://manual.mikrotik.com/docs/cli-reference/ipv6/nd/", []string{"mikrotik", "routerboard"}},
	{"OpenWrt", []string{
		"Setze in der DHCP-Einstellung des Netzes (odhcpd) die Liste „dns“ auf die IPv6-Adresse dieses Servers.",
		"Oder schalte mit „ra_dns“ auf 0 ab, dass der Router über IPv6 einen DNS-Server nennt.",
	}, "https://github.com/openwrt/odhcpd/blob/master/README.md", nil},
	{"OPNsense", []string{
		"Öffne Services > Router Advertisements und trage bei „Recursive DNS Servers (RDNSS)“ die IPv6-Adresse dieses Servers ein.",
		"Nutzt die Firewall Dnsmasq, setze den DNS-Server stattdessen unter Services > Dnsmasq DNS & DHCP > DHCP options als „Option6“.",
	}, "https://docs.opnsense.org/manual/radvd.html", nil},
	{"pfSense", []string{
		"Öffne Services > Router Advertisement und trage unter „DNS Configuration“ bei „DNS Servers“ die IPv6-Adresse dieses Servers ein.",
		"Ist der DHCPv6-Server an, ändere „DNS Servers“ auch dort.",
	}, "https://docs.netgate.com/pfsense/en/latest/services/dhcp/ipv6-ra.html", nil},
}

// anleitungen liefert die passende. Ist der Hersteller unbekannt, kommen alle in
// Frage, sonst noch die Systeme, die auf beliebigen Geräten laufen.
func anleitungen(hersteller string) (aus []Anleitung) {
	h := strings.ToLower(hersteller)
	for _, a := range alleAnleitungen {
		if slices.ContainsFunc(a.marken, func(m string) bool { return strings.Contains(h, m) }) {
			return []Anleitung{a}
		}
		if h == "" || a.marken == nil {
			aus = append(aus, a)
		}
	}
	return aus
}

func enthaelt(l []Anleitung, a Anleitung) bool {
	return slices.ContainsFunc(l, func(x Anleitung) bool { return x.Router == a.Router })
}
