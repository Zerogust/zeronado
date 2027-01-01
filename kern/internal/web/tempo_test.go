package web

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"

	"dnsblocker/internal/einstellungen"
)

func TestOrdneAnbieter(t *testing.T) {
	t.Parallel()
	// Großbuchstabe: eingeschaltet. Mit Stern: unverschlüsselt.
	baue := func(s string) (l []einstellungen.Anbieter) {
		for _, n := range strings.Fields(s) {
			k := strings.TrimSuffix(n, "*")
			l = append(l, einstellungen.Anbieter{Name: n, Adresse: k, An: k == strings.ToUpper(k), Klartext: n != k})
		}
		return l
	}
	w := func(a string, ms float64) tempoWert { return tempoWert{Adresse: a, Ms: ms, Ok: ms > 0} }
	for _, f := range []struct {
		name, vorher string
		werte        []tempoWert
		nachher      string
	}{
		{"schnellster nach vorn", "A B C", []tempoWert{w("A", 40), w("B", 20), w("C", 10)}, "C B A"},
		{"kleine Unterschiede zählen nicht", "A B", []tempoWert{w("A", 11), w("B", 10)}, "A B"},
		{"wenige Millisekunden zählen nicht", "A B", []tempoWert{w("A", 3), w("B", 1)}, "A B"},
		{"viele kleine Stufen", "A B C", []tempoWert{w("A", 30), w("B", 26), w("C", 22)}, "C A B"},
		{"ohne Antwort nach hinten", "A B C", []tempoWert{w("A", 0), w("B", 20), w("C", 21)}, "B C A"},
		{"alle stumm", "A B", []tempoWert{w("A", 0), w("B", 0)}, "A B"},
		{"ausgeschaltete behalten den Platz", "A x B", []tempoWert{w("A", 40), w("B", 10)}, "B x A"},
		{"unverschlüsselt bleibt hinten", "A R* B", []tempoWert{w("A", 40), w("R", 1), w("B", 10)}, "B A R*"},
		{"unverschlüsselt rückt nach hinten", "R* A", []tempoWert{w("R", 1), w("A", 40)}, "A R*"},
		{"auch wenn der verschlüsselte stumm war", "A R*", []tempoWert{w("A", 0), w("R", 1)}, "A R*"},
		{"inzwischen hinzugefügt", "A N B", []tempoWert{w("A", 40), w("B", 10)}, "B A N"},
	} {
		var ist []string
		for _, x := range ordneAnbieter(baue(f.vorher), f.werte) {
			ist = append(ist, x.Name)
		}
		if s := strings.Join(ist, " "); s != f.nachher {
			t.Errorf("%s: %s statt %s", f.name, s, f.nachher)
		}
	}
}

func TestTempoFaellig(t *testing.T) {
	t.Parallel()
	for _, f := range []struct {
		seit   time.Duration
		stunde int
		soll   bool
	}{{time.Hour, 4, false}, {24 * time.Hour, 4, true}, {24 * time.Hour, 5, false}, {31 * time.Hour, 5, true}, {19 * time.Hour, 4, false}} {
		if tempoFaellig(f.seit, f.stunde, 4) != f.soll {
			t.Errorf("%+v", f)
		}
	}
}

func TestTempoMessen(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	p.s.Ordner = t.TempDir()
	schnell := horche(t, dns.RcodeSuccess)
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	langsam := &dns.Server{PacketConn: c, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, q *dns.Msg) {
		time.Sleep(60 * time.Millisecond)
		_ = w.WriteMsg(new(dns.Msg).SetRcode(q, dns.RcodeSuccess))
	})}
	go func() { _ = langsam.ActivateAndServe() }()
	t.Cleanup(func() { _ = langsam.Shutdown() })
	setze := func(an bool) {
		t.Helper()
		if err := p.s.Kern.Aendere(func(e *einst) error {
			e.Aufloesung.NachTempo = an
			e.Aufloesung.Anbieter = []einstellungen.Anbieter{{Name: "Langsam", Adresse: c.LocalAddr().String(), An: true, Klartext: true}, {Name: "Schnell", Adresse: schnell, An: true, Klartext: true}}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	var x struct {
		Geaendert bool       `json:"geaendert"`
		Tempo     tempoStand `json:"tempo"`
	}
	setze(false)
	p.will("admin", "POST", "aufloesung/ordnen", nil, 200, &x)
	if x.Geaendert || len(x.Tempo.Werte) != 2 || !x.Tempo.Werte[0].Ok || p.s.Kern.Einstellungen().Aufloesung.Anbieter[0].Name != "Langsam" {
		t.Errorf("ausgeschaltet wird nur gemessen: %+v", x)
	}
	setze(true)
	p.will("admin", "POST", "aufloesung/ordnen", nil, 200, &x)
	if !x.Geaendert || p.s.Kern.Einstellungen().Aufloesung.Anbieter[0].Name != "Schnell" {
		t.Errorf("nicht geordnet: %+v", x)
	}
	if v := p.s.Kern.Verlauf(); len(v) == 0 || v[0].Wer != "Automatisch" {
		t.Errorf("fehlt im Verlauf: %+v", v)
	}
	p.will("admin", "POST", "aufloesung/ordnen", nil, 200, &x)
	if x.Geaendert {
		t.Error("ohne Grund noch einmal geordnet")
	}
	// Nach einem Neustart ist die Messung noch da.
	p.s.tempo.gelesen, p.s.tempo.stand = false, tempoStand{}
	if y := p.s.tempoLetzte(); len(y.Werte) != 2 || y.Zeit.IsZero() {
		t.Errorf("nicht gespeichert: %+v", y)
	}
}
