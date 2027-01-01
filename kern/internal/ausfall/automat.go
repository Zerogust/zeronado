package ausfall

import (
	"crypto/rand"
	"fmt"
	"net/netip"
	"strings"
	"time"
)

const (
	herzTakt    = 500 * time.Millisecond
	tot         = 2500 * time.Millisecond // so lange darf der andere schweigen
	gilt        = 5 * time.Second         // so lange hält der Kernel die Adresse nach einem Absturz
	auffrischen = time.Second
	anlauf      = 3 * time.Second // nach dem Start erst zuhören
	anlaufNeben = 5 * time.Second
	abgabeFrist = 5 * time.Second
	unfaehig    = 10 * time.Second
	gegenprobe  = 30 * time.Second // auch als Halter nach Doppelten suchen
	// Wer nur schlechter auflöst, gibt erst nach einer Weile ab, und nicht
	// gleich nach der Übernahme. Sonst springt die Adresse hin und her. Fällt
	// das Internet für beide aus, muss die Zeit reichen, bis es auch der andere
	// bemerkt hat, siehe nachpruefen.
	schlechterFrist = 15 * time.Second
	ruhe            = time.Minute
	// Der Hauptserver bekommt die Adresse zurück, sobald er so lange am Stück
	// gesund ist. Fiel er kurz nach der letzten Rückgabe wieder aus, muss er sich
	// länger beweisen. Nach einer geplanten Übergabe hat er Zeit für die Wartung.
	rueckFrist   = 30 * time.Second
	rueckWackelt = 5 * time.Minute
	rueckRuhig   = 10 * time.Minute
	rueckGeplant = 15 * time.Minute
	maxSitzungen = 1000
	ruhtHier     = "Die gemeinsame Adresse ruht hier."
	geplant      = "Geplante Übergabe von "
)

// nachricht ist ein Herzschlag. Fuer nennt die Sitzung des Empfängers. Eine
// Nachricht aus einer früheren Sitzung passt damit nie, und innerhalb einer
// Sitzung steigt Nr. Mitgeschnittenes lässt sich also nicht wiederholen.
type nachricht struct {
	Sitzung  string `json:"s"`
	Fuer     string `json:"f"`
	Nr       uint64 `json:"n"`
	Adressen string `json:"a"`
	Haelt    bool   `json:"h"`
	Guete    Guete  `json:"g"`
	GibtAb   bool   `json:"ab"`
	Ende     bool   `json:"e"`
	// Nur für die Anzeige. Amt zählt die Wechsel, Grund gehört beim Halter zur
	// Übernahme und sonst zur Abgabe.
	Name     string    `json:"nm"`
	Programm string    `json:"p"`
	Seit     time.Time `json:"t"`
	Amt      uint64    `json:"am"`
	Grund    string    `json:"gr"`
}

// automat entscheidet, wer die Adresse hält. Er kennt weder Uhr noch Netz und
// läuft in einer einzigen Goroutine.
type automat struct {
	setze   func() error // trägt die Adresse ein oder verlängert sie
	nimm    func()
	melde   func() // macht sie im Netz bekannt
	frage   func() // sucht andere Halter, Ergebnis kommt über gefragt
	sende   func(nachricht)
	wechsel func(haelt bool)
	notiere func(Wechsel)
	// nachpruefen darf fehlen. Es läuft, sobald der andere nicht mehr auflösen
	// kann, denn dann betrifft es diesen Server womöglich auch.
	nachpruefen func()

	sitzung   string
	start     time.Time
	vorrang   bool // der Hauptserver: Er soll die Adresse halten, wenn er kann
	gekoppelt bool
	adressen  []netip.Addr
	port      int
	nr        uint64
	gesehen   map[string]uint64

	haelt           bool
	seit            time.Time
	guete           Guete
	schlechte       int
	unfaehigBis     time.Time
	fehler          string
	frisch          time.Time
	naechstesHerz   time.Time
	naechsterGruss  time.Time
	naechsteMeldung time.Time
	meldungen       int
	fragt           bool
	naechsteFrage   time.Time
	belegt          string // MAC eines anderen Halters
	belegtSeit      time.Time
	gibtAbBis       time.Time
	schlechterSeit  time.Time
	partnerGutSeit  time.Time // so lange könnte der Hauptserver übernehmen
	zurueckgegeben  time.Time
	wackelt         bool
	geplantVon      string // Sitzung des Hauptservers, der von Hand übergeben hat
	streit          bool
	abweichung      bool
	unerreicht      int
	ruht            bool

	name, programm string
	ip             netip.Addr
	amt            uint64
	amtSeit        time.Time // Beginn der letzten bekannten Amtszeit
	grund          string
	anlass         string // warum der andere die Adresse los ist, falls bekannt

	p struct {
		nachricht
		zuletzt  time.Time // null, sobald er sich verabschiedet hat
		kontakt  time.Time
		geraeumt time.Time // hat die Adresse eben freigegeben
	}
}

