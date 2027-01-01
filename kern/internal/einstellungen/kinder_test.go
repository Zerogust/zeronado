package einstellungen

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// mitTagen baut eine vollständige Datei, in der jeder Wochentag gleich ist.
func mitTagen(t *testing.T, tag string) []byte {
	t.Helper()
	roh, err := json.Marshal(Vorgabe())
	if err != nil {
		t.Fatal(err)
	}
	k := `{"id":"v","name":"Videos","fuer":["g:kinder"],"kategorien":["Streaming"],"dienste":[],"ausnahmen":[],"gemeinsam":false,"tage":[` + strings.TrimSuffix(strings.Repeat(tag+",", 7), ",") + `],"an":true}`
	neu := strings.Replace(string(roh), `"zeiten":[]`, `"zeiten":[`+k+`]`, 1)
	if neu == string(roh) {
		t.Fatal("Zeitkonto nicht eingesetzt")
	}
	return []byte(neu)
}

// Dateien aus der Zeit mit nur einem Fenster bleiben gültig und werden ohne
// neue Felder wieder geschrieben. Das versteht auch ein älterer Nebenserver.
func TestAlteZeitfenster(t *testing.T) {
	for tag, soll := range map[string][]Fenster{
		`{"minuten":60,"von":"","bis":""}`:           nil,
		`{"minuten":60,"von":"14:00","bis":"20:00"}`: {{"14:00", "20:00"}},
		`{"minuten":-1,"von":"14:00","bis":""}`:      {{"14:00", ""}},
		`{"minuten":0,"von":"","bis":"20:00"}`:       {{"", "20:00"}},
		`{"minuten":60}`:                             nil,
	} {
		e, err := Lies(mitTagen(t, tag))
		if err != nil {
			t.Errorf("%s: %v", tag, err)
			continue
		}
		if ist := e.Kinder.Zeiten[0].Tage[6].Fenster(); !reflect.DeepEqual(ist, soll) {
			t.Errorf("%s: %v", tag, ist)
		}
		roh, _ := json.Marshal(e)
		if strings.Contains(string(roh), "weitere") {
			t.Errorf("%s: neues Feld ohne Not geschrieben", tag)
		}
		if zwei, err := Lies(roh); err != nil || !reflect.DeepEqual(zwei.Kinder, e.Kinder) {
			t.Errorf("%s: nach dem Schreiben anders, %v", tag, err)
		}
	}
}

func TestMehrereZeitfenster(t *testing.T) {
	e, err := Lies(mitTagen(t, `{"minuten":60,"von":"15:00","bis":"19:00","weitere":[{"von":"07:00","bis":"08:00"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	roh, _ := json.Marshal(e)
	if e, err = Lies(roh); err != nil {
		t.Fatal(err)
	}
	if ist := e.Kinder.Zeiten[0].Tage[0].Fenster(); !reflect.DeepEqual(ist, []Fenster{{"07:00", "08:00"}, {"15:00", "19:00"}}) {
		t.Errorf("%v", ist)
	}
	fenster := func(n int) string {
		var l []string
		for i := range n {
			l = append(l, fmt.Sprintf(`{"von":"0%d:00","bis":"0%d:30"}`, i, i))
		}
		return strings.Join(l, ",")
	}
	for _, f := range []struct{ rest, fehler string }{
		{`"von":"07:00","bis":"08:00","weitere":[{"von":"08:00","bis":"09:00"}]`, ""}, // direkt aneinander
		{`"von":"","bis":"08:00","weitere":[{"von":"20:00","bis":""}]`, ""},
		{`"von":"12:00","bis":"13:00","weitere":[` + fenster(5) + `]`, ""},
		{`"von":"12:00","bis":"13:00","weitere":[` + fenster(6) + `]`, "höchstens 6"},
		{`"von":"07:00","bis":"08:01","weitere":[{"von":"08:00","bis":"09:00"}]`, "überschneiden"},
		{`"von":"15:00","bis":"","weitere":[{"von":"18:00","bis":"19:00"}]`, "überschneiden"},
		{`"von":"","bis":"","weitere":[{"von":"18:00","bis":"19:00"}]`, "überschneiden"},
		{`"von":"07:00","bis":"08:00","weitere":[{"von":"","bis":""}]`, "überschneiden"},
		{`"von":"22:00","bis":"02:00"`, "Anfang"},
		{`"von":"07:00","bis":"08:00","weitere":[{"von":"12:00","bis":"12:00"}]`, "Anfang"},
		{`"von":"07:00","bis":"08:00","weitere":[{"von":"25:00","bis":""}]`, "25:00"},
		{`"von":"07:00","bis":"08:00","weitere":[{"von":"09:00","ende":"10:00"}]`, "unknown field"},
	} {
		_, err := Lies(mitTagen(t, `{"minuten":60,`+f.rest+`}`))
		if (err == nil) != (f.fehler == "") || err != nil && !strings.Contains(err.Error(), f.fehler) {
			t.Errorf("%s: %v", f.rest, err)
		}
	}
}
