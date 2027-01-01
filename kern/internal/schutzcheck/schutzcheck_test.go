package schutzcheck

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

type probe struct {
	*Dienst
	t      *testing.T
	uhr    time.Time
	macs   map[string]string
	router string
}

const (
	handy4, handy6 = "192.168.1.21", "2001:db8::21"
	macHandy       = "da:00:00:00:00:21"
	macRouter      = "00:11:22:00:00:01"
)

func aufbau(t *testing.T) *probe {
	p := &probe{Dienst: Neu(), t: t, uhr: time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC), macs: map[string]string{handy4: macHandy, handy6: macHandy, "192.168.1.1": macRouter}, router: "192.168.1.1"}
	p.Jetzt = func() time.Time { return p.uhr }
	p.MAC = func(ip netip.Addr) string { return p.macs[ip.String()] }
	p.Router = func(ip netip.Addr) bool { return ip.String() == p.router }
	return p
}

func ip(s string) netip.Addr { return netip.MustParseAddr(s) }

func (p *probe) beginne() Test {
	p.t.Helper()
	x, err := p.Beginne(ip(handy4))
	if err != nil {
		p.t.Fatal(err)
	}
	return x
}

func (p *probe) ergebnis(token string, abgerufen bool) Ergebnis {
	p.t.Helper()
	e, ok := p.Ergebnis(token, abgerufen)
	if !ok {
		p.t.Fatal("Token unbekannt")
	}
	return e
}

func (p *probe) urteil(art string) Urteil {
	return p.Urteile([]Geraet{{Kennung: "handy", Art: art, IPs: []netip.Addr{ip(handy4)}}})[0]
}

func TestAktiv(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	x := p.beginne()
	if len(x.Namen) != 4 || len(x.Token) < 26 || x.Token != strings.ToLower(x.Token) || !strings.HasSuffix(x.Namen[0], "."+Domain) {
		t.Fatalf("%+v", x)
	}
	if e := p.ergebnis(x.Token, true); !e.Laeuft || e.Urteil.Zustand != Unbekannt {
		t.Errorf("%+v", e)
	}
	// Die Seite kam über IPv4, gefragt wird über IPv6, auch mehrfach und mit
	// angehängter Heimnetz-Domain.
	for i, n := range x.Namen {
		if i == 2 {
			n += ".fritz.box"
		}
		if !p.Nimm(n, ip(handy6)) || !p.Nimm(n, ip("::ffff:"+handy4)) {
			t.Error("nicht erkannt:", n)
		}
	}
	e := p.ergebnis(x.Token, false)
	if e.Laeuft || e.Angekommen != 4 || e.UeberAnderes || e.Urteil.Zustand != Geschuetzt || !slices.Equal(e.Adressen, []string{handy6, handy4}) {
		t.Errorf("%+v", e)
	}
	if u := p.urteil("phone"); u.Zustand != Geschuetzt || !u.Test {
		t.Errorf("%+v", u)
	}

	// Ein zweiter Test: Nichts kommt an.
	p.uhr = p.uhr.Add(time.Hour)
	x = p.beginne()
	p.uhr = p.uhr.Add(9 * time.Second)
	if e = p.ergebnis(x.Token, true); !e.Laeuft {
		t.Errorf("%+v", e)
	}
	p.uhr = p.uhr.Add(time.Second)
	if e = p.ergebnis(x.Token, false); e.Urteil.Zustand != Unbekannt || e.Laeuft {
		t.Errorf("Browser hat nichts abgerufen: %+v", e)
	}
	if e = p.ergebnis(x.Token, true); e.Urteil.Zustand != Vorbei || len(e.Urteil.Rat) != 5 {
		t.Errorf("%+v", e)
	}
	p.Gefragt("handy", ip(handy4), p.uhr) // Andere Apps fragen weiter, der Browser nicht.
	if u := p.urteil("phone"); u.Zustand != Vorbei || !u.Test {
		t.Errorf("%+v", u)
	}
	p.Nimm(x.Namen[1], ip(handy4)) // Eine kommt verspätet.
	if e = p.ergebnis(x.Token, true); e.Angekommen != 1 || e.Urteil.Zustand != Vorbei || !strings.Contains(e.Urteil.Satz, "Nur 1 von 4") {
		t.Errorf("%+v", e)
	}
	p.uhr = p.uhr.Add(ablauf)
	p.Nimm(x.Namen[2], ip(handy4))
	if _, ok := p.Ergebnis(x.Token, true); ok {
		t.Error("läuft nicht ab")
	}
	p.uhr = p.uhr.Add(testGilt)
	if u := p.urteil("phone"); u.Test {
		t.Errorf("alter Test gilt noch: %+v", u)
	}
}

func TestUeberRouter(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	x := p.beginne()
	for _, n := range x.Namen {
		p.Nimm(n, ip(p.router))
	}
	if e := p.ergebnis(x.Token, true); !e.UeberAnderes || e.Urteil.Zustand != Geschuetzt || !strings.Contains(e.Urteil.Satz, "Router") {
		t.Errorf("%+v", e)
	}
}

