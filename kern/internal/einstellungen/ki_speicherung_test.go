package einstellungen

import (
	"encoding/json"
	"strings"
	"testing"
)

// Anbieter, die Fragen aufheben, sind ab Werk ausgeschlossen. Das gilt auch
// für Dateien, in denen noch die frühere Vorgabe steht.
func TestSpeicherungAbWerkVerboten(t *testing.T) {
	t.Parallel()
	roh, err := json.Marshal(Vorgabe())
	if err != nil {
		t.Fatal(err)
	}
	const feld = "\"speicherung_erlaubt\":"
	if strings.Count(string(roh), feld+"false") != 1 {
		t.Fatal("ab Werk erlaubt")
	}
	for neu, soll := range map[string]bool{"\"ohne_speicherung\":false": false, "\"ohne_speicherung\":true": false, feld + "true": true} {
		e, err := Lies([]byte(strings.Replace(string(roh), feld+"false", neu, 1)))
		if err != nil {
			t.Fatal(err)
		}
		if e.KI.SpeicherungErlaubt != soll || e.KI.Frueher != nil {
			t.Errorf("%s: %+v", neu, e.KI)
		}
	}
}
