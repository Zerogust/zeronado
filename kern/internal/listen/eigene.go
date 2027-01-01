package listen

import "dnsblocker/internal/einstellungen"

// Dienste, die weder AdGuard noch v2fly führen, vor allem aus dem deutschen
// Sprachraum. Jede Domain wurde am 31.12.2026 einzeln aufgerufen und führt zum
// genannten Betreiber. Gemeinsam genutzte Verteilnetze wie akamaized.net fehlen
// mit Absicht, sonst träfe eine Sperre auch fremde Seiten.
var eigeneDienste = []struct {
	name, kategorie string
	domains         []string
}{
	{"WOW", "Streaming", []string{"wowtv.de", "skyticket.de"}},
	{"Sky", "Streaming", []string{"sky.de", "sky.at", "sky.ch", "nowtv.com"}},
	{"RTL+", "Streaming", []string{"plus.rtl.de", "rtlplus.com", "rtlplus.de", "tvnow.de"}},
	{"Joyn", "Streaming", []string{"joyn.de", "joyn.at", "joyn.ch"}},
	{"ARD", "Streaming", []string{"ardmediathek.de", "ard.de", "daserste.de", "ardaudiothek.de", "ardsounds.de"}},
	{"ZDF", "Streaming", []string{"zdf.de"}},
	{"Arte", "Streaming", []string{"arte.tv"}},
	{"3sat", "Streaming", []string{"3sat.de"}},
	{"KiKA", "Streaming", []string{"kika.de"}},
	{"Toggo", "Streaming", []string{"toggo.de"}},
	{"MagentaTV", "Streaming", []string{"magentatv.de", "magenta.tv", "magentasport.de"}},
	{"waipu.tv", "Streaming", []string{"waipu.tv", "waipu.de"}},
	{"Zattoo", "Streaming", []string{"zattoo.com", "zahs.tv"}},
	{"SRF", "Streaming", []string{"srf.ch", "playsuisse.ch"}},
	{"Eurosport", "Streaming", []string{"eurosport.de", "eurosport.com"}},
	{"Tonies", "Streaming", []string{"tonies.com", "tonies.de"}},

	{"Tagesschau", "Nachrichten", []string{"tagesschau.de"}},
	{"ZDFheute", "Nachrichten", []string{"zdfheute.de"}},
	{"ORF", "Nachrichten", []string{"orf.at"}},
	{"Kicker", "Nachrichten", []string{"kicker.de"}},

	{"Anton", "Lernen", []string{"anton.app"}},
	{"Antolin und Westermann", "Lernen", []string{"westermann.de"}},
	{"IServ", "Lernen", []string{"iserv.eu", "iserv.de"}},
	{"itslearning", "Lernen", []string{"itslearning.com"}},
	{"Moodle", "Lernen", []string{"moodle.org"}},
	{"Schulmanager", "Lernen", []string{"schulmanager-online.de"}},
	{"Sdui", "Lernen", []string{"sdui.app", "sdui.de"}},
	{"WebUntis", "Lernen", []string{"webuntis.com", "untis.at", "untis.com"}},
	{"bettermarks", "Lernen", []string{"bettermarks.com"}},
	{"GeoGebra", "Lernen", []string{"geogebra.org"}},
	{"Kahoot", "Lernen", []string{"kahoot.it", "kahoot.com"}},
	{"Quizlet", "Lernen", []string{"quizlet.com"}},
	{"simpleclub", "Lernen", []string{"simpleclub.com"}},
	{"sofatutor", "Lernen", []string{"sofatutor.com"}},
	{"Babbel", "Lernen", []string{"babbel.com"}},

	{"Sparkasse", "Banken und Bezahlen", []string{"sparkasse.de"}},
	{"Volksbanken", "Banken und Bezahlen", []string{"vr.de"}},
	{"comdirect", "Banken und Bezahlen", []string{"comdirect.de"}},
	{"Commerzbank", "Banken und Bezahlen", []string{"commerzbank.de"}},
	{"Deutsche Bank", "Banken und Bezahlen", []string{"deutsche-bank.de"}},
	{"Postbank", "Banken und Bezahlen", []string{"postbank.de"}},
	{"DKB", "Banken und Bezahlen", []string{"dkb.de"}},
	{"N26", "Banken und Bezahlen", []string{"n26.com"}},
	{"Trade Republic", "Banken und Bezahlen", []string{"traderepublic.com"}},
	{"Klarna", "Banken und Bezahlen", []string{"klarna.com"}},
	{"Wero", "Banken und Bezahlen", []string{"wero-wallet.eu"}},

	{"FRITZ!Box", "Smart Home", []string{"avm.de", "fritz.com", "myfritz.net"}},
	{"Philips Hue", "Smart Home", []string{"meethue.com", "philips-hue.com"}},
	{"Tuya", "Smart Home", []string{"tuya.com", "tuyaeu.com"}},
	{"tado", "Smart Home", []string{"tado.com"}},
	{"Homematic", "Smart Home", []string{"homematic.com", "homematic-ip.com"}},
	{"Shelly", "Smart Home", []string{"shelly.cloud", "shelly.com"}},
	{"Sonos", "Smart Home", []string{"sonos.com"}},
	{"Ring", "Smart Home", []string{"ring.com"}},
	{"Netatmo", "Smart Home", []string{"netatmo.com", "netatmo.net"}},
	{"Nest", "Smart Home", []string{"nest.com"}},
	{"SwitchBot", "Smart Home", []string{"switch-bot.com"}},
	{"Bosch Smart Home", "Smart Home", []string{"bosch-smarthome.com"}},
	{"Home Connect", "Smart Home", []string{"home-connect.com"}},
	{"Miele", "Smart Home", []string{"miele.com"}},
	{"Roborock", "Smart Home", []string{"roborock.com"}},
	{"Ecovacs", "Smart Home", []string{"ecovacs.com"}},
	{"iRobot", "Smart Home", []string{"irobot.com"}},
	{"Home Assistant", "Smart Home", []string{"home-assistant.io", "nabucasa.com"}},
	{"eWeLink", "Smart Home", []string{"ewelink.cc", "coolkit.cc"}},
	{"Aqara", "Smart Home", []string{"aqara.com"}},
	{"Reolink", "Smart Home", []string{"reolink.com"}},
	{"Eufy", "Smart Home", []string{"eufylife.com"}},
	{"TP-Link", "Smart Home", []string{"tp-link.com", "tplinkcloud.com"}},
	{"SmartThings", "Smart Home", []string{"smartthings.com"}},

	{"Otto", "Einkaufen", []string{"otto.de"}},
	{"Zalando", "Einkaufen", []string{"zalando.de", "zalando.com"}},
	{"Kleinanzeigen", "Einkaufen", []string{"kleinanzeigen.de"}},
	{"MediaMarkt und Saturn", "Einkaufen", []string{"mediamarkt.de", "saturn.de"}},
	{"idealo", "Einkaufen", []string{"idealo.de"}},
	{"Lidl", "Einkaufen", []string{"lidl.de"}},
	{"Aldi", "Einkaufen", []string{"aldi-sued.de"}},
	{"REWE", "Einkaufen", []string{"rewe.de"}},
	{"dm", "Einkaufen", []string{"dm.de"}},
	{"IKEA", "Einkaufen", []string{"ikea.com"}},
	{"Etsy", "Einkaufen", []string{"etsy.com"}},
	{"Vinted", "Einkaufen", []string{"vinted.de", "vinted.com"}},
	{"Thomann", "Einkaufen", []string{"thomann.de"}},
	{"Lieferando", "Einkaufen", []string{"lieferando.de"}},
}

