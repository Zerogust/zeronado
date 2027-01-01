package meldungen

import (
	"maps"
	"net/netip"
	"slices"
	"strings"
	"time"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/meldungen/vorgaben"
	"dnsblocker/internal/regeln"
)

const (
	// In der ersten Zeit gilt jedes Gerät als schon vorhanden.
	lernzeit = 24 * time.Hour
	// So lange darf die MAC-Adresse eines neuen Geräts auf sich warten lassen.
	macWarten  = 2 * time.Minute
	pruefen    = 10 * time.Minute // so oft wird eine Kennung neu geprüft
	maxBekannt = 5000
	// Eine App fragt beim Start vieles auf einmal. Erst Anfragen in so vielen
	// verschiedenen Minuten einer Stunde sprechen für Absicht.
	umgehungAb = 3
)

// bekannt ist ein Gerät, von MAC-Adresse, Kennung oder IP-Adresse aus. Bei
// einer IP-Adresse steht dabei, zu welcher MAC-Adresse sie gehörte.
type bekannt struct {
	Zuletzt time.Time `json:"zuletzt"`
	MAC     string    `json:"mac,omitempty"`
}

type umgehung struct {
	seit    time.Time
	minute  int64
	minuten int
}

// dohAnbieter beantworten DNS-Anfragen über HTTPS am eigenen Server vorbei.
var dohAnbieter = []string{
	"dns.google", "cloudflare-dns.com", "one.one.one.one", "quad9.net", "adguard-dns.com", "opendns.com", "nextdns.io",
	"cleanbrowsing.org", "controld.com", "dns.mullvad.net", "dns0.eu", "dns.sb", "joindns4.eu", "dnsforge.de", "digitalcourage.de",
}

// vonAllein fragen Geräte ohne Zutun, das ist kein Umgehungsversuch.
var vonAllein = []string{"mask.icloud.com", "mask-h2.icloud.com", "mask-api.icloud.com", "mask-canary.icloud.com", "doh.dns.apple.com", "use-application-dns.net"}

func unter(name string, l []string) bool {
	return slices.ContainsFunc(l, func(d string) bool {
		rest, ok := strings.CutSuffix(name, d)
		return ok && (rest == "" || strings.HasSuffix(rest, "."))
	})
}

// Kenne trägt vorhandene Geräte ein: Kennungen, IP- oder MAC-Adressen.
func (d *Dienst) Kenne(schluessel ...string) {
	jetzt := d.Jetzt()
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, k := range schluessel {
		if _, da := d.s.Bekannt[k]; !da && k != "" {
			d.merke(k, "", jetzt)
		}
	}
}

// Nimm wertet einen Protokolleintrag aus.
func (d *Dienst) Nimm(e dnsdienst.Eintrag) {
	if e.ID == "" || !e.IP.IsValid() || e.IP.IsLoopback() {
		return
	}
	d.pruefeGeraet(e)
	if e.Weg != dnsdienst.WegBlockiert {
		d.zaehleNutzung(e)
		return
	}
	switch e.Code {
	case regeln.CodeUhrzeit: // steht im Plan, das ist keine Meldung wert
	case regeln.CodeZeit, regeln.CodeKontingent:
		d.pruefeZeit(e)
	case regeln.CodeRegel, regeln.CodeListe, regeln.CodeUmweg, regeln.CodeNurErlaubt:
		if (einstellungen.ZumUmgehen(e.Kategorie) || unter(e.Domain, dohAnbieter)) && !unter(e.Domain, vonAllein) {
			d.pruefeUmgehung(e)
		}
	}
}

func (d *Dienst) pruefeGeraet(e dnsdienst.Eintrag) {
	d.mu.Lock()
	t, da := d.gesehen[e.ID]
	d.mu.Unlock()
	if da && e.Zeit.Sub(t) < pruefen {
		return
	}
	mac, name := "", ""
	if d.Kennung != nil {
		mac, name = d.Kennung(e.IP) // ohne Sperre, das ist fremder Code
	}
	if !d.istNeu(e, mac) {
		return
	}
	ip := e.IP.String()
	x := Ereignis{Art: vorgaben.NeuesGeraet, Titel: "Neues Gerät im Netz", Text: "Das Gerät " + ip + " fragt zum ersten Mal.", Zeit: e.Zeit, Geraet: e.ID, Name: ip}
	if name != "" {
		x.Name, x.Text = name, "„"+name+"“ ("+ip+") fragt zum ersten Mal."
	}
	d.Melde(x)
}

// istNeu merkt sich das Gerät und meldet, ob es unbekannt war.
func (d *Dienst) istNeu(e dnsdienst.Eintrag, mac string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.gesehen) > maxBekannt {
		clear(d.gesehen)
		clear(d.wartet)
	}
	_, err := netip.ParseAddr(e.ID)
	benannt := err != nil // hat schon jemand von Hand angelegt
	alt, da := d.s.Bekannt[e.ID]
	neu := !benannt && !da
	if mac != "" {
		_, macDa := d.s.Bekannt[mac]
		// Dieselbe Adresse kann inzwischen einem anderen Gerät gehören.
		neu = !benannt && !macDa && !(da && alt.MAC == "")
	} else if neu {
		if !e.IP.Is4() {
			return false // IPv6-Adressen wechseln ständig, ohne MAC sagt das nichts
		}
		if t, da := d.wartet[e.ID]; !da {
			d.wartet[e.ID] = e.Zeit
			return false
		} else if e.Zeit.Sub(t) < macWarten {
			return false
		}
	}
	delete(d.wartet, e.ID)
	d.gesehen[e.ID] = e.Zeit
	if mac != "" {
		d.merke(mac, "", e.Zeit)
	} else {
		mac = alt.MAC
	}
	if benannt || e.IP.Is4() {
		d.merke(e.ID, mac, e.Zeit)
	}
	return neu && !d.s.Anfang.IsZero() && e.Zeit.Sub(d.s.Anfang) >= lernzeit
}

