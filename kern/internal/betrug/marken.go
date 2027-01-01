package betrug

// Arten von Marken. Sie bestimmen, welche Reizwörter zu einer Marke passen.
const (
	artBank = 1 << iota
	artZahlung
	artPaket
	artHandel
	artAmt
	artMobil
	artKonto
	alleArten = 1<<iota - 1
)

type marke struct {
	name string
	art  int
	// echt nennt echte Domains. Die erste steht im Hinweistext.
	echt string
	// worte sind die Schreibweisen in fremden Domains. Ohne Angabe ist es der
	// erste Teil der ersten echten Domain.
	worte string
	// mehrdeutig: Das Wort hat auch andere Bedeutungen oder ist sehr kurz. Es
	// zählt nur für sich allein stehend und nie als Tippfehler.
	mehrdeutig bool
	// regional: Viele selbstständige Häuser mit eigenen Domains. Unter
	// gewöhnlichen Endungen gibt es deshalb höchstens einen Hinweis.
	regional bool
	// ohneTipp: Der Name liegt zu nah an gewöhnlichen Wörtern (iCloud, cloud).
	ohneTipp bool
}

// marken ist von Hand gepflegt. Geprüft am 31.12.2026 durch Abruf von
// https://<domain>/ (Ziel der Weiterleitung und Seitentitel) und am Zertifikat:
//
//	T  Seitentitel nennt die Marke
//	W  leitet auf die echte Hauptseite weiter
//	Z  Zertifikat ist auf den Betreiber ausgestellt oder das Zertifikat der
//	   Hauptdomain führt die Domain mit auf
//	L  eine echte Seite der Marke verlinkt dorthin
//
// Seiten, die Programme abweisen, sind nur mit Z oder L belegt.
var marken = []marke{
	// Banken und Sparkassen
	{name: "Sparkasse", art: artBank, regional: true, worte: "sparkasse sparkassen pushtan",
		echt: "sparkasse.de " + // T
			"sparkasse.at " + // T
			"haspa.de berliner-sparkasse.de"}, // T
	{name: "Volksbanken Raiffeisenbanken", art: artBank, regional: true, worte: "volksbank volksbanken raiffeisenbank raiffeisenbanken",
		echt: "vr.de volksbank.at raiffeisen.at raiffeisen.de"}, // T
	{name: "Sparda-Bank", art: artBank, regional: true, worte: "spardabank sparda-bank",
		echt: "sparda.de sparda-bank.de"}, // T, Z von sparda.de
	{name: "Deutsche Bank", art: artBank, worte: "deutschebank deutsche-bank", echt: "deutsche-bank.de db.com"},                                     // T Z
	{name: "Commerzbank", art: artBank, echt: "commerzbank.de commerzbank.com"},                                                                     // T Z
	{name: "comdirect", art: artBank, echt: "comdirect.de"},                                                                                         // T Z
	{name: "Postbank", art: artBank, echt: "postbank.de"},                                                                                           // T Z
	{name: "ING", art: artBank, mehrdeutig: true, worte: "ing ingdiba ing-diba", echt: "ing.de ing.com ing-diba.de diba.de ing.at ing-diba.at"},     // T Z, übrige Z von ing.de
	{name: "DKB", art: artBank, mehrdeutig: true, echt: "dkb.de"},                                                                                   // T Z
	{name: "HypoVereinsbank", art: artBank, worte: "hypovereinsbank", echt: "hypovereinsbank.de hypovereinsbank.com my-hypovereinsbank.com hvb.de"}, // T Z
	{name: "TARGOBANK", art: artBank, echt: "targobank.de"},                                                                                         // T Z
	{name: "Santander", art: artBank, regional: true, echt: "santander.de santander.com santanderbank.de santanderconsumer.com openbank.de"},        // Z, W auf openbank.de
	{name: "norisbank", art: artBank, echt: "norisbank.de"},                                                                                         // T Z
	{name: "N26", art: artBank, mehrdeutig: true, echt: "n26.com n26.de"},                                                                           // T Z
	{name: "Consorsbank", art: artBank, worte: "consorsbank consorsfinanz", echt: "consorsbank.de consors.de consorsfinanz.de"},                     // T Z
	{name: "Trade Republic", art: artBank, worte: "traderepublic trade-republic", echt: "traderepublic.com"},                                        // T
	{name: "apoBank", ohneTipp: true, art: artBank, echt: "apobank.de"},                                                                             // T
	{name: "BBBank", ohneTipp: true, art: artBank, echt: "bbbank.de"},                                                                               // T
	{name: "KfW", art: artBank | artAmt, mehrdeutig: true, echt: "kfw.de"},                                                                          // T
	{name: "Hanseatic Bank", art: artBank, worte: "hanseaticbank hanseatic-bank", echt: "hanseaticbank.de"},                                         // T
	{name: "easybank (früher Barclays)", art: artBank, worte: "barclays barclaycard", echt: "easybank.de barclays.de barclays.com barclays.co.uk"},  // T W Z
	{name: "Revolut", art: artBank, echt: "revolut.com"},                                                                                            // T
	{name: "flatex", ohneTipp: true, art: artBank, echt: "flatex.de"},                                                                               // T Z

	// Zahlungsdienste
	{name: "PayPal", art: artZahlung, echt: "paypal.com " + // T Z
		"paypal.de paypal.me paypalobjects.com paypal-support.com paypal-business.co.uk paypal-business.com.au " + // Z von paypal.com
		"paypal-businesscenter.com paypal-passport.com paypal-gifts.com paypal-information.com paypal-deutschland.de"},
	{name: "Klarna", art: artZahlung, echt: "klarna.com klarna.de klarnaschulden.de"},                                   // T, Z von klarna.com
	{name: "Mastercard", art: artZahlung, echt: "mastercard.com mastercard.de"},                                         // Z
	{name: "American Express", art: artZahlung, worte: "americanexpress american-express", echt: "americanexpress.com"}, // T Z
	{name: "Wero", art: artZahlung, mehrdeutig: true, worte: "wero", echt: "wero-wallet.eu"},                            // T

	// Paketdienste
	{name: "DHL", art: artPaket, mehrdeutig: true, echt: "dhl.de dhl.com " + // T Z
		"dhlpaket.de dhlparcel.de dhlparcel.com dhlparcel.info dhlecommerce.at mydhli.com dhlexpress.com.pl"}, // Z von dhl.de, dhl.com und dpdhl.com
	{name: "Deutsche Post", art: artPaket, worte: "deutschepost deutsche-post postident",
		echt: "deutschepost.de deutschepost.com postident.de postid.de epost.de"}, // T, Z von deutschepost.de
	{name: "Hermes", art: artPaket, mehrdeutig: true, worte: "hermes myhermes", echt: "myhermes.de hermesworld.com"},                                          // T Z
	{name: "DPD", art: artPaket, mehrdeutig: true, echt: "dpd.com dpd.de"},                                                                                    // T W
	{name: "GLS", art: artPaket | artBank, mehrdeutig: true, worte: "gls gls-group", echt: "gls-group.com gls-group.eu gls-germany.com gls-pakete.de gls.de"}, // T W, L gls-pakete.de, gls.de ist die GLS Bank
	{name: "UPS", art: artPaket, mehrdeutig: true, echt: "ups.com ups.de"},                                                                                    // Z
	{name: "FedEx", art: artPaket, echt: "fedex.com"},                                                                                                         // T Z

	// Händler und Marktplätze
	{name: "eBay", art: artHandel, mehrdeutig: true, echt: "ebay.de ebay.com"},                                                      // Z
	{name: "Kleinanzeigen", art: artHandel, regional: true, worte: "kleinanzeigen", echt: "kleinanzeigen.de ebay-kleinanzeigen.de"}, // T Z
	{name: "Vinted", art: artHandel, echt: "vinted.de vinted.com"},                                                                  // T
	{name: "OTTO", art: artHandel, mehrdeutig: true, echt: "otto.de"},                                                               // T Z
	{name: "Zalando", art: artHandel, echt: "zalando.de zalando.com"},                                                               // T Z
	{name: "MediaMarkt", art: artHandel, worte: "mediamarkt media-markt", echt: "mediamarkt.de"},                                    // T Z
	{name: "Lidl", art: artHandel, mehrdeutig: true, echt: "lidl.de lidl.com lidl-service.com"},                                     // T Z
	{name: "ALDI", art: artHandel, mehrdeutig: true, worte: "aldi", echt: "aldi-nord.de aldi-sued.de aldi.com"},                     // T, L aldi-sued.de von alditalk.de, aldi.com von aldi-nord.de
	{name: "Kaufland", art: artHandel, echt: "kaufland.de kaufland.com"},                                                            // T Z
	{name: "REWE", art: artHandel, mehrdeutig: true, echt: "rewe.de"},                                                               // T
	{name: "Rossmann", art: artHandel, mehrdeutig: true, echt: "rossmann.de"},                                                       // L von unternehmen.rossmann.de
	{name: "IKEA", art: artHandel, mehrdeutig: true, echt: "ikea.com ikea.de"},                                                      // T W
	{name: "CHECK24", art: artHandel, echt: "check24.de"},                                                                           // T
	{name: "Booking.com", art: artHandel, mehrdeutig: true, worte: "bookingcom booking-com", echt: "booking.com"},                   // Z

	// Behörden
	{name: "ELSTER", art: artAmt, mehrdeutig: true, echt: "elster.de"},                                                                                          // T
	{name: "Bundeszentralamt für Steuern", art: artAmt, worte: "bzst bundeszentralamt", echt: "bzst.de finanzamt.de"},                                           // T W
	{name: "BundID", art: artAmt, worte: "bundid", echt: "id.bund.de bund.de"},                                                                                  // T
	{name: "Zoll", art: artAmt | artPaket, mehrdeutig: true, echt: "zoll.de"},                                                                                   // T
	{name: "Bundesagentur für Arbeit", art: artAmt, worte: "arbeitsagentur", echt: "arbeitsagentur.de"},                                                         // T Z
	{name: "Rundfunkbeitrag", art: artAmt, echt: "rundfunkbeitrag.de"},                                                                                          // T
	{name: "Deutsche Rentenversicherung", art: artAmt, worte: "deutscherentenversicherung deutsche-rentenversicherung", echt: "deutsche-rentenversicherung.de"}, // unbestätigt, zeigte nur eine Wartungsseite
	{name: "Bundesfinanzministerium", art: artAmt, echt: "bundesfinanzministerium.de"},                                                                          // T
	{name: "Kraftfahrt-Bundesamt", art: artAmt, worte: "kraftfahrtbundesamt kraftfahrt-bundesamt", echt: "kba.de kraftfahrt-bundesamt.de"},                      // T Z

	// Mobilfunk und Anschluss
	{name: "Telekom", art: artMobil, regional: true, worte: "telekom", echt: "telekom.de telekom.com t-mobile.de t-online.de"}, // T W
	{name: "Vodafone", art: artMobil, echt: "vodafone.de vodafone.com"},                                                        // T Z
	{name: "o2", art: artMobil, mehrdeutig: true, worte: "o2 o2online", echt: "o2online.de o2.de telefonica.de"},               // T W Z
	{name: "1&1", art: artMobil, worte: "1und1", echt: "1und1.de"},                                                             // T Z
	{name: "congstar", art: artMobil, echt: "congstar.de"},                                                                     // T Z
	{name: "freenet", art: artMobil, mehrdeutig: true, echt: "freenet.de freenet-mobilfunk.de"},                                // T W
	{name: "klarmobil", art: artMobil, echt: "klarmobil.de"},                                                                   // T
	{name: "WEB.DE", art: artMobil, worte: "webde", echt: "web.de"},                                                            // T Z
	{name: "GMX", art: artMobil, mehrdeutig: true, echt: "gmx.net gmx.de"},                                                     // T Z

	// Große Konten
	{name: "Google", art: artKonto, worte: "google gmail", echt: "google.com google.de googleapis.com googleusercontent.com"},                          // T, Z
	{name: "Apple", art: artKonto, mehrdeutig: true, worte: "apple appleid", echt: "apple.com"},                                                        // T Z
	{name: "iCloud", ohneTipp: true, art: artKonto, echt: "icloud.com"},                                                                                // T Z
	{name: "Microsoft", art: artKonto, worte: "microsoft", echt: "microsoft.com microsoftonline.com live.com office.com outlook.com microsoft365.com"}, // T Z
	{name: "Amazon", art: artKonto | artHandel, echt: "amazon.de amazon.com amazon.co.uk amazon.co.jp"},                                                // T Z
}