// umgehungsDienste führen am Blocker vorbei und lassen sich einzeln sperren.
// Alle Domains stehen in HaGeZis Umgehungsliste oder bei v2fly, Stand
// 31.12.2026. Sie wurden nur dort nachgeschlagen und nicht aufgerufen.
var umgehungsDienste = []struct {
	name, kategorie string
	domains         []string
}{
	{"NordVPN", einstellungen.KatVPN, []string{"nordvpn.com", "nordcdn.com", "nord-apps.com", "nord-help.com", "nord-help.net", "nord-for-apps.com"}},
	{"ExpressVPN", einstellungen.KatVPN, []string{"expressvpn.com", "expressvpn.net", "expressvpn.org", "expressapisv2.net"}},
	{"Surfshark", einstellungen.KatVPN, []string{"surfshark.com", "surfshark.net", "surfshark.app", "surfshark.io"}},
	{"Proton VPN", einstellungen.KatVPN, []string{"protonvpn.com", "protonvpn.net", "protonvpn.ch"}},
	{"CyberGhost", einstellungen.KatVPN, []string{"cyberghostvpn.com"}},
	{"Mullvad", einstellungen.KatVPN, []string{"mullvad.net"}},
	{"Private Internet Access", einstellungen.KatVPN, []string{"privateinternetaccess.com"}},
	{"TunnelBear", einstellungen.KatVPN, []string{"tunnelbear.com"}},
	{"Windscribe", einstellungen.KatVPN, []string{"windscribe.com", "windscribe.net"}},
	{"hide.me", einstellungen.KatVPN, []string{"hide.me"}},
	{"HideMyAss", einstellungen.KatVPN, []string{"hidemyass.com"}},
	{"Hotspot Shield", einstellungen.KatVPN, []string{"hotspotshield.com"}},
	{"IPVanish", einstellungen.KatVPN, []string{"ipvanish.com"}},
	{"VyprVPN", einstellungen.KatVPN, []string{"vyprvpn.com"}},
	{"PureVPN", einstellungen.KatVPN, []string{"purevpn.com", "purevpn.de", "purevpn.fr"}},
	{"AdGuard VPN", einstellungen.KatVPN, []string{"adguard-vpn.com"}},
	{"Opera VPN", einstellungen.KatVPN, []string{"sec-tunnel.com"}},
	{"Mozilla VPN", einstellungen.KatVPN, []string{"vpn.mozilla.org"}},
	{"ZenMate", einstellungen.KatVPN, []string{"zenmate.com"}},
	{"Urban VPN", einstellungen.KatVPN, []string{"urban-vpn.com"}},
	{"Hola", einstellungen.KatVPN, []string{"hola.org"}},
	{"Betternet", einstellungen.KatVPN, []string{"betternet.co"}},
	{"Turbo VPN", einstellungen.KatVPN, []string{"turbovpn.com", "turbovpn.co"}},
	{"Browsec", einstellungen.KatVPN, []string{"browsec.com"}},
	{"VeePN", einstellungen.KatVPN, []string{"veepn.com"}},
	{"PrivadoVPN", einstellungen.KatVPN, []string{"privadovpn.com"}},
	{"StrongVPN", einstellungen.KatVPN, []string{"strongvpn.com"}},
	{"TorGuard", einstellungen.KatVPN, []string{"torguard.net", "torguard.com", "torguard.org"}},
	{"AirVPN", einstellungen.KatVPN, []string{"airvpn.org"}},
	{"IVPN", einstellungen.KatVPN, []string{"ivpn.net"}},
	{"OVPN", einstellungen.KatVPN, []string{"ovpn.com"}},
	{"Speedify", einstellungen.KatVPN, []string{"speedify.com", "speedifynetworks.com"}},
	{"Cloudflare WARP", einstellungen.KatVPN, []string{"cloudflareclient.com"}},
	{"Tailscale", einstellungen.KatVPN, []string{"tailscale.com", "tailscale.io", "ts.net"}},
	{"ZeroTier", einstellungen.KatVPN, []string{"zerotier.com"}},
	{"VPN Gate", einstellungen.KatVPN, []string{"vpngate.net", "vpngate.jp", "opengw.net"}},

	{"Tor", einstellungen.KatProxy, []string{"torproject.org", "torproject.net", "torproject.com"}},
	{"Psiphon", einstellungen.KatProxy, []string{"psiphon.ca", "psiphon3.com"}},
	{"Lantern", einstellungen.KatProxy, []string{"lantern.io", "getlantern.org"}},
	{"Outline", einstellungen.KatProxy, []string{"getoutline.org"}},
	{"Ultrasurf", einstellungen.KatProxy, []string{"ultrasurf.us", "ultrasurfing.com"}},
	{"I2P", einstellungen.KatProxy, []string{"geti2p.net"}},
	{"CroxyProxy", einstellungen.KatProxy, []string{"croxyproxy.com", "croxyproxy.net", "croxyproxy.rocks"}},
	{"ProxySite", einstellungen.KatProxy, []string{"proxysite.com"}},
	{"KProxy", einstellungen.KatProxy, []string{"kproxy.com"}},
	{"Hidester", einstellungen.KatProxy, []string{"hidester.com"}},
	{"4everproxy", einstellungen.KatProxy, []string{"4everproxy.com"}},
	{"BlockAway", einstellungen.KatProxy, []string{"blockaway.net"}},
	{"ngrok", einstellungen.KatProxy, []string{"ngrok.com", "ngrok.io", "ngrok.app", "ngrok.dev", "ngrok.pro", "ngrok.pizza", "ngrok-agent.com", "ngrok-free.app", "ngrok-free.dev", "ngrok-free.pizza"}},
	{"Pinggy", einstellungen.KatProxy, []string{"pinggy.io", "pinggy.link"}},

	{"Google DNS", einstellungen.KatFremde, []string{"dns.google", "dns.google.com"}},
	{"Cloudflare DNS", einstellungen.KatFremde, []string{"cloudflare-dns.com", "one.one.one.one", "dns.cloudflare.com", "cloudflare-gateway.com"}},
	{"Quad9", einstellungen.KatFremde, []string{"dns.quad9.net", "dns9.quad9.net", "dns10.quad9.net", "dns11.quad9.net", "dns12.quad9.net", "dns13.quad9.net", "dns-nosec.quad9.net"}},
	{"AdGuard DNS", einstellungen.KatFremde, []string{"adguard-dns.com", "dns.adguard.com", "dns-family.adguard.com", "dns-unfiltered.adguard.com"}},
	{"NextDNS", einstellungen.KatFremde, []string{"nextdns.io"}},
	{"OpenDNS", einstellungen.KatFremde, []string{"opendns.com", "dns.umbrella.com", "doh.umbrella.com"}},
	{"Mullvad DNS", einstellungen.KatFremde, []string{"dns.mullvad.net", "doh.mullvad.net"}},
	{"Control D", einstellungen.KatFremde, []string{"dns.controld.com", "doh.controld.com", "freedns.controld.com"}},
	{"CleanBrowsing", einstellungen.KatFremde, []string{"cleanbrowsing.org"}},
	{"DNS4EU", einstellungen.KatFremde, []string{"joindns4.eu"}},
	{"dns0.eu", einstellungen.KatFremde, []string{"dns0.eu"}},
	{"DNS.SB", einstellungen.KatFremde, []string{"dns.sb", "doh.sb"}},
	{"dnsforge", einstellungen.KatFremde, []string{"dnsforge.de"}},
	{"Freifunk München DNS", einstellungen.KatFremde, []string{"doh.ffmuc.net"}},
	{"Digitale Gesellschaft DNS", einstellungen.KatFremde, []string{"dns.digitale-gesellschaft.ch", "dns1.digitale-gesellschaft.ch", "dns2.digitale-gesellschaft.ch"}},
	{"LibreDNS", einstellungen.KatFremde, []string{"doh.libredns.gr", "dot.libredns.gr"}},
	{"Applied Privacy DNS", einstellungen.KatFremde, []string{"applied-privacy.net"}},
	{"RethinkDNS", einstellungen.KatFremde, []string{"rethinkdns.com"}},
	{"Yandex DNS", einstellungen.KatFremde, []string{"dns.yandex.ru", "dot.dns.yandex.net"}},
	{"AliDNS", einstellungen.KatFremde, []string{"alidns.com"}},
	{"Apple DNS", einstellungen.KatFremde, []string{"doh.dns.apple.com"}},
}