// merke hält ein Gerät fest. Das Datum genügt auf den Tag genau, sonst würde
// ständig geschrieben. mu ist gehalten.
func (d *Dienst) merke(k, mac string, zeit time.Time) {
	alt, da := d.s.Bekannt[k]
	if da && alt.MAC == mac && zeit.Sub(alt.Zuletzt) < 24*time.Hour {
		return
	}
	if !da && len(d.s.Bekannt) >= maxBekannt {
		aeltestes, t := "", zeit
		for x, b := range d.s.Bekannt {
			if b.Zuletzt.Before(t) {
				aeltestes, t = x, b.Zuletzt
			}
		}
		delete(d.s.Bekannt, aeltestes)
	}
	d.s.Bekannt[k], d.dreckig = bekannt{zeit, mac}, true
}

// pruefeZeit meldet je Gerät und Konto höchstens einmal am Tag. Der Eintrag
// sagt nur, dass ein Konto gesperrt hat, welches, wissen die Regeln.
func (d *Dienst) pruefeZeit(e dnsdienst.Eintrag) {
	if d.Regeln == nil {
		return
	}
	m := e.Zeit.Unix() / 60
	d.mu.Lock()
	schon := d.gesperrt[e.ID] == m
	if len(d.gesperrt) > maxBekannt {
		clear(d.gesperrt)
	}
	d.gesperrt[e.ID] = m
	d.mu.Unlock()
	if schon {
		return // gesperrte Geräte fragen oft vielfach nach
	}
	z := d.Regeln()
	for _, a := range z.Anrechnen(z.WerVon(e.ID, e.IP), e.Kategorie, e.Dienst) {
		k, da := z.Kontostand(a.Konto, a.Schluessel, e.Zeit)
		// Ein ganz gesperrter Tag oder ein schon früher verbrauchtes Kontingent
		// ist nichts Neues.
		if !da || k.Code != e.Code || k.Genutzt == 0 || k.Code == regeln.CodeZeit && k.Erlaubt == 0 {
			continue
		}
		if !d.heuteNeu(a.Konto+"|"+a.Schluessel, e.Zeit.Format(time.DateOnly)) {
			continue
		}
		x := Ereignis{Art: vorgaben.Zeit, Zeit: e.Zeit, Geraet: e.ID, Name: e.Wer}
		wer := e.Wer
		if k.Konto.Gemeinsam {
			wer = "alle zusammen"
		}
		x.Text = "„" + k.Konto.Name + "“ ist für " + wer + " heute aufgebraucht."
		if k.Code == regeln.CodeKontingent {
			x.Text = "Das Kontingent von „" + k.Konto.Name + "“ ist für " + wer + " aufgebraucht."
		}
		d.Melde(x)
	}
}

// heuteNeu verträgt um Mitternacht auch späte Einträge des Vortags.
func (d *Dienst) heuteNeu(k, tag string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	heute, _ := time.Parse(time.DateOnly, tag) // tag ist selbst so geschrieben
	gestern, morgen := heute.AddDate(0, 0, -1).Format(time.DateOnly), heute.AddDate(0, 0, 1).Format(time.DateOnly)
	if t := d.s.Zeiten[k]; t == tag || t == morgen {
		return false
	}
	maps.DeleteFunc(d.s.Zeiten, func(_, t string) bool { return t < gestern || t > morgen })
	d.s.Zeiten[k], d.dreckig = tag, true
	return true
}
func (d *Dienst) pruefeUmgehung(e dnsdienst.Eintrag) {
	m := e.Zeit.Unix() / 60
	d.mu.Lock()
	u, da := d.umgeht[e.ID]
	if da && u.minute == m {
		d.mu.Unlock()
		return
	}
	if !da || e.Zeit.Sub(u.seit) > time.Hour {
		if len(d.umgeht) > maxBekannt {
			clear(d.umgeht)
		}
		u = umgehung{seit: e.Zeit}
	}
	u.minute = m
	u.minuten++
	d.umgeht[e.ID] = u
	if u.minuten >= umgehungAb {
		delete(d.umgeht, e.ID)
	}
	d.mu.Unlock()
	if u.minuten < umgehungAb {
		return
	}
	x := Ereignis{Art: vorgaben.Umgehung, Text: e.Wer + " fragt wiederholt nach gesperrten VPN- oder DNS-Anbietern, mit denen sich der Schutz umgehen lässt.", Zeit: e.Zeit, Geraet: e.ID, Name: e.Wer}
	if d.Protokolliert == nil || d.Protokolliert(e.ID) {
		x.Domain = e.Domain
	}
	d.Melde(x)
}
