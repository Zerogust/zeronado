// Package router erklärt Schritt für Schritt, wie ein Router den Geräten diesen
// Server als DNS-Server nennt. Die Menünamen stammen aus den Handbüchern der
// Hersteller, was nur andere Quellen belegen, steht im Text dabei.
package router

import (
	"slices"
	"strings"
)

// Anleitung gehört zu einem Router oder einer Firmware. In den Befehlen stehen
// {ip} für diesen Server und {netz} für sein Netz.
type Anleitung struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Vorab erklärt, warum es hier anders geht als üblich.
	Vorab    string   `json:"vorab,omitempty"`
	Schritte []string `json:"schritte"`
	Befehle  []string `json:"befehle,omitempty"`
	Hinweis  string   `json:"hinweis,omitempty"`
	// DHCP heißt: Der Router kann keinen DNS-Server nennen, deshalb verteilt
	// dieser Server die Adressen.
	DHCP bool `json:"dhcp"`
	// Abfangen leitet auch Geräte um, die einen fest eingebauten DNS-Server fragen.
	AbfangenText    string   `json:"abfangen_text,omitempty"`
	Abfangen        []string `json:"abfangen"`
	AbfangenBefehle []string `json:"abfangen_befehle,omitempty"`
	Quellen         []string `json:"quellen"`

	marken []string // so nennt sich der Hersteller zur MAC-Adresse
}

// Passend nennt die Anleitungen, die zum Hersteller des Routers passen könnten.
func Passend(hersteller string) []string {
	h, aus := strings.ToLower(hersteller), []string{}
	for _, a := range Alle {
		if slices.ContainsFunc(a.marken, func(m string) bool { return strings.Contains(h, m) }) {
			aus = append(aus, a.ID)
		}
	}
	return aus
}