func (a *automat) da(jetzt time.Time) bool {
	return !a.p.zuletzt.IsZero() && jetzt.Sub(a.p.zuletzt) < tot
}

func (a *automat) meine(jetzt time.Time) Guete {
	if jetzt.Before(a.unfaehigBis) {
		return Stumm
	}
	return a.guete
}

// besser vergleicht mit dem anderen Server. Beide kommen zum selben Schluss.
func (a *automat) besser(jetzt time.Time) bool {
	if m := a.meine(jetzt); m != a.p.Guete {
		return m > a.p.Guete
	}
	return a.vorrang
}

func (a *automat) schlage(jetzt time.Time, fuer string, ende bool) {
	a.nr++
	a.sende(nachricht{Sitzung: a.sitzung, Fuer: fuer, Nr: a.nr, Adressen: text(a.adressen), Haelt: a.haelt,
		Guete: a.meine(jetzt), GibtAb: jetzt.Before(a.gibtAbBis), Ende: ende,
		Name: a.name, Programm: a.programm, Seit: a.seit, Amt: a.amt, Grund: a.grund})
}

func (a *automat) empfange(n nachricht, jetzt time.Time) {
	if n.Sitzung == a.sitzung {
		return
	}
	if n.Fuer != a.sitzung {
		// Der andere kennt uns noch nicht. Erst wenn er unsere Sitzung nennt,
		// ist sicher, dass die Nachricht von jetzt ist.
		if !jetzt.Before(a.naechsterGruss) {
			a.naechsterGruss = jetzt.Add(takt)
			a.schlage(jetzt, n.Sitzung, false)
		}
		return
	}
	if n.Nr <= a.gesehen[n.Sitzung] {
		return
	}
	if len(a.gesehen) > maxSitzungen {
		a.sitzung = rand.Text()
		clear(a.gesehen)
		return
	}
	a.gesehen[n.Sitzung] = n.Nr
	if a.abweichung = n.Adressen != text(a.adressen); a.abweichung {
		return
	}
	if (n.Ende || n.GibtAb) && !n.Haelt && a.p.Haelt {
		a.p.geraeumt, a.anlass = jetzt, kurz(n.Grund, 300)
	} else if a.p.Haelt && !n.Haelt && a.p.Sitzung != n.Sitzung {
		a.anlass = nenne(a.p.Name) + " ist unerwartet neu gestartet."
	}
	n.Name, n.Programm = kurz(n.Name, 60), kurz(n.Programm, 60)
	if n.Guete == Begrenzt && a.p.Guete != Begrenzt && a.nachpruefen != nil {
		a.nachpruefen()
	}
	a.p.nachricht, a.p.zuletzt, a.p.kontakt = n, jetzt, jetzt
	if n.Haelt && !a.haelt && (n.Amt > a.amt || n.Amt == a.amt && !n.Seit.Equal(a.amtSeit)) {
		a.amt, a.amtSeit, a.anlass = n.Amt, n.Seit, ""
		a.notiere(Wechsel{Zeit: n.Seit, Halter: n.Name, Grund: kurz(n.Grund, 300), Nr: n.Amt})
	}
	if n.Haelt {
		a.gibtAbBis, a.p.geraeumt = time.Time{}, time.Time{}
		if !a.haelt {
			a.belegt, a.belegtSeit = "", time.Time{} // Das war der andere Server.
		}
	}
	if jetzt.Before(a.gibtAbBis) && !n.Haelt && (n.Ende || n.Guete == Stumm) {
		// Er kann doch nicht und hat sie auch nicht, also gleich wieder hierher.
		a.gibtAbBis, a.p.geraeumt, a.anlass = time.Time{}, jetzt, nenne(n.Name)+" konnte die Adresse nicht übernehmen."
	}
	if n.Ende {
		a.p.zuletzt = time.Time{}
	}
	a.takte(jetzt)
}