// werbeDienste sind Anbieter von Werbung und Nutzungsmessung, auch in Apps, und
// lassen sich einzeln sperren. Alle Domains stehen in HaGeZi Normal, im Filter
// von AdGuard oder bei v2fly, Stand 31.12.2026. Sie wurden nur dort
// nachgeschlagen und nicht aufgerufen. Der Tag Manager lädt auch Teile von
// Seiten nach, die mit Werbung nichts zu tun haben, und steht deshalb woanders.
var werbeDienste = []struct {
	name, kategorie string
	domains         []string
}{
	{"Google Werbung", einstellungen.KatWerbung, []string{"doubleclick.net", "googlesyndication.com", "googleadservices.com", "admob.com", "adservice.google.com"}},
	{"Google Analytics", einstellungen.KatWerbung, []string{"google-analytics.com", "app-measurement.com"}},
	{"Amazon Werbung", einstellungen.KatWerbung, []string{"amazon-adsystem.com"}},
	{"Facebook Werbung", einstellungen.KatWerbung, []string{"an.facebook.com"}},
	{"TikTok Werbung", einstellungen.KatWerbung, []string{"ads.tiktok.com", "analytics.tiktok.com"}},
	{"Microsoft Werbung", einstellungen.KatWerbung, []string{"bat.bing.com"}},
	{"Microsoft Clarity", einstellungen.KatWerbung, []string{"clarity.ms"}},
	{"LinkedIn Werbung", einstellungen.KatWerbung, []string{"ads.linkedin.com"}},
	{"Pinterest Werbung", einstellungen.KatWerbung, []string{"ads.pinterest.com"}},
	{"Snapchat Werbung", einstellungen.KatWerbung, []string{"tr.snapchat.com"}},

	{"Unity Ads", einstellungen.KatWerbung, []string{"unityads.unity3d.com"}},
	{"AppLovin", einstellungen.KatWerbung, []string{"applovin.com", "applvn.com"}},
	{"ironSource", einstellungen.KatWerbung, []string{"ironsrc.com", "supersonicads.com"}},
	{"Vungle und Liftoff", einstellungen.KatWerbung, []string{"vungle.com", "liftoff.io"}},
	{"Chartboost", einstellungen.KatWerbung, []string{"chartboost.com"}},
	{"Mintegral", einstellungen.KatWerbung, []string{"mintegral.com", "mtgglobals.com"}},
	{"Pangle", einstellungen.KatWerbung, []string{"pangle.io", "pangleglobal.com"}},
	{"Digital Turbine", einstellungen.KatWerbung, []string{"fyber.com", "inner-active.mobi"}},
	{"Tapjoy", einstellungen.KatWerbung, []string{"tapjoy.com"}},
	{"AdColony", einstellungen.KatWerbung, []string{"adcolony.com"}},
	{"Moloco", einstellungen.KatWerbung, []string{"moloco.com"}},
	{"Start.io", einstellungen.KatWerbung, []string{"start.io", "startappservice.com"}},
	{"Smaato", einstellungen.KatWerbung, []string{"smaato.net"}},
	{"MoPub", einstellungen.KatWerbung, []string{"mopub.com"}},

	{"Criteo", einstellungen.KatWerbung, []string{"criteo.com", "criteo.net"}},
	{"Taboola", einstellungen.KatWerbung, []string{"taboola.com"}},
	{"Outbrain", einstellungen.KatWerbung, []string{"outbrain.com"}},
	{"Xandr", einstellungen.KatWerbung, []string{"adnxs.com"}},
	{"PubMatic", einstellungen.KatWerbung, []string{"pubmatic.com"}},
	{"OpenX", einstellungen.KatWerbung, []string{"openx.net"}},
	{"Index Exchange", einstellungen.KatWerbung, []string{"casalemedia.com"}},
	{"The Trade Desk", einstellungen.KatWerbung, []string{"adsrvr.org"}},
	{"Smart AdServer", einstellungen.KatWerbung, []string{"smartadserver.com"}},
	{"Teads", einstellungen.KatWerbung, []string{"teads.tv"}},
	{"Adform", einstellungen.KatWerbung, []string{"adform.net"}},
	{"Yieldlab", einstellungen.KatWerbung, []string{"yieldlab.net"}},
	{"ADSPIRIT", einstellungen.KatWerbung, []string{"adspirit.de"}},
	{"PopAds", einstellungen.KatWerbung, []string{"popads.net"}},
	{"PropellerAds", einstellungen.KatWerbung, []string{"propellerads.com"}},
	{"ExoClick", einstellungen.KatWerbung, []string{"exoclick.com"}},
	{"Adsterra", einstellungen.KatWerbung, []string{"adsterra.com"}},

	{"INFOnline", einstellungen.KatWerbung, []string{"ioam.de", "iocnt.net"}},
	{"AppsFlyer", einstellungen.KatWerbung, []string{"appsflyer.com"}},
	{"Kochava", einstellungen.KatWerbung, []string{"kochava.com"}},
	{"Hotjar", einstellungen.KatWerbung, []string{"hotjar.com"}},
	{"Segment", einstellungen.KatWerbung, []string{"segment.io"}},
	{"New Relic", einstellungen.KatWerbung, []string{"nr-data.net"}},
	{"Quantcast", einstellungen.KatWerbung, []string{"quantserve.com"}},
	{"Chartbeat", einstellungen.KatWerbung, []string{"chartbeat.com"}},
	{"Matomo Cloud", einstellungen.KatWerbung, []string{"matomo.cloud"}},
	{"etracker", einstellungen.KatWerbung, []string{"etracker.com"}},

	{"Google Tag Manager", "Software", []string{"googletagmanager.com", "googletagservices.com"}},
}

