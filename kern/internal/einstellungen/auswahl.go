package einstellungen

// Auswahl ist eine Liste im Katalog samt Angaben, die beim Aussuchen helfen.
type Auswahl struct {
	Liste
	Zweck string `json:"zweck"`
	// Staerke: 1 trifft fast nie daneben, 2 gelegentlich, 3 öfter.
	Staerke int `json:"staerke"`
	// Groesse ist die ungefähre Zahl der Domains.
	Groesse   int  `json:"groesse"`
	Empfohlen bool `json:"empfohlen"`
}

// Zwecke in der Reihenfolge, in der die Oberfläche sie zeigt.
const (
	zweckGrund   = "Werbung und Tracking"
	zweckSchad   = "Betrug und Schadsoftware"
	zweckGeraete = "Geräte, die nach Hause telefonieren"
	zweckInhalt  = "Inhalte und Jugendschutz"
	zweckUmgehen = "Umgehung verhindern"
)

// KatWerbung sind Anbieter von Werbung und Nutzungsmessung, auch in Apps.
const KatWerbung = zweckGrund

// Kategorien, über die sich der Schutz umgehen lässt.
const (
	KatVPN    = "VPN und Privatsphäre"
	KatProxy  = "Proxy und Tor"
	KatFremde = "Fremdes DNS"
)

// ZumUmgehen meldet, ob eine Kategorie am Blocker vorbeiführt.
func ZumUmgehen(kategorie string) bool {
	return kategorie == KatVPN || kategorie == KatProxy || kategorie == KatFremde
}

// Schuetzt meldet Listen gegen Betrug und Schadsoftware. Dass sie selten
// treffen, ist bei ihnen ein gutes Zeichen.
func (a *Auswahl) Schuetzt() bool { return a.Zweck == zweckSchad }

func andere(id, name, von, text, quelle, lizenz, adresse string) Liste {
	return Liste{ID: id, Name: name, Von: von, Ausgabe: name, Text: text, Quelle: quelle, Lizenz: lizenz, Adressen: []string{adresse}, Fuer: []string{"alle"}, An: true}
}