// darf sagt, ob dieser Server die Adresse übernehmen soll.
func (a *automat) darf(jetzt time.Time) bool {
	switch {
	case a.haelt || !a.gekoppelt || a.meine(jetzt) == Stumm || jetzt.Before(a.gibtAbBis):
		return false
	case a.da(jetzt):
		return !a.p.Haelt && (a.p.GibtAb || a.besser(jetzt))
	case a.geraeumt(jetzt):
		return true
	case a.vorrang:
		return jetzt.Sub(a.start) >= anlauf
	}
	return jetzt.Sub(a.start) >= anlaufNeben
}

func (a *automat) geraeumt(jetzt time.Time) bool {
	return !a.p.geraeumt.IsZero() && jetzt.Sub(a.p.geraeumt) < tot
}

func (a *automat) takte(jetzt time.Time) {
	if a.haelt {
		a.halte(jetzt)
	} else if a.darf(jetzt) {
		if a.geraeumt(jetzt) {
			a.uebernimm(jetzt)
		} else {
			a.suche(jetzt)
		}
	}
	if !jetzt.Before(a.naechstesHerz) {
		a.naechstesHerz = jetzt.Add(herzTakt)
		a.schlage(jetzt, a.p.Sitzung, false)
	}
}

func (a *automat) halte(jetzt time.Time) {
	da := a.da(jetzt)
	if da && a.p.Haelt {
		if !a.besser(jetzt) {
			a.gibNach(jetzt)
			return
		}
		a.streit = true
	} else if a.streit || da && a.p.Amt > a.amt {
		// Der andere hat nachgegeben. Alle Geräte sollen wieder hierher finden.
		a.streit, a.meldungen, a.naechsteMeldung = false, 0, jetzt
		a.amt = max(a.amt, a.p.Amt)
		a.trete(jetzt, "Beide hielten die Adresse zugleich, etwa nach einer Netztrennung. "+nenne(a.name)+" behält sie.")
	}
	if m := a.meine(jetzt); da && !a.p.Haelt && a.p.Guete > m {
		if a.schlechterSeit.IsZero() {
			a.schlechterSeit = jetzt
		}
		if m == Stumm || jetzt.Sub(a.schlechterSeit) >= schlechterFrist && jetzt.Sub(a.seit) >= ruhe {
			a.gibtAbBis = jetzt.Add(abgabeFrist)
			if m == Stumm {
				a.lasse(jetzt, nenne(a.name)+" beantwortete kein DNS mehr.")
			} else {
				a.lasse(jetzt, nenne(a.name)+" konnte Namen nicht mehr auflösen.")
			}
			return
		}
	} else {
		a.schlechterSeit = time.Time{}
	}
	if !a.vorrang && da && !a.p.Haelt && a.p.Guete != Stumm && a.p.Guete >= a.meine(jetzt) {
		if a.partnerGutSeit.IsZero() {
			a.partnerGutSeit = jetzt
		}
		if jetzt.Sub(a.partnerGutSeit) >= a.rueckNach() {
			a.gibtAbBis, a.zurueckgegeben = jetzt.Add(abgabeFrist), jetzt
			a.lasse(jetzt, nenne(a.p.Name)+" ist wieder da und übernimmt als Hauptserver.")
			return
		}
	} else {
		a.partnerGutSeit = time.Time{}
	}
	if jetzt.Sub(a.frisch) >= auffrischen {
		if err := a.setze(); err != nil {
			a.scheitere(err, jetzt)
			return
		}
		a.frisch = jetzt
	}
	if !jetzt.Before(a.naechsteMeldung) {
		a.melde()
		a.naechsteMeldung = jetzt.Add([]time.Duration{time.Second, 2 * time.Second, time.Minute}[min(a.meldungen, 2)])
		a.meldungen++
	}
	a.suche(jetzt)
}