// korrekturen gehen allen Katalogen vor. AdGuard führt Prime Video doppelt und
// zuerst unter Amazon, es zählte dadurch als Einkaufen. Easy Anti-Cheat steckt
// auch in Spielen anderer Anbieter und gehört deshalb zu keinem Dienst.
var korrekturen = []struct {
	name, kategorie string
	domains         []string
}{
	{"Amazon Streaming", "Streaming", []string{"primevideo.com", "amazonvideo.com", "aiv-cdn.net", "pv-cdn.net", "aiv-delivery.net", "atv-ps-eu.amazon.de", "prime-video.com", "amazonprimevideos.com", "amazonvideodirect.com", "amazonvideo.cc", "primevideo.cc", "primevideo.info", "primevideo.org", "primevideo.tv"}},
	{"Disney+", "Streaming", []string{"disneyplus.com", "dssott.com"}},
	{"Audible", "Streaming", []string{"audible.de", "audible.com"}},
	{"", "Spiele", []string{"easyanticheat.net", "easy.ac", "eac-cdn.com", "artstation.com", "artstationmedia.com", "sketchfab.com"}},
}

// verteilnetze liefern Inhalte für viele Anbieter aus. Ihre Hauptdomain sagt
// nichts über die App, eindeutige Unterdomains wie steamcdn-a.akamaihd.net schon.
var verteilnetze = map[string]bool{
	"akamai.net": true, "akamaiedge.net": true, "akamaihd.net": true, "akamaized.net": true, "edgekey.net": true, "edgesuite.net": true,
	"amazonaws.com": true, "amazonaws.cn": true, "amazonaws.com.cn": true, "cloudfront.net": true, "cloudfront.cn": true, "cloudfront-cn.net": true,
	"azureedge.net": true, "azurefd.net": true, "azurewebsites.net": true, "trafficmanager.net": true, "windows.net": true,
	"fastly.net": true, "fastlylb.net": true, "fastly-edge.com": true, "cloudflare.net": true, "workers.dev": true, "pages.dev": true,
	"googleapis.com": true, "gstatic.com": true, "googleusercontent.com": true,
	"b-cdn.net": true, "cdn77.org": true, "llnwd.net": true, "llnwi.net": true, "gcdn.co": true, "jsdelivr.net": true, "unpkg.com": true,
}

