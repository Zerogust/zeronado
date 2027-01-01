package einstellungen

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"
)

// Kinder bündelt Sehzeiten und weiteren Schutz für Kinder.
type Kinder struct {
	Zeiten []Zeitkonto `json:"zeiten"`
	// NurErlaubt: Für diese Ziele ist alles gesperrt, was keine Regel erlaubt.
	NurErlaubt []string `json:"nur_erlaubt"`
	// Lernen: Bis zum Ende der Hausaufgabenzeit gehen nur Lernseiten.
	Lernen []Lernzeit `json:"lernen"`
	// LernWahl ändert je Ziel, was in der Hausaufgabenzeit geht.
	LernWahl []Lernwahl `json:"lern_wahl,omitempty"`
	// Ruhe: Bis dahin ist das Internet aus, etwa beim Essen.
	Ruhe  []Lernzeit `json:"ruhe"`
	Seite Seite      `json:"seite"`
}

// Zeitkonto begrenzt am Tag das ganze Internet oder einzelne Dienste und
// Kategorien. Sind beide leer, ist das ganze Internet gemeint.
type Zeitkonto struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Fuer       []string `json:"fuer"`
	Kategorien []string `json:"kategorien"`
	Dienste    []string `json:"dienste"`
	// Ausnahmen sind Kategorien, die beim ganzen Internet nicht mitzählen und
	// auch danach noch gehen.
	Ausnahmen []string `json:"ausnahmen"`
	// AusnahmeDienste sind einzelne Dienste, für die dasselbe gilt.
	AusnahmeDienste []string `json:"ausnahme_dienste,omitempty"`
	// Gemeinsam: Alle Geräte teilen sich die Zeit, sonst hat jedes seine eigene.
	Gemeinsam bool `json:"gemeinsam"`
	// Zeitraum "woche" oder "monat" begrenzt zusätzlich die Summe auf Gesamt
	// Minuten. Leer gelten nur die Tage.
	Zeitraum string `json:"zeitraum"`
	Gesamt   int    `json:"gesamt"`
	// Mitnehmen erlaubt, so viele übrige Minuten in den nächsten Tag zu
	// retten. Montags beginnt es von vorn.
	Mitnehmen int `json:"mitnehmen"`
	// Seit setzt der Server: Frühere Tage zählen nicht.
	Seit string     `json:"seit"`
	Tage [7]Zeittag `json:"tage"` // Montag zuerst
	An   bool       `json:"an"`
}

// Zeittag: Minuten -1 heißt ohne Grenze. Ohne Von und Bis gilt der ganze Tag.
// Weitere Zeitfenster stehen für sich, damit ältere Dateien und Nebenserver mit
// einem Fenster nichts Neues kennen müssen.
type Zeittag struct {
	Minuten int       `json:"minuten"`
	Von     string    `json:"von"`
	Bis     string    `json:"bis"`
	Weitere []Fenster `json:"weitere,omitempty"`
	// Sperrzeit merkt sich nur für die Oberfläche, dass die gesperrten Zeiten
	// eingetragen wurden. Gespeichert sind immer die erlaubten.
	Sperrzeit bool `json:"sperrzeit,omitempty"`
}

// Fenster ist eine erlaubte Uhrzeit. Ohne Von beginnt es um Mitternacht, ohne
// Bis endet es dann.
type Fenster struct {
	Von string `json:"von"`
	Bis string `json:"bis"`
}

const maxFenster = 6

// Minuten liefert Anfang und Ende in Minuten seit Mitternacht.
func (f Fenster) Minuten() (von, bis int, err error) {
	bis = 1440
	if f.Von != "" {
		if von, err = Minuten(f.Von); err != nil {
			return 0, 0, err
		}
	}
	if f.Bis != "" {
		if bis, err = Minuten(f.Bis); err != nil {
			return 0, 0, err
		}
	}
	return von, bis, nil
}

// Fenster listet alle Zeitfenster nach der Uhrzeit. Leer heißt den ganzen Tag.
func (t Zeittag) Fenster() []Fenster {
	if t.Von == "" && t.Bis == "" && len(t.Weitere) == 0 {
		return nil
	}
	l := append([]Fenster{{t.Von, t.Bis}}, t.Weitere...)
	slices.SortStableFunc(l, func(a, b Fenster) int {
		x, _, _ := a.Minuten()
		y, _, _ := b.Minuten()
		return x - y
	})
	return l
}

func (t Zeittag) pruefe() error {
	l := t.Fenster()
	if len(l) > maxFenster {
		return fmt.Errorf("Am Tag sind höchstens %d Zeitfenster möglich", maxFenster)
	}
	ende := 0
	for _, f := range l {
		von, bis, err := f.Minuten()
		if err != nil {
			return err
		}
		if von >= bis {
			return errors.New("Der Anfang muss vor dem Ende liegen")
		}
		if von < ende {
			return errors.New("Zwei Zeitfenster überschneiden sich")
		}
		ende = bis
	}
	return nil
}

