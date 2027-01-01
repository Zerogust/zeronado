package listen

import (
	"os"
	"strings"
	"testing"

	"dnsblocker/internal/einstellungen"
)

func pruefeKatalog(t *testing.T, k *Kategorien, soll map[string]string) {
	t.Helper()
	for d, x := range soll {
		kat, dienst := k.Von(d)
		if ist := kat + "/" + dienst; ist != x {
			t.Errorf("%s: %s statt %s", d, ist, x)
		}
	}
}

func TestVorrangImKatalog(t *testing.T) {
	k, err := LiesKategorien(strings.NewReader(`{"blocked_services":[
		{"name":"Amazon","group":"shopping","rules":["||amazon.de^","||primevideo.com^","||aiv-cdn.net^","||cloudfront.net^","||audible.com^"]},
		{"name":"Amazon Streaming","group":"streaming","icon_svg":"<svg/>","rules":["||primevideo.com^","||video.a2z.com^"]},
		{"name":"Epic Games","group":"gaming","rules":["||epicgames.com^","||easyanticheat.net^"]},
		{"name":"Steam","group":"gaming","rules":["||steamcdn-a.akamaihd.net^"]},
		{"name":"Minecraft","group":"gaming","rules":["||minecraft.net^"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := k.LiesZusatz(strings.NewReader("lists:\n  - name: xbox\n    rules:\n      - \"domain:xbox\"\n      - \"domain:xbox.com\"\n      - \"domain:minecraft.net\"\n  - name: epicgames\n    rules:\n      - \"domain:fortnite.com\"\n      - \"domain:easy.ac\"\n  - name: bamtech\n    rules:\n      - \"domain:bamgrid.com\"\n  - name: category-dev\n    rules:\n      - \"domain:unpkg.com\"\n      - \"domain:fortnite.com\"\n")); err != nil {
		t.Fatal(err)
	}
	pruefeKatalog(t, k, map[string]string{
		"www.primevideo.com": "Streaming/Amazon Streaming", "x.aiv-cdn.net": "Streaming/Amazon Streaming", "video.a2z.com": "Streaming/Amazon Streaming",
		"atv-ps-eu.amazon.de": "Streaming/Amazon Streaming", "www.amazon.de": "Einkaufen/Amazon", "audible.com": "Streaming/Audible",
		"d1.cloudfront.net": "/", "x.akamaihd.net": "/", "unpkg.com": "/", "steamcdn-a.akamaihd.net": "Spiele/Steam",
		"easyanticheat.net": "Spiele/", "easy.ac": "Spiele/", "www.fortnite.com": "Spiele/Epic Games",
		"www.xbox.com": "Spiele/Xbox Live", "minecraft.net": "Spiele/Minecraft", "edge.bamgrid.com": "Streaming/Disney+", "vod.media.dssott.com": "Streaming/Disney+",
	})
	if k.Bild("Amazon Streaming") == nil {
		t.Error("Zeichen des Dienstes fehlt")
	}
	if _, err := LiesKategorien(strings.NewReader(`{"blocked_services":[]}`)); err == nil {
		t.Error("ein leerer Katalog wurde angenommen")
	}
}

// Jeder Anbieter zum Umgehen ist ein eigener Dienst.
func TestUmgehungEinzeln(t *testing.T) {
	k, err := LiesKategorien(strings.NewReader(`{"blocked_services":[{"name":"Proton","group":"privacy","rules":["||proton.me^","||protonvpn.com^"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := k.LiesZusatz(strings.NewReader("lists:\n  - name: category-doh\n    rules:\n      - \"domain:cloudflare-dns.com\"\n      - \"domain:dns.beispiel.example\"\n")); err != nil {
		t.Fatal(err)
	}
	pruefeKatalog(t, k, map[string]string{
		"account.protonvpn.com": "VPN und Privatsphäre/Proton VPN", "mail.proton.me": "VPN und Privatsphäre/Proton", "mullvad.net": "VPN und Privatsphäre/Mullvad",
		"dns.mullvad.net": "Fremdes DNS/Mullvad DNS", "chrome.cloudflare-dns.com": "Fremdes DNS/Cloudflare DNS", "dns.beispiel.example": "Fremdes DNS/",
		"www.torproject.org": "Proxy und Tor/Tor", "quad9.net": "/", "adguard.com": "/", "umbrella.com": "/", "mozilla.org": "/",
	})
	name, domain := map[string]bool{}, map[string]string{}
	for _, d := range umgehungsDienste {
		if name[d.name] || !einstellungen.ZumUmgehen(d.kategorie) {
			t.Error("doppelt oder falsche Kategorie:", d.name)
		}
		name[d.name] = true
		for _, x := range d.domains {
			if domain[x] != "" || einstellungen.Domain(x) != x {
				t.Errorf("%s bei %s und %s", x, domain[x], d.name)
			}
			domain[x] = d.name
		}
	}
}

// Werbeanbieter sind einzeln sperrbar und gehen dem Dienst vor, der sie zeigt.
func TestWerbungEinzeln(t *testing.T) {
	k, err := LiesKategorien(strings.NewReader(`{"blocked_services":[{"name":"YouTube","group":"streaming","rules":["||youtube.com^","||doubleclick.net^"]},{"name":"TikTok","group":"social_network","rules":["||tiktok.com^"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := k.LiesZusatz(strings.NewReader("lists:\n  - name: category-ads-all\n    rules:\n      - \"domain:werbung.example:@ads\"\n      - \"domain:googletagmanager.com:@ads\"\n      - \"domain:youtube.com:@ads\"\n")); err != nil {
		t.Fatal(err)
	}
	pruefeKatalog(t, k, map[string]string{
		"stats.g.doubleclick.net": "Werbung und Tracking/Google Werbung", "www.youtube.com": "Streaming/YouTube", "x.werbung.example": "Werbung und Tracking/",
		"analytics.tiktok.com": "Werbung und Tracking/TikTok Werbung", "www.tiktok.com": "Social Media/TikTok", "config.unityads.unity3d.com": "Werbung und Tracking/Unity Ads",
		"www.googletagmanager.com": "Software/Google Tag Manager", "unity3d.com": "/", "facebook.com": "/", "google.com": "/", "bing.com": "/",
	})
	name, domain := map[string]bool{}, map[string]string{}
	for _, d := range werbeDienste {
		if name[d.name] {
			t.Error("doppelt:", d.name)
		}
		name[d.name] = true
		for _, x := range d.domains {
			if domain[x] != "" || einstellungen.Domain(x) != x {
				t.Errorf("%s bei %s und %s", x, domain[x], d.name)
			}
			domain[x] = d.name
		}
	}
}

// Mit ECHT=<Ordner der geladenen Listen> gegen die echten Kataloge.
func TestEchterKatalog(t *testing.T) {
	o := os.Getenv("ECHT")
	if o == "" {
		t.Skip("ECHT ist nicht gesetzt")
	}
	f, err := os.Open(o + "/9b7991220f60418d9f1da39f.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	k, err := LiesKategorien(f)
	if err != nil {
		t.Fatal(err)
	}
	z, err := os.Open(o + "/3aa53e707d86727fa73bdf63.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if err := k.LiesZusatz(z); err != nil {
		t.Fatal(err)
	}
	pruefeKatalog(t, k, map[string]string{
		"www.primevideo.com": "Streaming/Amazon Streaming", "atv-ps-eu.amazon.com": "Streaming/Amazon Streaming", "x.pv-cdn.net": "Streaming/Amazon Streaming",
		"www.amazon.de": "Einkaufen/Amazon", "d123.cloudfront.net": "/", "xy.akamaized.net": "/", "x.cdn.cloudflare.net": "/",
		"fortnite.com": "Spiele/Epic Games", "ol.epicgames.com": "Spiele/Epic Games", "easy.ac": "Spiele/", "brawlstars.com": "Spiele/Supercell", "clashroyale.com": "Spiele/Supercell",
		"global.edge.bamgrid.com": "Streaming/Disney+", "vod.dssott.com": "Streaming/Disney+", "threads.net": "Social Media/Threads", "genshinimpact.com": "Spiele/HoYoverse",
		"xbox.com": "Spiele/Xbox Live", "minecraft.net": "Spiele/Minecraft", "mojang.com": "Spiele/Minecraft", "booking.com": "Einkaufen/Booking.com", "airbnb.de": "Einkaufen/Airbnb",
		"rr1.googlevideo.com": "Streaming/YouTube", "steamcdn-a.akamaihd.net": "Spiele/Steam", "disneyplus.com": "Streaming/Disney+", "audible.de": "Streaming/Audible",
	})
}
