package schutzcheck

import (
	"fmt"
	"math/bits"
	"net/netip"
	"slices"
	"time"
)

// Zustand eines Geräts.
type Zustand string

const (
	Geschuetzt Zustand = "geschuetzt"
	Vorbei     Zustand = "vermutlich_vorbei"
	Unbekannt  Zustand = "unbekannt"
)

// Urteil ist für die Anzeige. Dazu gehört immer Hinweis.
type Urteil struct {
	Zustand Zustand   `json:"zustand"`
	Satz    string    `json:"satz"`
	Rat     []string  `json:"rat"`
	Zeit    time.Time `json:"zeit,omitzero"` // des Tests oder der letzten Frage
	Test    bool      `json:"test"`          // beruht auf einem Test im Browser
}

const (
	ratBrowser = "Sieh in den Einstellungen des Browsers unter „Sicheres DNS“ oder „DNS über HTTPS“ nach und schalte es aus."
	ratRelay   = "Bei Apple-Geräten: Schalte „iCloud Privat-Relay“ und beim WLAN „Tracking der IP-Adresse beschränken“ aus."
	ratFest    = "Sieh in den Netzwerkeinstellungen des Geräts nach, ob ein DNS-Server fest eingetragen ist, zum Beispiel 8.8.8.8. Stelle ihn auf automatisch. Bei Android heißt das „Privates DNS“."
	ratIPv6    = "Verteilt der Router per IPv6 einen eigenen DNS-Server, umgeht das den Blocker. Trage dort auch für IPv6 den Blocker ein oder schalte die Verteilung ab."
	ratVPN     = "Ein eingeschaltetes VPN bringt meist seinen eigenen DNS-Server mit."
	ratRouter  = "Trage den Blocker im Router als DNS-Server für das Heimnetz ein, damit die Geräte ihn direkt fragen. Sonst greifen Regeln für einzelne Geräte nicht."
	ratTest    = "Öffne diese Seite auf dem Gerät selbst und starte dort den Test."
	ratApps    = "Einzelne Apps können trotzdem einen eigenen DNS-Dienst benutzen."
)

func ausTest(n int, abgerufen, ueberAnderes bool) Urteil {
	alle := []string{ratBrowser, ratRelay, ratFest, ratIPv6, ratVPN}
	switch {
	case n == namenJeTest && ueberAnderes:
		return Urteil{Zustand: Geschuetzt, Satz: "Die Testfragen kamen beim Blocker an, aber über ein anderes Gerät, wahrscheinlich den Router.", Rat: []string{ratRouter, ratApps}}
	case n == namenJeTest:
		return Urteil{Zustand: Geschuetzt, Satz: "Alle Testfragen dieses Browsers kamen beim Blocker an.", Rat: []string{ratApps}}
	case !abgerufen:
		return Urteil{Zustand: Unbekannt, Satz: "Der Browser konnte den Test nicht ausführen.", Rat: []string{"Lade die Seite neu und versuche es noch einmal, notfalls mit einem anderen Browser."}}
	case n > 0:
		return Urteil{Zustand: Vorbei, Satz: fmt.Sprintf("Nur %d von %d Testfragen kamen beim Blocker an, das Gerät fragt vermutlich noch einen zweiten DNS-Server.", n, namenJeTest), Rat: append([]string{ratFest, ratIPv6}, ratBrowser, ratRelay, ratVPN)}
	}
	return Urteil{Zustand: Vorbei, Satz: "Keine der Testfragen kam beim Blocker an, dieser Browser fragt vermutlich woanders.", Rat: alle}
}

// Geraet beschreibt, worüber ein Urteil gewünscht ist.
type Geraet struct {
	Kennung string // wie im Protokoll
	Art     string // Symbolname der Oberfläche oder leer
	IPs     []netip.Addr
	MACs    []string
}

// surft: Diese Geräte fragen ständig etwas, sobald sie wach sind. Ein Drucker
// darf dagegen tagelang schweigen.
func surft(art string) bool {
	return slices.Contains([]string{"phone", "tablet", "laptop", "tv", "game"}, art)
}

