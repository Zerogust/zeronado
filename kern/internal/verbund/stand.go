package verbund

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"time"

	"dnsblocker/internal/ausfall"
	"dnsblocker/internal/betrug"
	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/kern"
	waechter "dnsblocker/internal/waechter/vorgaben"
)

// gemeinsam ist, was auf allen Servern gleich ist. Ports, Oberfläche,
// Benutzer, Meldungen, Sicherung, IPv6, Unterwegs und Webfilter bleiben Sache
// des einzelnen Servers.
type gemeinsam struct {
	DNS        einstellungen.DNS       `json:"dns"`
	Aufloesung einstellungen.Aufl      `json:"aufloesung"`
	Gruppen    []einstellungen.Gruppe  `json:"gruppen"`
	Netze      []einstellungen.Netz    `json:"netze"`
	Geraete    []einstellungen.Geraet  `json:"geraete"`
	Listen     []einstellungen.Liste   `json:"listen"`
	Kategorien string                  `json:"kategorien_adresse"`
	Regeln     []einstellungen.Regel   `json:"regeln"`
	Frei       []einstellungen.Frei    `json:"freigegeben"`
	PauseBis   time.Time               `json:"pause_bis"`
	Log        einstellungen.Log       `json:"protokoll"`
	Erkennung  einstellungen.Erkennung `json:"erkennung"`
	Stunde     int                     `json:"listen_stunde"`
	Kinder     einstellungen.Kinder    `json:"kinder"`

	// Kennt der Hauptserver das noch nicht, behält der Nebenserver seines.
	Ausfall  ausfall.Einstellungen  `json:"ausfall"` // ohne Schnittstelle
	Betrug   betrug.Einstellungen   `json:"betrug"`
	Waechter waechter.Einstellungen `json:"waechter"`
	Pflege   einstellungen.Pflege   `json:"listenpflege"`
	KI       *einstellungen.KI      `json:"ki,omitempty"`
}

// paket ist, was zum Nebenserver geht. Der Schlüssel zur KI steht nur hier,
// denn das Paket verlässt den Server ausschließlich verschlüsselt. Hat der
// Hauptserver nie eine KI bekommen, fehlt beides und der Nebenserver behält
// seine.
type paket struct {
	gemeinsam
	Schluessel *string `json:"ki_schluessel,omitempty"`
}

func teile(e *einstellungen.Einstellungen) gemeinsam {
	g := gemeinsam{e.DNS, e.Aufloesung, e.Gruppen, e.Netze, e.Geraete, e.Listen, e.Kategorien, e.Regeln, e.Frei, e.PauseBis, e.Log, e.Erkennung, e.Stunde, e.Kinder, e.Ausfall, e.Betrug, e.Waechter, e.Pflege, &e.KI}
	g.DNS.Adressen, g.Kinder.Seite.Adresse, g.Ausfall.Schnittstelle = nil, "", ""
	return g
}

// packe liest den Schlüssel vor und nach den Einstellungen. Hat er dazwischen
// gewechselt, könnte er zu einem anderen Dienst gehören.
func packe(k *kern.Kern, schluessel func() string) ([]byte, error) {
	s := schluessel()
	e := k.Einstellungen()
	if s != schluessel() {
		return nil, Fehler("Die KI wird gerade umgestellt.")
	}
	p := paket{teile(e), &s}
	if s == "" && reflect.DeepEqual(e.KI, einstellungen.Vorgabe().KI) {
		p.KI, p.Schluessel = nil, nil
	}
	return json.Marshal(p)
}