// Werte für Zeitraum.
const Woche, Monat = "woche", "monat"

// Internet meldet, ob das Konto für alles gilt.
func (k *Zeitkonto) Internet() bool { return len(k.Kategorien)+len(k.Dienste) == 0 }

type Lernzeit struct {
	Ziel string    `json:"ziel"`
	Bis  time.Time `json:"bis"`
}

// Gewaehlt ist eine Auswahl aus Kategorien und Diensten.
type Gewaehlt struct {
	Kategorien []string `json:"kategorien"`
	Dienste    []string `json:"dienste"`
}

// Lernwahl legt fest, was in der Hausaufgabenzeit geht. Mit Sperren ist nur zu,
// was in Zu steht. Sonst sind Lernseiten offen und dazu, was in Offen steht.
type Lernwahl struct {
	Ziel    string   `json:"ziel"`
	Sperren bool     `json:"sperren"`
	Zu      Gewaehlt `json:"zu"`
	Offen   Gewaehlt `json:"offen"`
}

// Seite ist die Anfrageseite, die ohne Anmeldung zeigt, was für das eigene
// Gerät gesperrt ist.
type Seite struct {
	An      bool   `json:"an"`
	Name    string `json:"name"`
	Adresse string `json:"adresse"` // leer: der Server findet sie selbst
	// Umleiten schickt Geräte bei gesperrten Domains dorthin. Das klappt nur
	// bei Seiten ohne HTTPS.
	Umleiten bool `json:"umleiten"`
}

func vorgabeKinder() Kinder {
	return Kinder{Zeiten: []Zeitkonto{}, NurErlaubt: []string{}, Lernen: []Lernzeit{}, Ruhe: []Lernzeit{}, Seite: Seite{An: true, Name: "internet.home"}}
}

func (k *Kinder) pruefe(add func(string, ...any), fuer func(string, []string)) {
	ids := map[string]bool{}
	for _, x := range k.Zeiten {
		if x.ID == "" || ids[x.ID] {
			add("Zeitkonto %q: Kennung fehlt oder kommt doppelt vor", x.Name)
		}
		ids[x.ID] = true
		if len(x.Fuer) == 0 {
			add("Zeitkonto %q gilt für niemanden", x.Name)
		}
		fuer("Zeitkonto "+x.Name, x.Fuer)
		if x.Zeitraum != "" && x.Zeitraum != Woche && x.Zeitraum != Monat {
			add("Zeitkonto %q: Den Zeitraum %q gibt es nicht", x.Name, x.Zeitraum)
		}
		if x.Gesamt < 0 || x.Gesamt > 31*1440 || x.Mitnehmen < 0 || x.Mitnehmen > 1440 {
			add("Zeitkonto %q: Diese Minutenzahl ist nicht möglich", x.Name)
		}
		for _, t := range x.Tage {
			if t.Minuten < -1 || t.Minuten > 1440 {
				add("Zeitkonto %q: Am Tag sind höchstens 1440 Minuten möglich", x.Name)
			}
			if err := t.pruefe(); err != nil {
				add("Zeitkonto %q: %w", x.Name, err)
			}
		}
	}
	fuer("Nur erlaubte Seiten", k.NurErlaubt)
	for _, l := range k.Lernen {
		fuer("Hausaufgabenzeit", []string{l.Ziel})
	}
	gesehen := map[string]bool{}
	for _, l := range k.LernWahl {
		fuer("Hausaufgabenzeit", []string{l.Ziel})
		if gesehen[l.Ziel] {
			add("Hausaufgabenzeit: Für %q gibt es zwei Festlegungen", l.Ziel)
		}
		gesehen[l.Ziel] = true
	}
	for _, l := range k.Ruhe {
		fuer("Internet-Pause", []string{l.Ziel})
	}
	if Domain(k.Seite.Name) != k.Seite.Name || k.Seite.Name == "" {
		add("Der Name der Anfrageseite braucht einen Punkt, zum Beispiel internet.home")
	}
	if k.Seite.Adresse != "" {
		if ip, err := netip.ParseAddr(k.Seite.Adresse); err != nil || !ip.Is4() {
			add("Die Adresse der Anfrageseite muss eine IPv4-Adresse sein")
		}
	}
}

func (k *Kinder) entferneZiel(ziel string, ohne func([]string) []string) {
	for i := range k.Zeiten {
		k.Zeiten[i].Fuer = ohne(k.Zeiten[i].Fuer)
	}
	k.Zeiten = slices.DeleteFunc(k.Zeiten, func(x Zeitkonto) bool { return len(x.Fuer) == 0 })
	k.NurErlaubt = ohne(k.NurErlaubt)
	weg := func(x Lernzeit) bool { return x.Ziel == ziel }
	k.Lernen, k.Ruhe = slices.DeleteFunc(k.Lernen, weg), slices.DeleteFunc(k.Ruhe, weg)
	k.LernWahl = slices.DeleteFunc(k.LernWahl, func(x Lernwahl) bool { return x.Ziel == ziel })
}
