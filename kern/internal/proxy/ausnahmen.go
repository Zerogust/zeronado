package proxy

import (
	"net/netip"
	"slices"
	"strings"
)

// festeAusnahmen werden nie geöffnet, das lässt sich nicht abschalten. Die
// Liste ist bewusst großzügig: Ein Eintrag zu viel heißt nur, dass eine Seite
// ungeprüft bleibt.
var festeAusnahmen = strings.Fields(`
	bank ing.de dkb.de comdirect.de n26.com haspa.de bunq.com revolut.com wise.com vr.de atruvia.de fiducia.de
	starfinanz.de santander.de unicredit.eu bawag.at raiffeisen.at raiffeisen.ch ubs.com postfinance.ch zkb.ch
	1822direkt.de 1822direkt.com barclays.de barclays.co.uk advanzia.com hsbc.com chase.com wellsfargo.com citi.com
	traderepublic.com scalable.capital flatex.de flatexdegiro.com degiro.de justtrade.com schwab.com fidelity.com
	coinbase.com kraken.com binance.com bitpanda.com finanzguru.de

	paypal.com paypal.de paypalobjects.com stripe.com stripe.network klarna.com klarna.de klarna.net sofort.com
	giropay.de paydirekt.de wero-wallet.eu adyen.com adyenpayments.com mollie.com braintreegateway.com
	braintree-api.com cardinalcommerce.com arcot.com worldpay.com payone.com computop.com computop-paygate.com
	sumup.com squareup.com checkout.com americanexpress.com visa.com visa.de mastercard.com mastercard.de
	pay.google.com payments.google.com pay.amazon.com pay.amazon.de amazonpay.com

	gematik.de tk.de aok.de barmer.de dak.de hkk.de kkh.de sbk.org knappschaft.de kbv.de 116117.de doctolib.de
	doctolib.fr doctolib.com jameda.de teleclinic.com zavamed.com docmorris.de netdoktor.de samedi.de mychart.com
	nhs.uk ihre-pvs.de

	gov mil bund.de bundid.de elster.de arbeitsagentur.de deutsche-rentenversicherung.de justiz.de polizei.de
	service-bw.de bayern.de baden-wuerttemberg.de berlin.de brandenburg.de bremen.de hamburg.de hessen.de
	niedersachsen.de nrw.de rlp.de saarland.de sachsen.de sachsen-anhalt.de schleswig-holstein.de thueringen.de
	regierung-mv.de mv-regierung.de europa.eu gv.at admin.ch gov.uk gouv.fr

	apple.com icloud.com icloud-content.com apple-cloudkit.com cdn-apple.com mzstatic.com itunes.com aaplimg.com
	windowsupdate.com update.microsoft.com delivery.mp.microsoft.com microsoftonline.com live.com
	gvt1.com dl.google.com play.google.com play.googleapis.com update.googleapis.com accounts.google.com
	android.clients.google.com android.apis.google.com clients2.google.com clients4.google.com mtalk.google.com
	mozilla.org mozilla.net mozilla.com firefox.com debian.org ubuntu.com canonical.com snapcraft.io fedoraproject.org
	archlinux.org alpinelinux.org docker.io docker.com proxmox.com letsencrypt.org

	signal.org whatsapp.com whatsapp.net threema.ch dropbox.com dropboxapi.com
	bitwarden.com bitwarden.eu 1password.com 1password.eu lastpass.com dashlane.com keepersecurity.com proton.me
`)

// festeWoerter fangen die vielen kleinen Institute, die keine Liste nennt.
var festeWoerter = []string{
	"bank", "sparkasse", "spk-", "sparda", "psd-", "raiffeisen", "bausparkasse", "payment", "3dsecure",
	"klinik", "krankenhaus", "hospital", "apotheke", "arzt", "aerzte", "praxis", "krankenkasse", "bkk", "ikk-", "aok-",
	"versicherung", "patient", "therapie", "finanzamt", "landkreis", "rathaus",
}

func festeAusnahme(host string) bool {
	return unter(festeAusnahmen, host) || slices.ContainsFunc(festeWoerter, func(w string) bool { return strings.Contains(host, w) })
}

// oeffnet entscheidet, ob HTTPS geöffnet wird. Im Zweifel nicht.
func (d *Dienst) oeffnet(ip netip.Addr, host, port string) bool {
	e := d.e.Load()
	// Port 80 über CONNECT ist unverschlüsseltes WebSocket. Bei einer nackten
	// Adresse ist unklar, welche Domain dahintersteckt.
	if !e.An || !e.HTTPS || port == "80" || istIP(host) || !strings.Contains(host, ".") {
		return false
	}
	id := ip.String()
	if d.Geraet != nil {
		id = d.Geraet(ip)
	}
	if id == "" || !slices.Contains(e.Geraete, id) {
		return false
	}
	if e.Auswahl != AuswahlAlle && !unter(e.Domains, host) {
		return false
	}
	return !festeAusnahme(host) && !unter(e.Ausnahmen, host) && (d.Ausnahme == nil || !d.Ausnahme(host)) && d.stelle.gueltig()
}
