package router

import (
	"slices"
	"strings"
	"testing"
)

func TestPassend(t *testing.T) {
	for h, soll := range map[string][]string{
		"AVM Audiovisuelles Marketing und Computersysteme GmbH": {"fritzbox"},
		"TP-Link Systems Inc": {"omada", "archer", "deco"},
		"Ubiquiti Inc":        {"unifi"},
		"Routerboard.com":     {"mikrotik"},
		"Irgendwer GmbH":      {},
		"":                    {},
	} {
		if l := Passend(h); !slices.Equal(l, soll) {
			t.Errorf("%q: %v", h, l)
		}
	}
}

func TestAnleitungen(t *testing.T) {
	ids := map[string]bool{}
	for _, a := range Alle {
		if a.ID == "" || a.Name == "" || ids[a.ID] || len(a.Schritte) == 0 || a.Abfangen == nil || a.Quellen == nil {
			t.Errorf("%q ist unvollständig oder doppelt", a.ID)
		}
		ids[a.ID] = true
		for _, q := range a.Quellen {
			if !strings.HasPrefix(q, "https://") {
				t.Errorf("%s: Quelle %q", a.ID, q)
			}
		}
	}
	if Alle[len(Alle)-1].ID != "andere" {
		t.Error("der allgemeine Weg steht nicht am Ende")
	}
}