func TestNamen(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	x := p.beginne()
	for n, soll := range map[string]bool{
		"beispiel.de": false, Domain: true, "fremd." + Domain: true, x.Token + "-9." + Domain: true, x.Token + "-." + Domain: true, "-0." + Domain: true,
		x.Token + "-0." + Domain + "x": false, "meinschutzcheck.internal": false, "": false,
	} {
		if p.Nimm(n, ip(handy4)) != soll {
			t.Errorf("%q: nicht %v", n, soll)
		}
	}
	if e := p.ergebnis(x.Token, true); e.Angekommen != 0 {
		t.Errorf("%+v", e)
	}
}

func TestGrenzen(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	erster := p.beginne()
	for range maxJeIP {
		p.uhr = p.uhr.Add(time.Second)
		p.beginne()
	}
	if _, ok := p.Ergebnis(erster.Token, true); ok || len(p.tests) != maxJeIP {
		t.Errorf("%d Tests für ein Gerät", len(p.tests))
	}
	var err error
	for i := range maxTests {
		_, err = p.Beginne(ip(fmt.Sprintf("10.0.%d.%d", i/250, i%250+1)))
	}
	if err == nil || len(p.tests) != maxTests {
		t.Errorf("%d Tests, %v", len(p.tests), err)
	}
	p.uhr = p.uhr.Add(ablauf + time.Second)
	p.beginne()
	if len(p.tests) != 1 {
		t.Errorf("%d Tests", len(p.tests))
	}
	for i := range 3 * maxGefragt {
		p.uhr = p.uhr.Add(time.Second)
		a := netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)})
		p.Gefragt(a.String(), a, p.uhr)
		p.Gesehen(a, a.String(), p.uhr)
	}
	if len(p.gefragt) > maxGefragt || len(p.frueher) > maxGefragt || len(p.da) > maxDa {
		t.Errorf("%d %d %d", len(p.gefragt), len(p.frueher), len(p.da))
	}
}

// stunden lässt die Zeit vergehen, das Gerät ist dabei da oder nicht.
func (p *probe) stunden(n int, da bool) {
	for range n {
		p.uhr = p.uhr.Add(time.Hour)
		if da {
			p.Gesehen(ip(handy4), macHandy, p.uhr)
		}
	}
}

func (p *probe) will(art string, soll Zustand, satz string) {
	p.t.Helper()
	if u := p.urteil(art); u.Zustand != soll || !strings.Contains(u.Satz, satz) || u.Rat == nil {
		p.t.Errorf("%+v statt %s, %s", u, soll, satz)
	}
}

func TestPassiv(t *testing.T) {
	t.Parallel()
	p := aufbau(t)
	p.will("phone", Unbekannt, "noch keinen ganzen Tag")
	p.stunden(20, true)
	p.will("phone", Unbekannt, "noch keinen ganzen Tag")
	p.stunden(10, true)
	p.will("phone", Vorbei, "in 24 der letzten 24 Stunden")
	p.will("print", Unbekannt, "brauchen kein Internet")

	// Es fragt über IPv6 und ist nur über IPv4 bekannt.
	p.Gefragt(handy6, ip(handy6), p.uhr)
	p.will("phone", Geschuetzt, "gerade eben")
	p.uhr = p.uhr.Add(5 * time.Hour)
	p.will("phone", Geschuetzt, "vor 5 Stunden")

	// Erst gefragt, dann einen Tag lang trotz Anwesenheit nicht mehr. Das gilt
	// auch für Geräte, von denen man es sonst nicht wüsste.
	p.stunden(25, true)
	p.will("", Vorbei, "nicht gefragt")

	// Nachts schläft es: kein Alarm.
	p.stunden(3, false)
	p.will("phone", Unbekannt, "schläft")
	p.stunden(30, false)
	p.will("phone", Unbekannt, "aus oder unterwegs")
	p.stunden(3, true) // meldet sich nur kurz, um seine Adresse zu behalten
	p.will("phone", Unbekannt, "schläft")
	p.stunden(1, true)
	p.will("phone", Vorbei, "in 4 der letzten")

	// Fragt der Router, lässt sich nichts mehr sagen.
	p.Gefragt(p.router, ip(p.router), p.uhr)
	p.will("phone", Unbekannt, "Der Router fragt")
	if u := p.Urteile([]Geraet{{Kennung: "r", IPs: []netip.Addr{ip("192.168.1.1")}}})[0]; u.Zustand != Geschuetzt {
		t.Errorf("%+v", u)
	}
	p.stunden(25, true)
	p.will("phone", Vorbei, "")
	if u := p.Urteile([]Geraet{{Kennung: "r", IPs: []netip.Addr{ip("192.168.1.1")}}})[0]; u.Zustand != Unbekannt || !strings.Contains(u.Satz, "Router") {
		t.Errorf("%+v", u)
	}
	p.Gefragt("2001:db8::99", ip("2001:db8::99"), p.uhr) // von wem, ist offen
	p.will("phone", Unbekannt, "IPv6-Adresse")
	p.macs["2001:db8::99"] = macHandy // klärt sich später
	p.will("phone", Geschuetzt, "")
}

func BenchmarkGefragt(b *testing.B) {
	d, a, z := Neu(), ip(handy4), time.Now()
	b.ReportAllocs()
	for b.Loop() {
		d.Gefragt("handy", a, z)
	}
}

func BenchmarkNimm(b *testing.B) {
	d, a := Neu(), ip(handy4)
	b.ReportAllocs()
	for b.Loop() {
		d.Nimm("www.beispiel.de", a)
	}
}