// rueckNach sagt, wie lange der Hauptserver gesund sein muss, bis er die
// Adresse zurückbekommt.
func (a *automat) rueckNach() time.Duration {
	switch {
	case a.geplantVon != "" && a.geplantVon == a.p.Sitzung:
		return rueckGeplant
	case a.wackelt:
		return rueckWackelt
	}
	return rueckFrist
}

func (a *automat) suche(jetzt time.Time) {
	if !a.fragt && !jetzt.Before(a.naechsteFrage) {
		a.fragt = true
		a.frage()
	}
}

// gefragt bekommt die MAC eines anderen Geräts, das die Adresse benutzt.
func (a *automat) gefragt(mac string, err error, jetzt time.Time) {
	a.fragt = false
	if err != nil {
		a.scheitere(err, jetzt)
		return
	}
	if a.belegt = mac; mac == "" {
		a.belegtSeit = time.Time{}
	} else if a.belegtSeit.IsZero() {
		a.belegtSeit = jetzt
	}
	if !a.haelt {
		a.naechsteFrage = jetzt.Add(time.Second)
		if mac == "" && a.darf(jetzt) {
			a.uebernimm(jetzt)
		}
		return
	}
	a.naechsteFrage = jetzt.Add(gegenprobe)
	if mac != "" && !a.da(jetzt) {
		// Womöglich hält der andere sie auch und nur der Herzschlag fehlt.
		if !a.vorrang {
			a.gibNach(jetzt)
			return
		}
		a.meldungen, a.naechsteMeldung = 0, jetzt
	}
}

func (a *automat) uebernimm(jetzt time.Time) {
	if err := a.setze(); err != nil {
		a.scheitere(err, jetzt)
		return
	}
	grund := a.anlass
	switch {
	case grund != "":
	case a.p.Haelt && !a.da(jetzt):
		grund = nenne(a.p.Name) + " meldete sich nicht mehr."
	case a.da(jetzt):
		grund = "Kein Server hielt die Adresse."
	default:
		grund = "Der andere Server war nicht erreichbar und niemand hielt die Adresse."
	}
	a.geplantVon = ""
	if strings.HasPrefix(grund, geplant) {
		a.geplantVon = a.p.Sitzung
	}
	a.wackelt = !a.zurueckgegeben.IsZero() && jetzt.Sub(a.zurueckgegeben) < rueckRuhig
	a.partnerGutSeit = time.Time{}
	a.anlass = ""
	a.haelt, a.seit, a.frisch, a.fehler, a.belegt, a.belegtSeit = true, jetzt, jetzt, "", "", time.Time{}
	a.p.geraeumt, a.schlechterSeit = time.Time{}, time.Time{}
	a.melde()
	a.meldungen, a.naechsteMeldung, a.naechsteFrage = 1, jetzt.Add(time.Second), jetzt.Add(gegenprobe)
	a.trete(jetzt, grund)
	a.schlage(jetzt, a.p.Sitzung, false)
	a.wechsel(true)
}