// umgruppiert verschiebt Dienste, die AdGuard anders einordnet. OnlyFans steht
// dort bei den sozialen Netzwerken, die Sperre für Pornografie ginge daran vorbei.
var umgruppiert = map[string]string{"OnlyFans": einstellungen.Pornografie}

// pornoDienste sind die bekanntesten Seiten, die wichtigste Domain zuerst. Alle
// Domains stehen bei v2fly (category-porn) oder in HaGeZis NSFW-Liste, Stand
// 31.12.2026. Sie wurden nur dort nachgeschlagen und nicht aufgerufen.
//
// Mit marke zählen auch Ausweichadressen dazu, die nur aus dem Namen und einer
// Zahl bestehen, etwa xhamster19.com. Fehlt sie, ist der Name dafür zu allgemein.
var pornoDienste = []struct {
	name, marke string
	domains     []string
}{
	{"Pornhub", "pornhub", []string{"pornhub.com", "pornhub.org", "pornhubpremium.com"}},
	{"xHamster", "xhamster", []string{"xhamster.com"}},
	{"XVideos", "xvideos", []string{"xvideos.com"}},
	{"XNXX", "xnxx", []string{"xnxx.com"}},
	{"YouPorn", "youporn", []string{"youporn.com"}},
	{"RedTube", "redtube", []string{"redtube.com", "redtube.com.br"}},
	{"Tube8", "tube8", []string{"tube8.com", "tube8.fr"}},
	{"Stripchat", "stripchat", []string{"stripchat.com"}},
	{"Chaturbate", "chaturbate", []string{"chaturbate.com"}},
	{"BongaCams", "bongacams", []string{"bongacams.com"}},
	{"LiveJasmin", "livejasmin", []string{"livejasmin.com"}},
	{"Cam4", "cam4", []string{"cam4.com"}},
	{"CamSoda", "camsoda", []string{"camsoda.com"}},
	{"SpankBang", "spankbang", []string{"spankbang.com"}},
	{"Eporner", "eporner", []string{"eporner.com"}},
	{"TNAFlix", "tnaflix", []string{"tnaflix.com"}},
	{"YouJizz", "youjizz", []string{"youjizz.com"}},
	{"DrTuber", "drtuber", []string{"drtuber.com"}},
	{"HQPorner", "hqporner", []string{"hqporner.com"}},
	{"PornTrex", "porntrex", []string{"porntrex.com"}},
	{"PornOne", "pornone", []string{"pornone.com"}},
	{"FapHouse", "faphouse", []string{"faphouse.com"}},
	{"Brazzers", "brazzers", []string{"brazzers.com", "brazzersnetwork.com"}},
	{"MissAV", "missav", []string{"missav.ws"}},
	{"nhentai", "nhentai", []string{"nhentai.net"}},
	{"MyDirtyHobby", "mydirtyhobby", []string{"mydirtyhobby.com", "mydirtyhobby.de"}},
	{"Fundorado", "fundorado", []string{"fundorado.com", "fundorado.de"}},
	{"Erome", "", []string{"erome.com"}},
	{"PornPics", "", []string{"pornpics.com", "pornpics.de"}},
	{"ImageFap", "", []string{"imagefap.com"}},
	{"ThisVid", "", []string{"thisvid.com"}},
	{"Beeg", "", []string{"beeg.com"}},
	{"Motherless", "", []string{"motherless.com"}},
	{"HClips", "", []string{"hclips.com"}},
	{"TXXX", "", []string{"txxx.com"}},
	{"E-Hentai", "", []string{"e-hentai.org", "exhentai.org"}},
	{"Hanime", "", []string{"hanime.tv"}},
	{"Rule34", "", []string{"rule34.xxx"}},
	{"Rule34Video", "", []string{"rule34video.com"}},
	{"Gelbooru", "", []string{"gelbooru.com"}},
	{"e621", "", []string{"e621.net"}},
	{"Literotica", "", []string{"literotica.com"}},
	{"Fansly", "", []string{"fansly.com"}},
	{"ManyVids", "", []string{"manyvids.com"}},
	{"Clips4Sale", "", []string{"clips4sale.com"}},
	{"Playboy", "", []string{"playboy.com", "playboy.de"}},
	{"ThePornDude", "", []string{"theporndude.com"}},
	{"FetLife", "", []string{"fetlife.com"}},
	{"JOYclub", "", []string{"joyclub.de", "joyclub.com"}},
	{"Big7", "", []string{"big7.com", "big7.de"}},
	{"Visit-X", "", []string{"visit-x.net"}},
	{"AmateurCommunity", "", []string{"amateurcommunity.com", "amateurcommunity.de"}},
	{"Poppen.de", "", []string{"poppen.de"}},
	{"Kaufmich", "", []string{"kaufmich.com", "kaufmich.de"}},
	{"Ladies.de", "", []string{"ladies.de"}},
}