// betreiber sind Verteilnetze und Postfilter, unter denen der Name eines
// Kunden regulär vorn steht, etwa www.dhl.de.edgekey.net. Abgeglichen mit der
// Tranco-Rangliste samt Unterdomains.
// keinTipp sind gebräuchliche Namen, die nur zufällig um einen Buchstaben von
// einer Marke abweichen.
const keinTipp = "telecom telkom telesom paypay klara klarta amaron revolt vinteo deutschehost goggle mediamark mediamart mediamarket postback pushtap"

const betreiber = "akadns.net akamai.net akamaiedge.net akamaihd.net akamaized.net edgekey.net edgesuite.net " +
	"cloudflare.net cloudflare.com cloudfront.net amazonaws.com awsglobalaccelerator.com fastly.net fastlylb.net " +
	"azureedge.net azurefd.net trafficmanager.net windows.net azure.com cdn77.org gcdn.co incapdns.net impervadns.net " +
	"aaplimg.com fastly-edge.com b-msedge.net bx-msedge.net wac-msedge.net wac-dc-msedge.net mcas.ms akamaitech.net " +
	"cdngslb.com alikunlun.com ks-cdn.com omtrdc.net ebaycdn.net datadome.co " +
	"outlook.com office365.us mimecast.com pphosted.com messagelabs.com sendgrid.net " +
	"spamhaus.org surbl.org uribl.com fritz.box home.arpa arpa"

