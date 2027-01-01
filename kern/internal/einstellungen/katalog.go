package einstellungen

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"dnsblocker/internal/verschluesselt"
)

const hageziQuelle = "github.com/hagezi/dns-blocklists"

func hageziListe(id, name, ausgabe, text string, fuer string, an bool, dateien ...string) Liste {
	l := Liste{ID: id, Name: name, Von: "HaGeZi", Ausgabe: ausgabe, Text: text, Quelle: hageziQuelle, Lizenz: "GPL-3.0", Fuer: []string{fuer}, An: an}
	for _, d := range dateien {
		l.Adressen = append(l.Adressen, hagezi+d+".txt")
	}
	return l
}

func standardListen() []Liste {
	return []Liste{
		hageziListe("werbung", "Werbung und Tracking", "Multi Normal", "Werbung, Tracker und Nutzungsmessung. Gute Grundeinstellung mit wenigen Fehltreffern.", "alle", true, "multi"),
		hageziListe("telemetrie", "Smart-Home-Telemetrie", "Native Tracker", "Nutzungsdaten, die Geräte von Samsung, LG, Amazon, Roku und Xiaomi an ihre Hersteller schicken.", "alle", true, "native.samsung", "native.lgwebos", "native.amazon", "native.roku", "native.xiaomi"),
		hageziListe("streng", "Strenge Liste", "Multi Ultimate", "Blockiert deutlich mehr und trifft öfter daneben. Besser nur für einzelne Gruppen.", "g:arbeit", false, "ultimate"),
		hageziListe("schad", "Schadsoftware und Phishing", "Threat Intelligence Feeds", "Bekannte Betrugsseiten und Schadsoftware.", "alle", true, "tif"),
	}
}

// Pornografie ist der Name der Kategorie. Er steht so in gespeicherten Regeln.
const Pornografie = "Pornografie"

const datingAdresse = "https://raw.githubusercontent.com/ShadowWhisperer/BlockLists/master/Lists/Dating"

// KategorieListen ergänzen den Dienste-Katalog um Kategorien, für die es
// eigene Domainlisten gibt. Steht eine Domain in mehreren, gilt die erste:
// Dating kommt zuerst, weil die NSFW-Liste auch Badoo und Bumble enthält.
var KategorieListen = []struct{ Name, Adresse string }{
	{"Dating", datingAdresse},
	{Pornografie, hagezi + "nsfw.txt"},
	{"Glücksspiel", hagezi + "gambling.txt"},
}

// alteKategorien übersetzt Namen, die früher gespeichert wurden.
var alteKategorien = map[string]string{"Nicht jugendfrei": Pornografie}

// HeutigeKategorie liefert den heutigen Namen einer Kategorie. Unbekannte Namen
// bleiben, wie sie sind.
func HeutigeKategorie(name string) string {
	if n := alteKategorien[name]; n != "" {
		return n
	}
	return name
}

// HeutigeKategorien übersetzt eine Aufzählung und lässt Doppelte weg.
func HeutigeKategorien(namen []string) []string {
	if !slices.ContainsFunc(namen, func(n string) bool { return alteKategorien[n] != "" }) {
		return namen
	}
	aus := make([]string, 0, len(namen))
	for _, n := range namen {
		if n = HeutigeKategorie(n); !slices.Contains(aus, n) {
			aus = append(aus, n)
		}
	}
	return aus
}

// HeutigeZahlen benennt die Schlüssel einer Zählung je Kategorie um. Gibt es
// den alten und den neuen Namen, wird zusammengezählt.
func HeutigeZahlen(m map[string]uint32) {
	for alt, neu := range alteKategorien {
		if n, da := m[alt]; da {
			delete(m, alt)
			m[neu] += n
		}
	}
}

// BenenneKategorienUm bringt Regeln und Zeitkonten auf die heutigen Namen und
// meldet, ob sich etwas geändert hat.
func (e *Einstellungen) BenenneKategorienUm() bool {
	neu := false
	um := func(k *[]string) {
		if n := HeutigeKategorien(*k); !slices.Equal(n, *k) {
			*k, neu = n, true
		}
	}
	for i := range e.Regeln {
		um(&e.Regeln[i].Kategorien)
	}
	for i := range e.Kinder.Zeiten {
		um(&e.Kinder.Zeiten[i].Kategorien)
		um(&e.Kinder.Zeiten[i].Ausnahmen)
	}
	for i := range e.Kinder.LernWahl {
		um(&e.Kinder.LernWahl[i].Zu.Kategorien)
		um(&e.Kinder.LernWahl[i].Offen.Kategorien)
	}
	return neu
}

// ZusatzKatalog ergänzt Dienste und Kategorien, die AdGuard nicht führt.
var ZusatzKatalog = "https://github.com/v2fly/domain-list-community/releases/latest/download/dlc.dat_plain.yml"