func uebernimm(e *einstellungen.Einstellungen, roh []byte) error {
	// Fehlt etwas, weil der Hauptserver älter ist, gilt die Vorgabe oder der
	// bisherige Wert. e ist eine Kopie, Unmarshal darf darin schreiben.
	v := einstellungen.Vorgabe()
	g := gemeinsam{DNS: v.DNS, Log: v.Log, Erkennung: v.Erkennung, Stunde: v.Stunde, Kinder: v.Kinder,
		Ausfall: e.Ausfall, Betrug: e.Betrug, Waechter: e.Waechter, Pflege: e.Pflege, KI: &e.KI}
	if err := json.Unmarshal(roh, &g); err != nil {
		return errors.New("die Daten sind unvollständig")
	}
	g.DNS.Adressen, g.Kinder.Seite.Adresse, g.Ausfall.Schnittstelle = e.DNS.Adressen, e.Kinder.Seite.Adresse, e.Ausfall.Schnittstelle
	for i := range g.Netze {
		// Zwei DHCP-Server im selben Netz würden sich stören.
		if d := g.Netze[i].DHCP; d != nil {
			d.An = false
		}
	}
	g.KI.Frueher = nil
	vorher := ziele(e)
	e.DNS, e.Aufloesung, e.Gruppen, e.Netze, e.Geraete, e.Listen, e.Kategorien = g.DNS, g.Aufloesung, g.Gruppen, g.Netze, g.Geraete, g.Listen, g.Kategorien
	e.Regeln, e.Frei, e.PauseBis, e.Log, e.Erkennung, e.Stunde, e.Kinder = g.Regeln, g.Frei, g.PauseBis, g.Log, g.Erkennung, g.Stunde, g.Kinder
	e.Ausfall, e.Betrug, e.Waechter, e.Pflege, e.KI, e.Eingerichtet = g.Ausfall, g.Betrug, g.Waechter, g.Pflege, *g.KI, true
	// Was nur dieser Server kennt, darf nichts Gelöschtes mehr nennen, sonst
	// scheitert die Prüfung und mit ihr der ganze Abgleich.
	jetzt := ziele(e)
	for _, z := range vorher {
		if !slices.Contains(jetzt, z) {
			e.EntferneZiel(z)
		}
	}
	return nil
}

// ziele nennt alle Geräte, Gruppen und Netze, wie Regeln sie schreiben.
func ziele(e *einstellungen.Einstellungen) (aus []string) {
	for _, d := range e.Geraete {
		aus = append(aus, "d:"+d.ID)
	}
	for _, g := range e.Gruppen {
		aus = append(aus, "g:"+g.ID)
	}
	for _, n := range e.Netze {
		aus = append(aus, "n:"+n.ID)
	}
	return aus
}

// Verbinde schließt den Verbund an die Einstellungen und den Schlüssel der KI an.
func Verbinde(v *Verbund, k *kern.Kern, schluessel func() string, setze func(string) error) {
	v.Daten = func() ([]byte, error) { return packe(k, schluessel) }
	v.Uebernimm = func(roh []byte) error {
		var p struct {
			KI         *einstellungen.KI `json:"ki"`
			Schluessel *string           `json:"ki_schluessel"`
		}
		if json.Unmarshal(roh, &p) != nil {
			return errors.New("die Daten sind unvollständig")
		}
		alt := k.Einstellungen().KI
		if p.KI != nil && p.Schluessel != nil && (p.KI.Art != alt.Art || p.KI.Adresse != alt.Adresse) {
			// Der bisherige Schlüssel darf nie an den neuen Dienst gehen.
			if err := setze(""); err != nil {
				return err
			}
		}
		if err := k.Uebernimm(func(e *einstellungen.Einstellungen) error { return uebernimm(e, roh) }); err != nil {
			return err
		}
		if p.Schluessel != nil && *p.Schluessel != schluessel() {
			return setze(*p.Schluessel)
		}
		return nil
	}
	k.Sperre = func(alt, neu *einstellungen.Einstellungen) error {
		if v.Folgt() == nil {
			return nil
		}
		a, err1 := json.Marshal(teile(alt))
		b, err2 := json.Marshal(teile(neu))
		if err := errors.Join(err1, err2); err != nil {
			return err
		}
		if string(a) != string(b) {
			return v.NurDort()
		}
		return nil
	}
}

// NurDort sagt am Nebenserver, wo sich gemeinsame Einstellungen ändern lassen.
// Folgt dieser Server keinem anderen, ist es nil.
func (v *Verbund) NurDort() error {
	h := v.Folgt()
	if h == nil {
		return nil
	}
	return Fehler("Dieser Server übernimmt alles vom Hauptserver " + h.Adresse + ". Ändere es dort.")
}