// trete beginnt eine neue Amtszeit. Der andere übernimmt sie in seinen Verlauf.
func (a *automat) trete(jetzt time.Time, grund string) {
	a.amt++
	a.seit, a.amtSeit, a.grund = jetzt, jetzt, grund
	a.notiere(Wechsel{Zeit: jetzt, Hier: true, Halter: a.name, Grund: grund, Nr: a.amt})
}

// gibNach löst einen Streit auf. Mit der höheren Nummer erfährt der andere
// davon, auch wenn er selbst nichts gemerkt hat.
func (a *automat) gibNach(jetzt time.Time) {
	a.amt++
	a.lasse(jetzt, "")
}

func (a *automat) lasse(jetzt time.Time, grund string) {
	a.grund = grund
	a.nimm()
	a.haelt, a.seit, a.streit, a.schlechterSeit = false, jetzt, false, time.Time{}
	a.naechsteFrage = jetzt.Add(time.Second)
	a.schlage(jetzt, a.p.Sitzung, false)
	a.wechsel(false)
}

func (a *automat) scheitere(err error, jetzt time.Time) {
	a.fehler, a.unfaehigBis = err.Error(), jetzt.Add(unfaehig)
	if a.haelt {
		a.lasse(jetzt, nenne(a.name)+" konnte die Adresse nicht halten.")
	} else {
		a.nimm() // Von zwei Adressen kann eine schon eingetragen sein.
		a.schlage(jetzt, a.p.Sitzung, false)
	}
}

// gibAb beginnt eine geplante Abgabe.
func (a *automat) gibAb(jetzt time.Time) error {
	switch {
	case !a.haelt:
		return Fehler("Dieser Server hält die gemeinsame Adresse gerade nicht.")
	case !a.da(jetzt):
		return Fehler("Der andere Server meldet sich nicht.")
	case a.p.Guete == Stumm:
		return Fehler("Der andere Server beantwortet gerade kein DNS.")
	}
	a.gibtAbBis = jetzt.Add(abgabeFrist)
	a.lasse(jetzt, geplant+nenne(a.name)+".")
	return nil
}

func (a *automat) beende() {
	jetzt := time.Now()
	a.ruht = true
	if a.haelt {
		a.nimm()
		a.haelt, a.grund = false, nenne(a.name)+" wurde beendet oder neu gestartet."
		a.wechsel(false)
	}
	for range 3 { // UDP darf verloren gehen
		a.schlage(jetzt, a.p.Sitzung, true)
	}
}

// pruefe nimmt das Ergebnis der DNS-Prüfung. Ein einzelner Aussetzer zählt nicht.
func (a *automat) pruefe(g Guete) {
	if g >= a.guete {
		a.guete, a.schlechte = g, 0
	} else if a.schlechte++; a.schlechte >= 2 {
		a.guete, a.schlechte = g, 0
	}
}

func (a *automat) erreiche(ok bool) {
	if ok {
		a.unerreicht = 0
	} else {
		a.unerreicht++
	}
}