// HerstellerListe ordnet MAC-Adressen Herstellern zu.
const HerstellerListe = "https://www.wireshark.org/download/automated/data/manuf"

// AnbieterKatalog enthält Anbieter für die verschlüsselte Auflösung.
var AnbieterKatalog = []struct {
	Anbieter
	Text string `json:"text"`
	// Wege sind die Protokolle, auf denen er antwortet. Geprüft mit
	// TestEchteAnbieter am 31.12.2026.
	Wege []string `json:"wege"`
}{
	{Anbieter{Name: "Quad9", Adresse: "9.9.9.9:853", TLSName: "dns.quad9.net"}, "Stiftung in der Schweiz, blockiert bekannte Schadseiten.", []string{ProtTLS, ProtQUIC, ProtHTTPS}},
	{Anbieter{Name: "Cloudflare", Adresse: "1.1.1.1:853", TLSName: "cloudflare-dns.com"}, "Großer Anbieter aus den USA, ohne Filter.", []string{ProtTLS, ProtHTTPS, ProtHTTP3}},
	{Anbieter{Name: "DNS4EU", Adresse: "86.54.11.100:853", TLSName: "unfiltered.joindns4.eu"}, "Von der EU gefördert, hier ohne Filter.", []string{ProtTLS, ProtHTTPS}},
	{Anbieter{Name: "Digitalcourage", Adresse: "5.9.164.112:853", TLSName: "dns3.digitalcourage.de"}, "Verein aus Bielefeld, ohne Filter.", []string{ProtTLS}},
	{Anbieter{Name: "dnsforge", Adresse: "176.9.93.198:853", TLSName: "dnsforge.de"}, "Privat betrieben in Deutschland, filtert selbst schon Werbung.", []string{ProtTLS, ProtQUIC, ProtHTTPS}},
	{Anbieter{Name: "AdGuard", Adresse: "94.140.14.140:853", TLSName: "unfiltered.adguard-dns.com"}, "Hier in der Fassung ohne Filter.", []string{ProtTLS, ProtQUIC, ProtHTTPS, ProtHTTP3}},
	{Anbieter{Name: "Google", Adresse: "8.8.8.8:853", TLSName: "dns.google"}, "Großer Anbieter aus den USA, ohne Filter.", []string{ProtTLS, ProtHTTPS, ProtHTTP3}},
}

// NeueID erzeugt eine zufällige Kennung.
func NeueID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "x" + hex.EncodeToString(b)
}

// Kopie ist unabhängig vom Original und darf verändert werden.
func (e *Einstellungen) Kopie() *Einstellungen {
	roh, err := json.Marshal(e)
	if err != nil {
		panic(err) // nur einfache Felder, kann nicht scheitern
	}
	k := new(Einstellungen)
	if err := json.Unmarshal(roh, k); err != nil {
		panic(err)
	}
	return k
}

// EntferneZiel nimmt ein gelöschtes Gerät, Netz oder eine Gruppe aus allen
// Regeln und Listen. Regeln, die dann für niemanden gelten, entfallen.
func (e *Einstellungen) EntferneZiel(ziel string) {
	ohne := func(z []string) []string {
		return slices.DeleteFunc(z, func(s string) bool { return s == ziel })
	}
	for i := range e.Listen {
		e.Listen[i].Fuer = ohne(e.Listen[i].Fuer)
	}
	for i := range e.Regeln {
		e.Regeln[i].Fuer = ohne(e.Regeln[i].Fuer)
	}
	e.Regeln = slices.DeleteFunc(e.Regeln, func(r Regel) bool { return len(r.Fuer) == 0 })
	e.DNS.SafeSearch = ohne(e.DNS.SafeSearch)
	e.Kinder.entferneZiel(ziel, ohne)
	e.Meldungen.EntferneZiel(ziel)
	art, id, _ := strings.Cut(ziel, ":")
	switch art {
	case "d":
		weg := func(s string) bool { return s == id }
		e.Waechter.Mit, e.Waechter.Ohne = slices.DeleteFunc(e.Waechter.Mit, weg), slices.DeleteFunc(e.Waechter.Ohne, weg)
		e.Log.Ohne = slices.DeleteFunc(e.Log.Ohne, weg)
		e.Webfilter.Geraete = slices.DeleteFunc(e.Webfilter.Geraete, weg)
		// Ein gelöschtes Gerät darf auch von unterwegs nicht mehr fragen.
		e.Unterwegs.Zugaenge = slices.DeleteFunc(e.Unterwegs.Zugaenge, func(z verschluesselt.Zugang) bool { return z.Geraet == id })
	case "g":
		for i := range e.Netze {
			if e.Netze[i].Gruppe == id {
				e.Netze[i].Gruppe = ""
			}
		}
		maps.DeleteFunc(e.Erkennung.Gruppen, func(_, g string) bool { return g == id })
	}
}