// Katalog enthält alle Listen zum Aussuchen.
func Katalog() []Auswahl {
	h := func(id, name, ausgabe, text string, dateien ...string) Liste {
		return hageziListe(id, name, ausgabe, text, "alle", true, dateien...)
	}
	const gh = "https://raw.githubusercontent.com/"
	return []Auswahl{
		{h("light", "HaGeZi Light", "Multi Light", "Nur das Nötigste. Für Haushalte, in denen nichts haken darf.", "light"), zweckGrund, 1, 102000, false},
		{h("werbung", "HaGeZi Normal", "Multi Normal", "Werbung, Tracker und Nutzungsmessung. Gute Grundeinstellung mit wenigen Fehltreffern.", "multi"), zweckGrund, 1, 197000, true},
		{h("pro", "HaGeZi Pro", "Multi Pro", "Blockiert mehr als Normal, einzelne Funktionen in Apps können ausfallen.", "pro"), zweckGrund, 2, 242000, false},
		{h("proplus", "HaGeZi Pro++", "Multi Pro++", "Streng. Rechne mit Seiten, die du von Hand freigeben musst.", "pro.plus"), zweckGrund, 3, 285000, false},
		{h("streng", "HaGeZi Ultimate", "Multi Ultimate", "Die strengste Fassung. Besser nur für einzelne Gruppen.", "ultimate"), zweckGrund, 3, 310000, false},
		{andere("oisdklein", "OISD Small", "OISD", "Vor allem Werbung, bewusst zurückhaltend.", "oisd.nl", "GPL-3.0", "https://small.oisd.nl/"), zweckGrund, 1, 71000, false},
		{andere("oisd", "OISD Big", "OISD", "Werbung, Tracker und Schadsoftware in einer Liste, auf wenige Fehltreffer ausgelegt.", "oisd.nl", "GPL-3.0", "https://big.oisd.nl/"), zweckGrund, 1, 221000, false},
		{andere("adguard", "AdGuard DNS filter", "AdGuard", "Die Standardliste von AdGuard Home.", "github.com/AdguardTeam/AdGuardSDNSFilter", "GPL-3.0", "https://adguardteam.github.io/AdGuardSDNSFilter/Filters/filter.txt"), zweckGrund, 1, 0, false},
		{andere("stevenblack", "StevenBlack hosts", "Steven Black", "Die Standardliste von Pi-hole, fasst mehrere gepflegte Listen zusammen.", "github.com/StevenBlack/hosts", "MIT", gh+"StevenBlack/hosts/master/hosts"), zweckGrund, 1, 0, false},
		{andere("einshosts", "1Hosts Lite", "badmojr", "Werbung und Tracker, Schwerpunkt Handy-Apps.", "github.com/badmojr/1Hosts", "MPL-2.0", "https://cdn.jsdelivr.net/gh/badmojr/1Hosts@master/Lite/adblock.txt"), zweckGrund, 2, 102000, false},
		{andere("lowe", "Peter Lowe’s List", "Peter Lowe", "Kleine, seit Jahren von Hand gepflegte Liste mit Werbeservern.", "pgl.yoyo.org/adservers", "Siehe Quelle", "https://pgl.yoyo.org/adservers/serverlist.php?hostformat=adblockplus&showintro=1&mimetype=plaintext"), zweckGrund, 1, 3500, false},
		{andere("tracking", "ShadowWhisperer Tracking", "ShadowWhisperer", "Zusätzliche Tracker und Zählpixel.", "github.com/ShadowWhisperer/BlockLists", "Unlicense", gh+"ShadowWhisperer/BlockLists/master/Lists/Tracking"), zweckGrund, 2, 135000, false},
		{h("popup", "Pop-up-Werbung", "Pop-Up Ads", "Aufdringliche Fenster und Weiterleitungen auf zweifelhaften Seiten.", "popupads"), zweckGrund, 1, 74000, false},

		{h("schad", "Schadsoftware und Phishing", "Threat Intelligence Feeds", "Bekannte Betrugsseiten und Schadsoftware, die umfangreichste Fassung.", "tif"), zweckSchad, 1, 863000, true},
		{h("schadmittel", "Schadsoftware, mittlere Fassung", "Threat Intelligence Feeds Medium", "Das Wichtigste davon, braucht weniger Arbeitsspeicher.", "tif.medium"), zweckSchad, 1, 257000, false},
		{h("fake", "Fake-Shops und Abofallen", "Fake", "Gefälschte Läden, Abofallen und nachgemachte Anmeldeseiten.", "fake"), zweckSchad, 1, 9700, true},
		{andere("phishing", "Phishing Army", "Phishing Army", "Gefälschte Anmeldeseiten, täglich aus mehreren Meldestellen.", "phishing.army", "Siehe Quelle", "https://phishing.army/download/phishing_army_blocklist_extended.txt"), zweckSchad, 1, 147000, false},
		{andere("urlhaus", "URLhaus", "malware-filter", "Seiten, die gerade Schadsoftware verteilen, gemeldet an abuse.ch.", "gitlab.com/malware-filter/urlhaus-filter", "Siehe Quelle", "https://malware-filter.gitlab.io/malware-filter/urlhaus-filter-agh.txt"), zweckSchad, 1, 3100, false},
		{andere("scam", "Scam Blocklist", "DurableNapkin", "Kleine Liste mit Betrugsseiten.", "github.com/durablenapkin/scamblocklist", "MIT", gh+"durablenapkin/scamblocklist/master/adguard.txt"), zweckSchad, 1, 900, false},
		{andere("stalker", "Stalkerware", "Echap", "Apps, mit denen Handys heimlich überwacht werden.", "github.com/AssoEchap/stalkerware-indicators", "Siehe Quelle", gh+"AssoEchap/stalkerware-indicators/master/generated/hosts"), zweckSchad, 1, 900, false},
		{andere("nocoin", "NoCoin", "hoshsadiq", "Seiten, die heimlich mit deinem Rechner Kryptogeld schürfen.", "github.com/hoshsadiq/adblock-nocoin-list", "MIT", gh+"hoshsadiq/adblock-nocoin-list/master/hosts.txt"), zweckSchad, 1, 300, false},
		{h("dyndns", "DynDNS-Adressen", "Dynamic DNS", "Oft für Betrug missbraucht. Trifft auch private Server, etwa deinen eigenen DynDNS-Namen.", "dyndns"), zweckSchad, 3, 1900, false},

		{h("telemetrie", "Smart-Home-Telemetrie", "Native Tracker", "Nutzungsdaten von Geräten der Hersteller Samsung, LG, Amazon, Roku und Xiaomi.", "native.samsung", "native.lgwebos", "native.amazon", "native.roku", "native.xiaomi"), zweckGeraete, 1, 1500, true},
		{andere("fernseher", "Smart-TV", "Perflyst", "Werbung und Messung auf Fernsehern verschiedener Marken.", "github.com/Perflyst/PiHoleBlocklist", "MIT", gh+"Perflyst/PiHoleBlocklist/master/SmartTV-AGH.txt"), zweckGeraete, 2, 160, false},
		{h("windows", "Windows und Office", "Native Tracker Windows/Office", "Nutzungsdaten, die Windows und Office an Microsoft schicken.", "native.winoffice"), zweckGeraete, 1, 400, false},
		{h("apple", "Apple-Geräte", "Native Tracker Apple", "Nutzungsdaten von iPhone, iPad und Mac.", "native.apple"), zweckGeraete, 1, 100, false},
		{h("huawei", "Huawei-Geräte", "Native Tracker Huawei", "Nutzungsdaten von Huawei-Handys.", "native.huawei"), zweckGeraete, 1, 150, false},
		{h("oppo", "Oppo, Realme und Vivo", "Native Tracker Oppo/Realme/Vivo", "Nutzungsdaten von Handys dieser Marken.", "native.oppo-realme", "native.vivo"), zweckGeraete, 1, 800, false},
		{h("tiktok", "TikTok-Tracking", "Native Tracker TikTok", "Nur das Mitlesen. Die App läuft weiter.", "native.tiktok"), zweckGeraete, 1, 540, false},

		{h("spiel", "Glücksspiel", "Gambling", "Wetten, Casinos und Lotterien.", "gambling"), zweckInhalt, 1, 756000, false},
		{h("nsfw", Pornografie, "NSFW", "Pornografie und ähnliche Inhalte.", "nsfw"), zweckInhalt, 1, 311000, false},
		{h("sozial", "Soziale Netzwerke", "Social Networks", "Sperrt soziale Netzwerke ganz. Für einzelne Dienste nimm besser die Seite „Dienste“.", "social"), zweckInhalt, 1, 8300, false},
		{h("piraterie", "Illegale Streams und Downloads", "Anti-Piracy", "Seiten mit raubkopierten Filmen, Spielen und Programmen.", "anti.piracy"), zweckInhalt, 1, 66000, false},
		{andere("dating", "Dating", "ShadowWhisperer", "Dating-Seiten und -Apps.", "github.com/ShadowWhisperer/BlockLists", "Unlicense", datingAdresse), zweckInhalt, 1, 1500, false},
		{h("suche", "Suchmaschinen ohne Jugendschutz", "Safesearch not supported", "Lässt nur Suchmaschinen zu, die einen Jugendschutz-Filter haben.", "nosafesearch"), zweckInhalt, 1, 100, false},

		{h("umgehung", "VPN, Proxy und fremdes DNS", "DoH/VPN/TOR/Proxy Bypass", "Sperrt alles auf einmal, auch VPN-Dienste, die du selbst nutzt. Einzelne Anbieter wählst du unter „Dienste“.", "doh-vpn-proxy-bypass"), zweckUmgehen, 2, 15000, false},
		{h("kurzlinks", "Kurzlinks", "URL Shortener", "Kurzadressen verbergen, wohin ein Link führt. Danach gehen auch harmlose Kurzlinks nicht mehr.", "urlshortener"), zweckUmgehen, 3, 9400, false},
	}
}