func (a *automat) zustand(jetzt time.Time) Zustand {
	da, m := a.da(jetzt), text(a.adressen)
	z := Zustand{Haelt: a.haelt, Adressen: a.adressen, Seit: a.seit, Guete: a.guete, PartnerDa: da, Hinweise: []string{}}
	if da {
		z.Partner, z.partnerHaelt = a.p.Guete, a.p.Haelt
	}
	z.Dieser = Seite{Name: a.name, Adresse: a.ip, Programm: a.programm, Da: true, Zuletzt: jetzt, Guete: a.guete, Haelt: a.haelt}
	z.Anderer = Seite{Name: a.p.Name, Programm: a.p.Programm, Da: da, Zuletzt: a.p.kontakt, Guete: z.Partner, Haelt: z.partnerHaelt}
	hinweis := func(s string, x ...any) { z.Hinweise = append(z.Hinweise, fmt.Sprintf(s, x...)) }
	switch {
	case a.ruht:
		z.Stufe, z.Text = "aus", ruhtHier
	case a.haelt && da:
		z.Stufe, z.Text = "haelt", m+" liegt auf diesem Server. Der andere steht bereit."
		if a.p.Guete == Stumm {
			z.Text = m + " liegt auf diesem Server. Der andere beantwortet gerade kein DNS."
		} else if !a.vorrang && !a.partnerGutSeit.IsZero() {
			z.Text = m + " liegt vorübergehend auf diesem Server. " + map[time.Duration]string{
				rueckFrist:   "Der Hauptserver ist wieder da und übernimmt nach 30 Sekunden.",
				rueckWackelt: "Der Hauptserver fiel mehrmals aus und übernimmt, sobald er 5 Minuten durchgehend läuft.",
				rueckGeplant: "Der Hauptserver übernimmt nach seinem Neustart, spätestens nach 15 Minuten.",
			}[a.rueckNach()]
		}
	case a.haelt:
		z.Stufe, z.Text = "haelt", m+" liegt auf diesem Server. Der andere meldet sich nicht und kann nicht einspringen."
	case da && a.p.Haelt && a.meine(jetzt) != Stumm && a.vorrang:
		z.Stufe, z.Text = "bereit", m+" liegt vorübergehend auf dem Nebenserver. Dieser hier übernimmt von selbst wieder, sobald er stabil läuft."
	case da && a.p.Haelt && a.meine(jetzt) != Stumm:
		z.Stufe, z.Text = "bereit", m+" liegt auf dem anderen Server. Dieser hier springt ein, wenn er ausfällt."
	case da && a.p.Haelt:
		z.Stufe, z.Text = "wartet", m+" liegt auf dem anderen Server. Dieser hier kann gerade nicht einspringen."
	case a.meine(jetzt) == Stumm && jetzt.Sub(a.start) >= anlaufNeben:
		z.Stufe, z.Text = "wartet", "Dieser Server kann "+m+" gerade nicht übernehmen."
	case !da && a.belegt != "":
		z.Stufe, z.Text = "wartet", m+" wird schon benutzt. Dieser Server hält sich zurück."
	default:
		z.Stufe, z.Text = "start", "Die Server klären, wer "+m+" übernimmt."
	}
	if a.fehler != "" && jetzt.Before(a.unfaehigBis) {
		hinweis("%s", a.fehler)
	}
	if a.guete == Stumm && jetzt.Sub(a.start) >= anlaufNeben {
		hinweis("Der DNS-Dienst auf diesem Server antwortet nicht.")
	}
	if !a.gekoppelt && jetzt.Sub(a.start) >= anlauf {
		hinweis("Die Kopplung mit dem anderen Server fehlt.")
	}
	if a.abweichung {
		hinweis("Auf dem anderen Server ist eine andere gemeinsame Adresse eingetragen.")
	}
	if a.belegt != "" && da {
		hinweis("Ein fremdes Gerät mit der MAC-Adresse %s benutzt die gemeinsame Adresse ebenfalls.", a.belegt)
	} else if a.belegt != "" && (a.haelt || jetzt.Sub(a.belegtSeit) >= 2*gilt) {
		// Nach einem Absturz ist das für ein paar Sekunden normal.
		hinweis("Das Gerät mit der MAC-Adresse %s benutzt die gemeinsame Adresse. Ist es der andere Server, kommt sein Herzschlag nicht an: Lass UDP-Port %d zwischen beiden durch.", a.belegt, a.port)
	}
	if z.partnerHaelt && a.unerreicht >= 3 {
		hinweis("Der andere Server hält die gemeinsame Adresse, dort antwortet aber kein DNS. Prüfe auf Proxmox den IP-Filter der Firewall und ob der DNS-Dienst auf allen Adressen lauscht.")
	}
	return z
}

func nenne(name string) string {
	if name == "" {
		return "Der andere Server"
	}
	return name
}

func kurz(s string, n int) string {
	r := []rune(s)
	return string(r[:min(len(r), n)])
}