// endungen kommen in der Warnliste von CERT Polska mindestens doppelt so oft
// vor, wie ihr Anteil an der Tranco-Rangliste erwarten ließe (gemessen am
// 31.12.2026). Nach Erfahrung ergänzt: xyz, vip, buzz, quest, monster und die
// früher kostenlosen Endungen tk, ml, ga, cf, gq.
const endungen = "sbs casa cyou digital cfd bond lat autos mom rest store hair shop click help live pics qpon skin lol " +
	"forum icu site beer pro surf top homes info online club cc " +
	"xyz vip buzz quest monster tk ml ga cf gq"

// Reizwörter nach Art. Der Wert vor dem Doppelpunkt sind Punkte.
var reizworte = []struct {
	punkte, art int
	worte       string
}{
	{30, alleArten, "login signin logon anmelden anmeldung einloggen konto account accounts verify verifizieren verifizierung verifikation verification " +
		"bestaetigen bestaetigung confirm validierung legitimation identitaet sicherheit security secure sicher kundenservice kundencenter " +
		"gesperrt sperrung entsperren entsperrung freischalten freischaltung reaktivieren reaktivierung aktualisieren aktualisierung " +
		"zahlung bezahlen bezahlung payment rechnung erstattung rueckerstattung refund mahnung passwort password wallet warnung alert"},
	{30, artBank | artZahlung, "tan photo phototan banking onlinebanking netbanking bank kunden kunde karte kreditkarte umstellung ueberweisung datenabgleich"},
	{30, artPaket, "paket pakete sendung sendungsverfolgung lieferung zustellung tracking track trace zoll gebuehr gebuehren nachsendung " +
		"parcel package delivery abholung umleitung packstation redelivery"},
	{30, artHandel, "outlet sale rabatt ausverkauf gutschein gutscheine gewinnspiel gewinn kaeuferschutz direktkaufen bezahlvorgang zahlungen lieferung bestellung order auftrag"},
	{30, artAmt, "steuer steuern bescheid steuerbescheid gebuehr gebuehren antrag foerderung rueckzahlung bussgeld paket"},
	{30, artMobil, "rechnungen guthaben aufladen vertrag kunde kunden mail"},
	{30, artKonto, "id support recovery unlock find cloud gutschein kunden prime"},
	{15, alleArten, "service services support online shop store app kunde kunden hilfe help center info update updates web portal mein meine my " +
		"de com net eu www germany deutschland mobile mobil aktion bonus promo"},
}