// zusatz bestimmt, welche Listen von v2fly übernommen werden. Ohne dienst
// zählt nur die Kategorie. Die Reihenfolge entscheidet bei Überschneidungen.
var zusatz = []struct{ liste, dienst, kategorie string }{
	{"dazn", "DAZN", "Streaming"},
	{"sky", "Sky", "Streaming"},
	{"duolingo", "Duolingo", "Lernen"},
	{"khanacademy", "Khan Academy", "Lernen"},
	{"paypal", "PayPal", "Banken und Bezahlen"},
	{"teamviewer", "TeamViewer", "Fernwartung"},
	{"onedrive", "OneDrive", "Cloud-Speicher"},
	{"zoom", "Zoom", "Messenger"},
	{"slack", "Slack", "Messenger"},
	{"github", "GitHub", "Entwicklung"},
	{"bamtech", "Disney+", "Streaming"},
	{"threads", "Threads", "Social Media"},
	{"epicgames", "Epic Games", "Spiele"},
	{"supercell", "Supercell", "Spiele"},
	{"hoyoverse", "HoYoverse", "Spiele"},
	{"xbox", "Xbox Live", "Spiele"},
	{"booking", "Booking.com", "Einkaufen"},
	{"airbnb", "Airbnb", "Einkaufen"},
	{"category-ai-!cn", "", "KI"},
	{"xhamster", "xHamster", einstellungen.Pornografie},
	{"xvideos", "XVideos", einstellungen.Pornografie},
	{"xnxx", "XNXX", einstellungen.Pornografie},
	{"spankbang", "SpankBang", einstellungen.Pornografie},
	{"bongacams", "BongaCams", einstellungen.Pornografie},
	{"youjizz", "YouJizz", einstellungen.Pornografie},
	{"playboy", "Playboy", einstellungen.Pornografie},
	{"theporndude", "ThePornDude", einstellungen.Pornografie},
	{"clips4sale", "Clips4Sale", einstellungen.Pornografie},
	{"ehentai", "E-Hentai", einstellungen.Pornografie},
	{"missav", "MissAV", einstellungen.Pornografie},
	{"category-porn", "", einstellungen.Pornografie},
	{"category-cryptocurrency", "", "Kryptowährungen"},
	{"category-remote-control", "", "Fernwartung"},
	{"category-vpnservices", "", einstellungen.KatVPN},
	{"category-doh", "", einstellungen.KatFremde},
	{"category-proxy-tunnels", "", einstellungen.KatProxy},
	{"category-netdisk-!cn", "", "Cloud-Speicher"},
	{"category-social-media-!cn", "", "Social Media"},
	{"category-games-!cn", "", "Spiele"},
	{"category-communication", "", "Messenger"},
	{"category-tech-media", "", "Nachrichten"},
	{"category-media", "", "Nachrichten"},
	{"category-scholar-!cn", "", "Lernen"},
	{"category-finance", "", "Banken und Bezahlen"},
	{"category-ecommerce", "", "Einkaufen"},
	{"category-forums", "", "Foren"},
	{"category-dev", "", "Entwicklung"},
	{"category-ads-all", "", einstellungen.KatWerbung},
}