// Alle steht in der Reihenfolge der Auswahl.
var Alle = []Anleitung{
	{
		ID: "fritzbox", Name: "FRITZ!Box",
		Schritte: []string{
			"Öffne im Browser http://fritz.box und melde dich an.",
			"Öffne Heimnetz > Netzwerk, dann die Registerkarte „Netzwerkeinstellungen“.",
			"Klicke auf „Erweiterte Netzwerkeinstellungen ändern“ und öffne „IPv4“. Bei älteren Versionen heißt der Knopf „IPv4-Einstellungen“.",
			"Trage bei „Lokaler DNS-Server“ die Adresse von oben ein und klicke auf „Übernehmen“.",
		},
		Hinweis:      "Danach erreichst du die FRITZ!Box womöglich nur noch über ihre IP-Adresse, ab Werk 192.168.178.1.",
		AbfangenText: "Die FRITZ!Box kann DNS nicht umleiten, aber sperren.",
		Abfangen: []string{
			"Lege unter Internet > Filter > Listen bei „Netzwerkanwendungen“ eine Anwendung für TCP und UDP mit dem Zielport 53 an, auf Wunsch eine zweite mit 853.",
			"Sperre sie im Zugangsprofil deiner Geräte.",
			"Gib diesem Server ein eigenes Profil ohne diese Sperre, sonst kann er selbst nichts mehr nachschlagen.",
		},
		Quellen: []string{
			"https://fritz.com/en/apps/knowledge-base/FRITZ-Box-7590/165_Andere-DNS-Server-in-FRITZ-Box-einrichten?market=de-de",
			"https://docs.pi-hole.net/routers/fritzbox-de/",
		},
		marken: []string{"avm", "fritz"},
	},
	{
		ID: "speedport", Name: "Telekom Speedport",
		Vorab: "Der Speedport kann deinen Geräten keinen anderen DNS-Server nennen. Deshalb verteilt Zeronado die Adressen.",
		Schritte: []string{
			"Öffne im Browser die Adresse deines Speedports, ab Werk 192.168.2.1, und melde dich an.",
			"Nur beim Smart 3: Schalte zuerst unter „Einstellungen“ den „Expertenmodus“ ein.",
			"Öffne Netzwerk > Heimnetzwerk (LAN) > Adressvergabe (DHCP). Beim Smart 3 heißt der letzte Punkt „DHCP“.",
			"Wähle „DHCP aus“ und klicke auf „Speichern“.",
		},
		Hinweis:      "Das Feld „DNS-Server eintragen“ im Bereich Internet ist nicht das richtige. Es gilt nur für den Speedport selbst.",
		DHCP:         true,
		AbfangenText: "Der Speedport kann DNS nicht umleiten.",
		Abfangen:     []string{},
		Quellen: []string{
			"https://www.telekom.de/hilfe/downloads/bedienungsanleitung-speedport-smart-4-plus.pdf",
			"https://www.telekom.de/hilfe/downloads/bedienungsanleitung-speedport-smart-3.pdf",
		},
		marken: []string{"telekom", "speedport", "arcadyan", "sercomm"},
	},
	{
		ID: "vodafone", Name: "Vodafone Station",
		Vorab: "Für die Vodafone Station ist kein Weg belegt, den Geräten einen anderen DNS-Server zu nennen.",
		Schritte: []string{
			"Am zuverlässigsten ist ein eigener Router dahinter. Dort trägst du diesen Server als DNS-Server ein.",
			"Ohne eigenen Router trägst du die Adresse von oben einzeln in den WLAN-Einstellungen deiner Geräte als DNS-Server ein.",
		},
		Abfangen: []string{},
		Quellen: []string{
			"https://www.vodafone.de/hilfe/router/station.html",
		},
		marken: []string{"vodafone"},
	},
	{
		ID: "omada", Name: "TP-Link Omada",
		Schritte: []string{
			"Öffne den Omada-Controller und dort Network Config > Network Settings > LAN > VLAN. Bei älteren Versionen steht es unter Settings > Wired Networks > LAN > Networks.",
			"Bearbeite das Netz, in dem deine Geräte sind.",
			"Trage im Bereich DHCP als DNS-Server die Adresse von oben ein und speichere.",
			"Wiederhole das für jedes weitere Netz, das geschützt sein soll.",
		},
		AbfangenText: "Omada hat dafür die Funktion „DNS Override“, ab Controller 5.15.20 und mit passendem Gateway.",
		Abfangen: []string{
			"Öffne Settings > Services > DNS Proxy und wähle „Enable“.",
			"Stelle „Proxy Type“ auf „DNS Override“.",
			"Trage bei „Primary DNS server“ die Adresse von oben ein.",
			"Wähle bei „Apply Network“ die Netze deiner Geräte, aber nicht das Netz dieses Servers.",
		},
		Quellen: []string{
			"https://support.omadanetworks.com/ca/document/53448/",
			"https://support.omadanetworks.com/sa/document/13196/",
		},
		marken: []string{"tp-link", "tplink"},
	},
	{
		ID: "archer", Name: "TP-Link Archer",
		Schritte: []string{
			"Öffne die Oberfläche deines Routers und dort Advanced > Network > DHCP Server.",
			"Trage bei „Primary DNS“ die Adresse von oben ein und klicke auf „Save“.",
			"Starte den Router neu.",
		},
		Abfangen: []string{},
		Quellen: []string{
			"https://tp-link.com/de/support/faq/3230",
		},
		marken: []string{"tp-link", "tplink"},
	},
	{
		ID: "deco", Name: "TP-Link Deco",
		Schritte: []string{
			"Öffne die Deco-App und dort More > Advanced > DHCP Server.",
			"Trage bei „Primary DNS“ die Adresse von oben ein und tippe auf „Save“.",
			"Starte das Haupt-Deco neu.",
		},
		Hinweis:  "Trage die Adresse nicht bei den Internet-Einstellungen ein, das führt zu Fehlern.",
		Abfangen: []string{},
		Quellen: []string{
			"https://tp-link.com/de/support/faq/3230",
		},
		marken: []string{"tp-link", "tplink"},
	},
	{
		ID: "asus", Name: "ASUS",
		Schritte: []string{
			"Öffne die Oberfläche deines Routers und dort LAN > DHCP Server.",
			"Trage unter „DNS and WINS Server Setting“ die Adresse von oben ein.",
			"Schalte „Advertise router's IP in addition to user specified DNS“ aus und klicke auf „Apply“.",
		},
		Hinweis:      "Nimm nicht das DNS-Feld unter WAN, sonst sieht Zeronado nur den Router statt deiner einzelnen Geräte.",
		AbfangenText: "Belegt ist das nur für Geräte mit der freien Firmware Asuswrt-Merlin.",
		Abfangen: []string{
			"Öffne LAN > DNS Director und trage bei „User-Defined 1“ die Adresse von oben ein.",
			"Lege für diesen Server eine Regel mit „No Redirection“ an.",
			"Wähle „User-Defined 1“ für alle übrigen Geräte.",
		},
		Quellen: []string{
			"https://www.asus.com/support/faq/1050080/",
			"https://github.com/RMerl/asuswrt-merlin.ng/wiki/DNS-Director",
		},
		marken: []string{"asus"},
	},
	{
		ID: "unifi", Name: "UniFi",
		Schritte: []string{
			"Öffne UniFi Network und dort Settings > Networks.",
			"Wähle das Netz deiner Geräte und öffne „DHCP Service Management“.",
			"Schalte bei „DNS Server“ die Automatik aus, trage die Adresse von oben ein und speichere.",
		},
		AbfangenText: "Das geht mit einer NAT-Regel vom Typ „Dest. NAT“ für Port 53. Nutzer berichten von Erfolgen und Fehlschlägen, probiere es vorsichtig aus.",
		Abfangen:     []string{},
		Quellen: []string{
			"https://help.ui.com/hc/en-us/articles/16437942532759",
		},
		marken: []string{"ubiquiti"},
	},
	{
		ID: "mikrotik", Name: "MikroTik",
		Schritte: []string{
			"Gib im Terminal des Routers den Befehl unten ein. Er ändert den DNS-Server in allen DHCP-Netzen.",
		},
		Befehle: []string{
			"/ip dhcp-server network set [find] dns-server={ip}",
		},
		AbfangenText: "Die Befehle gelten für ein Netz, in dem auch dieser Server steht.",
		Abfangen: []string{
			"Gib im Terminal des Routers diese Befehle ein.",
		},
		AbfangenBefehle: []string{
			"/ip firewall nat add chain=dstnat action=dst-nat protocol=udp dst-port=53 src-address=!{ip} to-addresses={ip}",
			"/ip firewall nat add chain=dstnat action=dst-nat protocol=tcp dst-port=53 src-address=!{ip} to-addresses={ip}",
			"/ip firewall nat add chain=srcnat action=masquerade protocol=udp src-address={netz} dst-address={ip} dst-port=53",
			"/ip firewall nat add chain=srcnat action=masquerade protocol=tcp src-address={netz} dst-address={ip} dst-port=53",
		},
		Quellen: []string{
			"https://manual.mikrotik.com/docs/firewall-and-quality-of-service/firewall/nat/",
		},
		marken: []string{"mikrotik", "routerboard"},
	},
	{
		ID: "openwrt", Name: "OpenWrt",
		Schritte: []string{
			"Öffne die Einstellungen der LAN-Schnittstelle und dort den Reiter „DHCP Server“.",
			"Füge bei „DHCP-Options“ den Eintrag unten hinzu und speichere.",
		},
		Befehle: []string{
			"6,{ip}",
		},
		Abfangen: []string{
			"Lege in der Firewall bei „Port Forwards“ eine Regel an: Protokoll TCP und UDP, „Source zone“ und „Internal zone“ lan, beide Ports 53.",
			"Trage bei „Internal IP address“ die Adresse von oben ein.",
			"Nimm diesen Server unter „Advanced Settings“ bei „Source IP address“ aus.",
		},
		Quellen: []string{
			"https://github.com/openwrt/luci",
		},
	},
	{
		ID: "pfsense", Name: "pfSense",
		Schritte: []string{
			"Öffne Services > DHCP Server und wähle das Netz deiner Geräte.",
			"Trage bei „DNS Servers“ die Adresse von oben ein und speichere.",
		},
		Abfangen: []string{
			"Lege unter Firewall > NAT > Port Forward eine Regel an: Interface LAN, Protokoll TCP/UDP, Zielport DNS (53).",
			"Trage bei „Redirect Target IP“ die Adresse von oben ein, als Port 53.",
			"Nimm diesen Server als Quelle aus.",
		},
		Quellen: []string{
			"https://docs.netgate.com/pfsense/en/latest/recipes/dns-redirect.html",
			"https://docs.netgate.com/pfsense/en/latest/services/dhcp/ipv4.html",
		},
	},
	{
		ID: "opnsense", Name: "OPNsense",
		Schritte: []string{
			"Öffne Services > Dnsmasq DNS & DHCP > DHCP options. Mit einem anderen DHCP-Dienst steht es in dessen Einstellungen.",
			"Lege eine Option an: „Type“ Set, „Option“ dns-server[6], bei „Value“ die Adresse von oben.",
		},
		Abfangen: []string{
			"Lege unter Firewall > NAT > Destination NAT (Port Forward) eine Regel an: LAN, TCP/UDP, Zielport 53.",
			"Trage bei „Redirect Target IP“ die Adresse von oben ein.",
			"Nimm diesen Server als Quelle aus.",
		},
		Quellen: []string{
			"https://docs.opnsense.org/manual/dnsmasq.html",
			"https://docs.opnsense.org/manual/nat.html",
		},
	},
	{
		ID: "netgear", Name: "NETGEAR",
		Vorab: "NETGEAR-Router können deinen Geräten meist keinen anderen DNS-Server nennen. Deshalb verteilt Zeronado die Adressen.",
		Schritte: []string{
			"Öffne im Browser www.routerlogin.net und melde dich an.",
			"Öffne ADVANCED > Setup > LAN Setup.",
			"Entferne den Haken bei „Use Router as DHCP Server“ und klicke auf „Apply“.",
		},
		DHCP:     true,
		Abfangen: []string{},
		Quellen: []string{
			"https://kb.netgear.com/24090",
		},
		marken: []string{"netgear"},
	},
	{
		ID: "andere", Name: "Anderer Router",
		Schritte: []string{
			"Öffne die Oberfläche deines Routers. Die Adresse steht oft auf seiner Unterseite.",
			"Suche die Einstellungen für das Heimnetz, meist unter LAN oder DHCP.",
			"Gibt es dort ein Feld für den DNS-Server, trage die Adresse von oben ein und speichere.",
			"Fehlt das Feld, schalte DHCP im Router aus und lass Zeronado die Adressen verteilen.",
		},
		Hinweis:  "Das DNS-Feld bei den Internet- oder WAN-Einstellungen ist meist nicht das richtige.",
		Abfangen: []string{},
		Quellen:  []string{},
	},
}
