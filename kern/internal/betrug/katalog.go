package betrug

// Vorschlag ist eine geprüfte Liste gegen Betrug für den Listenkatalog. Die
// Felder heißen wie bei einstellungen.Liste.
type Vorschlag struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Von      string   `json:"von"`
	Ausgabe  string   `json:"ausgabe"`
	Text     string   `json:"text"`
	Quelle   string   `json:"quelle"`
	Lizenz   string   `json:"lizenz"`
	Adressen []string `json:"adressen"`
	Umfang   int      `json:"umfang"` // Domains am 31.12.2026
	An       bool     `json:"an"`
}

// Katalog nennt geprüfte Listen. „Schadsoftware und Phishing“ von HaGeZi (TIF)
// ist im Blocker schon aktiv. Gemessen am 31.12.2026 enthält sie 99,7 % der
// Fake-Liste, 44 % der Warnliste von CERT Polska, 41 % der Phishing-Liste von
// RPi-List und 9 % von Phishing.Database.
var Katalog = []Vorschlag{
	{ID: "certpl", Name: "Amtliche Warnliste aus Polen", Von: "CERT Polska", Ausgabe: "Warning List",
		Text:   "Betrugsseiten der letzten sechs Monate, geprüft vom staatlichen CERT. Schwerpunkt Polen, viele Maschen laufen aber europaweit.",
		Quelle: "https://cert.pl/en/warning-list/", Lizenz: "Nutzung zu jedem Zweck erlaubt",
		Adressen: []string{"https://hole.cert.pl/domains/v2/domains.txt"}, Umfang: 129856, An: true},
	{ID: "rpiphish", Name: "Phishing-Angriffe", Von: "RPi-List", Ausgabe: "Phishing-Angriffe",
		Text:   "Deutschsprachiges Projekt mit Meldungen von Nutzern. Trifft auch einzelne Kurzlink- und Newsletter-Dienste.",
		Quelle: "https://github.com/RPiList/specials", Lizenz: "nicht angegeben",
		Adressen: []string{"https://raw.githubusercontent.com/RPiList/specials/master/Blocklisten/Phishing-Angriffe"}, Umfang: 146010},
	{ID: "phishdb", Name: "Phishing-Datenbank", Von: "Phishing.Database", Ausgabe: "Active Domains",
		Text:   "Sehr umfangreich, sperrt aber auch bekannte Seiten wie amazon.ie und den Videodienst von Netflix.",
		Quelle: "https://github.com/Phishing-Database/Phishing.Database", Lizenz: "MIT",
		Adressen: []string{"https://phish.co.za/latest/phishing-domains-ACTIVE.txt"}, Umfang: 393373},
}