// Urteile schätzt für jedes Gerät, ob es den Blocker benutzt. Im Zweifel lautet
// das Urteil unbekannt.
func (d *Dienst) Urteile(geraete []Geraet) []Urteil {
	jetzt := d.Jetzt()
	d.mu.Lock()
	gefragt := make(map[netip.Addr]frage, len(d.gefragt))
	for ip, f := range d.gefragt {
		gefragt[ip] = f
	}
	d.mu.Unlock()

	// Wem gehört, was gefragt hat? Die Rückrufe laufen ohne Sperre.
	jeMAC := map[string]time.Time{}
	zweifel := ""
	for ip, f := range gefragt {
		mac := d.MAC(ip)
		if mac != "" && f.zeit.After(jeMAC[mac]) {
			jeMAC[mac] = f.zeit
		}
		if jetzt.Sub(f.zeit) > frisch {
			continue
		}
		if d.Router(ip) {
			zweifel = "Der Router fragt den Blocker, möglicherweise auch im Auftrag dieses Geräts."
		} else if zweifel == "" && mac == "" && f.id == ip.String() && ip.Is6() {
			zweifel = "Es kommen Fragen von einer IPv6-Adresse, deren Gerät nicht feststeht. Das könnte dieses sein."
		}
	}
	macs, router := make([][]string, len(geraete)), make([]bool, len(geraete))
	for i, g := range geraete {
		macs[i] = slices.Clone(g.MACs)
		for _, ip := range g.IPs {
			if m := d.MAC(rein(ip)); m != "" {
				macs[i] = append(macs[i], m)
			}
			router[i] = router[i] || d.Router(rein(ip))
		}
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	aus := make([]Urteil, len(geraete))
	for i, g := range geraete {
		var test Urteil
		merke := func(l letzter, da bool) {
			if da && l.urteil.Zeit.After(test.Zeit) && jetzt.Sub(l.urteil.Zeit) < testGilt {
				test = l.urteil
			}
		}
		zuletzt := d.frueher[g.Kennung]
		spaeter := func(t time.Time) {
			if t.After(zuletzt) {
				zuletzt = t
			}
		}
		var da anwesend
		for _, ip := range g.IPs {
			ip = rein(ip)
			spaeter(gefragt[ip].zeit)
			l, gibt := d.letzte[ip]
			// Die Adresse könnte inzwischen einem anderen Gerät gehören.
			merke(l, gibt && (l.mac == "" || len(macs[i]) == 0 || slices.Contains(macs[i], l.mac)))
		}
		for _, l := range d.letzte {
			merke(l, l.mac != "" && slices.Contains(macs[i], l.mac))
		}
		for _, m := range macs[i] {
			spaeter(jeMAC[m])
			spaeter(d.frueher[m])
			if a := d.da[m]; a.zuletzt.After(da.zuletzt) {
				da = a
			}
		}
		aus[i] = d.urteile(g, jetzt, test, zuletzt, da, zweifel, router[i])
	}
	return aus
}

func (d *Dienst) urteile(g Geraet, jetzt time.Time, test Urteil, zuletzt time.Time, da anwesend, zweifel string, router bool) Urteil {
	if test.Zustand == Vorbei {
		return test
	}
	if !zuletzt.IsZero() && jetzt.Sub(zuletzt) <= frisch {
		if test.Zustand != "" {
			return test
		}
		return Urteil{Zustand: Geschuetzt, Satz: "Das Gerät hat den Blocker " + vor(jetzt.Sub(zuletzt)) + " gefragt.", Rat: []string{ratApps, "Ob auch der Browser hier fragt, zeigt der Test auf dem Gerät."}, Zeit: zuletzt}
	}
	if test.Zustand != "" && jetzt.Sub(test.Zeit) <= frisch {
		return test
	}
	u := Urteil{Zustand: Unbekannt, Rat: []string{ratTest}, Zeit: zuletzt}
	switch {
	case router:
		u.Satz, u.Rat = "Das ist der Router. Er muss den Blocker nicht selbst fragen.", []string{}
	case d.beginn.IsZero() || jetzt.Sub(d.beginn) < frisch:
		u.Satz = "Der Blocker läuft noch keinen ganzen Tag und kann das noch nicht beurteilen."
	case da.zuletzt.IsZero() || jetzt.Sub(da.zuletzt) > frisch:
		u.Satz = "Das Gerät hat seit über einem Tag nichts gefragt und war auch nicht zu sehen, es ist wohl aus oder unterwegs."
	case bits.OnesCount32(da.stunden) < stundenDa || jetzt.Sub(da.zuletzt) > eben:
		u.Satz = "Das Gerät war nur kurz zu sehen und hat nichts gefragt, wahrscheinlich schläft es."
	case zweifel != "":
		u.Satz = zweifel
	case zuletzt.IsZero() && !surft(g.Art):
		u.Satz = "Das Gerät ist im Netz, hat aber noch nie gefragt. Manche Geräte brauchen kein Internet."
	default:
		u.Zustand = Vorbei
		u.Satz = fmt.Sprintf("Das Gerät war in %d der letzten 24 Stunden im Netz, hat den Blocker in dieser Zeit aber nicht gefragt.", bits.OnesCount32(da.stunden))
		u.Rat = []string{ratTest, ratFest, ratIPv6, ratVPN}
		if g.Art != "tv" && g.Art != "game" {
			u.Rat = append(u.Rat, ratRelay)
		}
	}
	return u
}

func vor(w time.Duration) string {
	switch {
	case w < 2*time.Minute:
		return "gerade eben"
	case w < 2*time.Hour:
		return fmt.Sprintf("vor %d Minuten", int(w.Minutes()))
	}
	return fmt.Sprintf("vor %d Stunden", int(w.Hours()))
}
