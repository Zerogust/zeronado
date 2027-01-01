package dnsdienst

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/semihalev/sdns/middleware"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/listen"
	"dnsblocker/internal/regeln"
)

// TestAbgabe: Unter Linux läuft die Kette zuerst auf der Goroutine, die den Port
// liest. Wer dort auf das Netz wartet, hält alle anderen Anfragen auf.
func TestAbgabe(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0") // antwortet nie
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	stumm := pc.LocalAddr().String()
	e := einstellungen.Vorgabe()
	e.DNS.Weiter = []einstellungen.Weiter{{Domain: "fritz.box", Adresse: stumm}}
	e.DNS.Namen = []einstellungen.Name{{Name: "wiki", Ziel: "wiki.example"}, {Name: "nas", Ziel: "192.168.1.5"}}
	e.DNS.SafeSearch, e.DNS.OhneIPv6 = []string{"alle"}, true
	z := zustand(t)
	z.Store(regeln.Neu(e, listen.NeuerIndex(len(e.Listen)), nil))
	for _, f := range []struct {
		name string
		typ  uint16
		gibt bool // gibt ab
	}{
		{"nas.fritz.box.", dns.TypeA, true},
		{"nas.fritz.box.", dns.TypeAAAA, true}, // nicht als „IPv6 aus“ beantworten
		{"www.google.de.", dns.TypeA, true},
		{"wiki.", dns.TypeA, true},
		{"erlaubt.example.", dns.TypeA, true}, // alles dahinter kann warten
		{"nas.", dns.TypeA, false},
		{"irgendwas.example.", dns.TypeAAAA, false},
	} {
		p := NeuesProtokoll(4)
		weiter := false
		ch := middleware.NewChain([]middleware.Handler{&Wache{Zustand: z, Protokoll: p, Jetzt: time.Now, selbst: stumm},
			middleware.HandlerFunc(func(context.Context, *middleware.Chain) { weiter = true })})
		l := new(leitung)
		ch.Reset(l, new(dns.Msg).SetQuestion(f.name, f.typ))
		ch.SetInlineOnly()
		start := time.Now()
		ch.Next(context.Background())
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Errorf("%s: %v gewartet", f.name, d)
		}
		if n := len(p.Letzte(9, 0, nil)); ch.Handoff() != f.gibt || (l.zahl == 0) != f.gibt || (n == 0) != f.gibt || weiter {
			t.Errorf("%s: abgegeben %v, %d Antworten, %d Einträge, weitergereicht %v", f.name, ch.Handoff(), l.zahl, n, weiter)
		}
	}
}
