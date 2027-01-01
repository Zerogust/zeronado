package waechter

import (
	"net/netip"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// Hauptdomain liefert den Teil, den jemand registriert hat: aus
// api.eu.beispiel.co.uk wird beispiel.co.uk. Bei Diensten, unter denen jeder
// Kunde einen eigenen Namen bekommt (etwa duckdns.org), zählt der Name des
// Kunden. Leer heißt: ein Name im Heimnetz oder gar keiner.
func Hauptdomain(name string) string {
	name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
	if _, err := netip.ParseAddr(name); err == nil || name == "" || unter(name, "arpa") || unter(name, "fritz.box") {
		return ""
	}
	if strings.Contains(name, `\`) {
		return name // Sonderzeichen im Namen, hier wäre jede Zerlegung geraten
	}
	s, amtlich := publicsuffix.PublicSuffix(name)
	if !amtlich && !strings.Contains(s, ".") {
		return "" // Diese Endung gibt es im Internet nicht, etwa .local oder .lan.
	}
	if s == name {
		if strings.Contains(name, ".") {
			return name
		}
		return ""
	}
	vorn := name[:len(name)-len(s)-1]
	vorn = vorn[strings.LastIndexByte(vorn, '.')+1:]
	if vorn == "" {
		return ""
	}
	return vorn + "." + s
}

func unter(name, domain string) bool {
	rest, ok := strings.CutSuffix(name, domain)
	return ok && (rest == "" || strings.HasSuffix(rest, "."))
}

// infrastruktur nutzt fast jedes Gerät, ohne dass es etwas über das Ziel sagt:
// Verteilnetze, Zeitserver und die Prüfung von Zertifikaten.
var infrastruktur = map[string]bool{}

func init() {
	for d := range strings.FieldsSeq(`
		akadns.net akamai.net akamaiedge.net akamaihd.net akamaized.net edgekey.net edgesuite.net
		azureedge.net azurefd.net trafficmanager.net b-cdn.net cdn77.org cloudfront.net fastly.net fastlylb.net llnwd.net
		ntp.org time.android.com time.apple.com time.cloudflare.com time.google.com time.nist.gov time.windows.com
		ptbtime1.ptb.de ptbtime2.ptb.de ptbtime3.ptb.de
		amazontrust.com digicert.com globalsign.com lencr.org letsencrypt.org pki.goog sectigo.com usertrust.com`) {
		infrastruktur[d] = true
	}
}

// Infrastruktur meldet, ob ein Name zu diesen allgemeinen Diensten gehört.
func Infrastruktur(name string) bool {
	for {
		if infrastruktur[name] {
			return true
		}
		_, rest, ok := strings.Cut(name, ".")
		if !ok {
			return false
		}
		name = rest
	}
}

const (
	langAb      = 40 // Zeichen vor der Hauptdomain
	langTeil    = 20 // Zeichen im längsten Teil davon
	zufallAb    = 8  // Kürzeres ist oft nur eine Abkürzung
	zufallPaare = 40 // Prozent
)

// langerName: Wer Daten in Anfragen versteckt, füllt die Teile des Namens. Die
// zweite Grenze lässt rückwärts geschriebene IPv6-Adressen aus.
func langerName(name, haupt string) bool {
	vorn := strings.TrimSuffix(name, haupt)
	if len(vorn) <= langAb {
		return false
	}
	for t := range strings.SplitSeq(vorn, ".") {
		if len(t) >= langTeil {
			return true
		}
	}
	return false
}

// paare sind die Buchstabenpaare, aus denen englische und deutsche Wörter
// überwiegend bestehen.
var paare = map[string]bool{}

func init() {
	for p := range strings.FieldsSeq(`
		th he in er an re on at en nd ti es or te of ed is it al ar st to nt ng se ha as ou io le ve co me de hi ri ro
		ic ne ea ra ce li ch ll be ma si om ur ca el ta la ns di fo ho pe ec pr no ct us ac ot il tr ly nc et ut ss so
		rs un lo wa ge ie wh ee wi em ad ol rt po we na ul ni ts mo ow pa im mi ai sh ir su id os iv ia am fi ci vi pl
		ig tu ev ld ry mp fe bl ab gh ty op wo sa ay ex ke fr oo av ag if ap gr od bo sp rd do uc bu ei ov by rm ep tt
		cl cr cu da ga gi qu ue ff ba ey va um pp ua up au ck br bi eb`) {
		paare[p] = true
	}
}

// zufaellig schätzt am ersten Teil der Hauptdomain, ob sich den jemand
// ausgedacht oder ein Programm gewürfelt hat. Einzelne Irrtümer sind normal,
// deshalb zählt erst eine ganze Reihe solcher Namen.
func zufaellig(haupt string) bool {
	t, _, _ := strings.Cut(haupt, ".")
	if len(t) < zufallAb || strings.HasPrefix(t, "xn--") {
		return false
	}
	n := 0
	for i := range len(t) - 1 {
		if paare[t[i:i+2]] || t[i] == '-' || t[i+1] == '-' {
			n++
		}
	}
	return n*100 < zufallPaare*(len(t)-1)
}
