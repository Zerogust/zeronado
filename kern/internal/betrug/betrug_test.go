package betrug

import (
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestEchteBleibenFrei(t *testing.T) {
	t.Parallel()
	frei := strings.Fields(nebendomains + ` paypal.co.uk paypal.at paypal-knowledge.com paypal-communications.com klarna.at klarna.app
		zalando.at zalando.ch ebay.at ebay.co.uk lidl.at lidl.fr kaufland.pl mastercard.at amazon.co.jp amazon.fr google.at google.co.uk
		dhl.fr ups.at ing.pl postbank-immobilien.de berliner-volksbank.de volksbank-stuttgart.de sparkasse-koelnbonn.de sparkasse-hannover.de
		ksk-koeln.de vr-bank-muenchen-land.de sparda-bw.de sparkassenversicherung.de sparkasse-bremen.de spk-login.de
		apple-tree.com pineapple.top applebees.com amazonas.de hermes.com ottobock.com aldiana.com upstart.com groups.google.com
		banking.gov.tw accounting.com shipping.online cloud.com my-cloud.top telecom.pt paypay.ne.jp visa-antrag.de postlogin.de
		elsterwerda.de zollstock-shop.de bundesliga.de goggles.shop kleinanzeigen-landwirtschaft.de xn--mller-kva.de xn--e1afmkfd.xn--p1ai
		www.dhl.de.edgekey.net www.paypal.com.cdn.cloudflare.net e1.a.akamaiedge.net paypal.com.akadns.net
		www.amazon.de.fritz.box dhl.de.home.arpa paypal.com.zuhause google.com.local 4.3.2.1.in-addr.arpa dhl.de.multi.surbl.org
		google.github.io teams.microsoft.com.mcas.ms gs.apple.com.v.aaplimg.com www.ebay.com.ebaycdn.net
		amazon.beispiel.de paypal.shopsystem.example.com`)
	for i := range marken {
		for d, m := range bekannt {
			if m == &marken[i] {
				frei = append(frei, d, "www."+d, "login.konto."+d, strings.ToUpper(d)+".")
			}
		}
	}
	for _, d := range frei {
		if b, ok := Pruefe(d); ok {
			t.Errorf("%s: %d Punkte, %s", d, b.Punkte, b.Text)
		}
	}
}

func TestFaelschungen(t *testing.T) {
	t.Parallel()
	for _, f := range []struct{ domain, marke, stufe, merkmal string }{
		// Reizwörter und Endung
		{"paypal-login.top", "PayPal", StufeBlockieren, MerkmalReizwort},
		{"paypal-login-verify.xyz", "PayPal", StufeBlockieren, MerkmalEndung},
		{"dhl-paket.top", "DHL", StufeBlockieren, MerkmalReizwort},
		{"dhlpaket-zoll.click", "DHL", StufeBlockieren, MerkmalReizwort},
		{"hermes-sendung.info", "Hermes", StufeBlockieren, MerkmalReizwort},
		{"sparkasse-pushtan-aktualisierung.top", "Sparkasse", StufeBlockieren, MerkmalReizwort},
		{"deutsche-bank-phototan.online", "Deutsche Bank", StufeBlockieren, MerkmalReizwort},
		{"kleinanzeigen-bezahlen.click", "Kleinanzeigen", StufeBlockieren, MerkmalReizwort},
		{"elster-steuerbescheid.site", "ELSTER", StufeBlockieren, MerkmalReizwort},
		{"zoll-gebuehr.top", "Zoll", StufeBlockieren, MerkmalReizwort},
		{"o2-rechnung.pages.dev", "o2", StufeBlockieren, MerkmalHoster},
		{"vinted.sichere-zahlung.sbs", "Vinted", StufeHinweis, MerkmalReizwort},
		{"vinted.58274.sbs", "Vinted", StufeHinweis, MerkmalEndung},
		{"paypal-login.com", "PayPal", StufeHinweis, MerkmalReizwort},
		{"sparkasse-login-verifizieren.de", "Sparkasse", StufeHinweis, MerkmalReizwort},
		// Echte Domain nur vorn
		{"dhl.de.beispiel.top", "DHL", StufeBlockieren, MerkmalVorne},
		{"www.sparkasse.de.konto-pruefung.net", "Sparkasse", StufeBlockieren, MerkmalVorne},
		{"paypal.com-login.example.top", "PayPal", StufeBlockieren, MerkmalVorne},
		{"vinted.com-oferta123.sbs", "Vinted", StufeBlockieren, MerkmalVorne},
		{"gls-group.pl-b6w.lol", "GLS", StufeBlockieren, MerkmalVorne},
		{"dhl.de.beispiel.de", "DHL", StufeHinweis, MerkmalVorne},
		// Zeichen und Tippfehler
		{"paypa1.com", "PayPal", StufeBlockieren, MerkmalZeichen},
		{"rnicrosoft.com", "Microsoft", StufeBlockieren, MerkmalZeichen},
		{"g00gle.net", "Google", StufeBlockieren, MerkmalZeichen},
		{"kleinanzelgen.info", "Kleinanzeigen", StufeBlockieren, MerkmalZeichen},
		{"comrnerzbank.de", "Commerzbank", StufeBlockieren, MerkmalZeichen},
		{"paypla.com", "PayPal", StufeHinweis, MerkmalTippfehler},
		{"amazn.de", "Amazon", StufeHinweis, MerkmalTippfehler},
		{"vodafonne-rechnung.top", "Vodafone", StufeBlockieren, MerkmalTippfehler},
		// Punycode: аррӏе und раураl in kyrillischer Schrift, päypal
		{"xn--80ak6aa92e.com", "Apple", StufeBlockieren, MerkmalZeichen},
		{"xn--l-7sba6dbr.com", "PayPal", StufeBlockieren, MerkmalZeichen},
		{"www.xn--pypal-gra.com", "PayPal", StufeBlockieren, MerkmalZeichen},
	} {
		b, ok := Pruefe(f.domain)
		if !ok {
			t.Errorf("%s nicht erkannt", f.domain)
			continue
		}
		if b.Marke != f.marke || b.Stufe != f.stufe || !slices.Contains(b.Merkmale, f.merkmal) {
			t.Errorf("%s: %+v", f.domain, b)
		}
		if !strings.HasSuffix(b.Text, ".") || !strings.Contains(b.Text, f.marke) || strings.Contains(b.Text, "„“") {
			t.Errorf("%s: Text %q", f.domain, b.Text)
		}
	}
}

func TestSonderfaelle(t *testing.T) {
	t.Parallel()
	lang := strings.Repeat("paypal-login-", 40)
	for _, d := range []string{"", ".", "..", "com", ".com", "de.", "a..b", "-.top", "xn--.com", "xn--a.xn--b.top", "paypal", "paypal..top",
		lang, lang + ".top", strings.Repeat("a.", 126) + "top", "\xff\xfe.com", "paypal\x00.com", "_dmarc.paypal.com", "*.top", "co.uk", "pages.dev"} {
		Pruefe(d) // darf nur nicht abstürzen
	}
}

func FuzzPruefe(f *testing.F) {
	for _, d := range []string{"dhl.de.beispiel.top", "xn--80ak6aa92e.com", "paypal.com-login.top", "a..b"} {
		f.Add(d)
	}
	f.Fuzz(func(t *testing.T, d string) {
		if b, ok := Pruefe(d); ok && (b.Punkte < HinweisAb || b.Text == "" || b.Marke == "") {
			t.Errorf("%q: %+v", d, b)
		}
	})
}

func TestMarkenliste(t *testing.T) {
	t.Parallel()
	for i := range woerter {
		w := &woerter[i]
		if len(w.text) < 4 && !w.m.mehrdeutig {
			t.Errorf("%s ist zu kurz, um eindeutig zu sein", w.text)
		}
	}
	for _, k := range Katalog {
		if k.Umfang == 0 || k.Lizenz == "" || len(k.Adressen) == 0 {
			t.Errorf("%s ist unvollständig", k.ID)
		}
		for _, a := range k.Adressen {
			if u, err := url.Parse(a); err != nil || u.Scheme != "https" {
				t.Error(a)
			}
		}
	}
}

func BenchmarkPruefe(b *testing.B) {
	for name, d := range map[string]string{
		"harmlos": "www.tagesschau.de", "echt": "www.paypal.com", "lang": "e6858.dsce9.akamaiedge.beispielfirma-technik.net",
		"treffer": "dhl.de.beispiel.top", "punycode": "xn--80ak6aa92e.com",
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Pruefe(d)
			}
		})
	}
}
