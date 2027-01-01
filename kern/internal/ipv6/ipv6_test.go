package ipv6

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

var (
	router1  = netip.MustParseAddr("fe80::1")
	router2  = netip.MustParseAddr("fe80::2")
	selbst   = netip.MustParseAddr("fe80::53")
	ula      = netip.MustParseAddr("fd00::53")
	fremdDNS = netip.MustParseAddr("fd00::1")
	mac1     = net.HardwareAddr{2, 0, 0, 0, 0, 1}
)

// baue erzeugt eine Router-Ankündigung für Tests.
func baue(flags byte, dauer uint16, optionen ...[]byte) []byte {
	b := make([]byte, 16)
	b[0], b[5] = typAnkuendigung, flags
	binary.BigEndian.PutUint16(b[6:], dauer)
	b = macOption(b, mac1)
	for _, o := range optionen {
		b = append(b, o...)
	}
	return b
}

func oDNS(sekunden uint32, l ...netip.Addr) []byte {
	b := binary.BigEndian.AppendUint32([]byte{optDNS, byte(1 + 2*len(l)), 0, 0}, sekunden)
	for _, a := range l {
		b = append(b, a.AsSlice()...)
	}
	return b
}

func TestLies(t *testing.T) {
	t.Parallel()
	domain := []byte{optDomains, 3, 0, 0, 0, 0, 0, 60, 5, 'f', 'r', 'i', 't', 'z', 3, 'b', 'o', '<', 0, 0, 0, 0, 0, 0}
	netz := append([]byte{optNetz, 4, 64, 0xc0, 0, 0, 1, 0}, make([]byte, 24)...)
	dnr := []byte{optVerschluesse, 5, 0, 1, 0, 0, 0, 60, 0, 4, 2, 'd', 'n', 0, 0, 16}
	dnr = append(append(dnr, fremdDNS.AsSlice()...), make([]byte, 40-len(dnr)-16)...)
	a, ok := lies(baue(flagWeitere, 1800, netz, oDNS(120, ula, fremdDNS), domain, dnr))
	if !ok || a.flags != flagWeitere || a.dauer != 30*time.Minute || a.mac != "02:00:00:00:00:01" || !a.netz || len(a.dns) != 3 ||
		a.dns[0].wert != ula || a.dns[1].dauer != 2*time.Minute || a.dns[2].wert != fremdDNS || a.dns[2].dauer != time.Minute ||
		len(a.domains) != 1 || a.domains[0].wert != "fritz.bo?" {
		t.Errorf("%v %+v", ok, a)
	}
	for _, b := range [][]byte{nil, {134}, baue(0, 1)[:15], baue(0, 1, []byte{25, 0, 0, 0, 0, 0, 0, 0}), baue(0, 1, []byte{25, 9, 0, 0, 0, 0, 0, 0}), anfrage(mac1)} {
		if _, ok := lies(b); ok {
			t.Errorf("angenommen: %x", b)
		}
	}
	// Die eigene Ansage macht aus dem Server nie einen Router.
	b := ansage(0xff, mac1, ula, 10*time.Minute)
	a, ok = lies(b)
	if !ok || a.dauer != 0 || a.netz || a.flags != flagVerwaltet|flagWeitere || len(a.dns) != 1 || a.dns[0].wert != ula || a.dns[0].dauer != 10*time.Minute || len(b)%8 != 0 {
		t.Errorf("%+v", a)
	}
}

func FuzzLies(f *testing.F) {
	f.Add(baue(0, 1800, oDNS(60, ula), []byte{optVerschluesse, 2, 0, 1, 0, 0, 0, 60, 0, 4, 2, 'd', 'n', 0, 255, 255}))
	f.Fuzz(func(_ *testing.T, b []byte) { lies(b) })
}

// funk ist ein Draht mit künstlicher Uhr.
type funk struct {
	mu       sync.Mutex
	post     chan paket
	zu       chan struct{}
	gesendet []sendung
	gruppe   bool
	antwort  []byte // des Routers auf eine Anfrage
}

type sendung struct {
	an   netip.Addr
	b    []byte
	zeit time.Time
}

func (f *funk) empfange() ([]byte, netip.Addr, error) {
	select {
	case p := <-f.post:
		return p.b, p.von, nil
	case <-f.zu:
		return nil, netip.Addr{}, errors.New("zu")
	}
}

func (f *funk) sende(an netip.Addr, b []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gesendet = append(f.gesendet, sendung{an, b, time.Now()})
	if b[0] == typAnfrage && f.antwort != nil {
		f.post <- paket{f.antwort, router1}
	}
	return nil
}

func (f *funk) hoereAnfragen(an bool) error { f.gruppe = an; return nil }
func (f *funk) schliesse()                  { close(f.zu) }

// ansagen liefert die eigenen Ansagen und vergisst sie.
func (f *funk) ansagen(t *testing.T) (aus []ankuendigung) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	var letzte time.Time
	for _, s := range f.gesendet {
		if s.b[0] != typAnkuendigung {
			continue
		}
		a, ok := lies(s.b)
		if !ok || a.dauer != 0 || a.netz || s.an != alleGeraete {
			t.Errorf("Ansage: %+v an %s", a, s.an)
		}
		if a.dns[0].dauer > 0 && !letzte.IsZero() && s.zeit.Sub(letzte) < ansageAbstand {
			t.Errorf("Ansagen nur %s auseinander", s.zeit.Sub(letzte))
		}
		letzte = s.zeit
		aus = append(aus, a)
	}
	f.gesendet = nil
	return aus
}

type probe struct {
	*Dienst
	f     *funk
	e     Einstellungen
	mu    sync.Mutex
	stopp func()
}

func (p *probe) stelle(e Einstellungen) { p.mu.Lock(); defer p.mu.Unlock(); p.e = e }

func spiele(t *testing.T, antwort []byte, f func(t *testing.T, p *probe)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		p := &probe{f: &funk{post: make(chan paket, 100), zu: make(chan struct{}), antwort: antwort}}
		p.Dienst = Neu(func() Einstellungen { p.mu.Lock(); defer p.mu.Unlock(); return p.e })
		p.moeglich = true
		p.anschluesse = func() []anschluss {
			return []anschluss{{"eth0", 2, net.HardwareAddr{2, 0, 0, 0, 0, 0x53}, []netip.Addr{selbst, ula, netip.MustParseAddr("192.168.1.2")}}}
		}
		p.oeffne = func(anschluss) (draht, error) { return p.f, nil }
		ctx, stopp := context.WithCancel(t.Context())
		fertig := make(chan struct{})
		go func() { p.Laufe(ctx); close(fertig) }()
		p.stopp = func() { stopp(); <-fertig }
		defer p.stopp()
		time.Sleep(time.Second)
		f(t, p)
	})
}

func (p *probe) stufe(t *testing.T, soll string) Zustand {
	t.Helper()
	z := p.Zustand()
	if z.Stufe != soll || z.Text == "" || (z.Stufe == HatLuecke || z.Stufe == Unklar && len(z.Router) > 0) != (z.Rat != "") {
		t.Fatalf("statt %s: %+v", soll, z)
	}
	return z
}

func TestStufen(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		name string
		b    []byte
		soll string
	}{
		{"fremder DNS", baue(0, 1800, oDNS(1200, fremdDNS)), HatLuecke},
		{"beide", baue(0, 1800, oDNS(1200, ula, fremdDNS)), HatLuecke},
		{"nur wir", baue(0, 1800, oDNS(1200, ula)), AllesGut},
		{"kein DNS", baue(0, 1800), AllesGut},
		{"DHCPv6", baue(flagWeitere, 1800, oDNS(1200, ula)), Unklar},
		{"DHCPv6 mit Adressen", baue(flagVerwaltet, 1800), Unklar},
		{"fremder DNS ohne Router", baue(0, 0, oDNS(1200, fremdDNS)), HatLuecke},
	} {
		t.Run(x.name, func(t *testing.T) {
			spiele(t, x.b, func(t *testing.T, p *probe) {
				z := p.stufe(t, x.soll)
				if len(z.Router) != 1 || z.Router[0].Adresse != router1 || z.Router[0].Schnittstelle != "eth0" {
					t.Errorf("%+v", z.Router)
				}
				if x.soll == HatLuecke && (!slices.Equal(z.Router[0].Fremd, []netip.Addr{fremdDNS}) || !strings.Contains(z.Text, "fd00::1")) {
					t.Errorf("%+v", z)
				}
				if a := p.f.ansagen(t); len(a) != 0 {
					t.Error("sendet Ansagen, obwohl es aus ist")
				}
			})
		})
	}
}

func TestStille(t *testing.T) {
	t.Parallel()
	spiele(t, nil, func(t *testing.T, p *probe) {
		p.stufe(t, Prueft)
		time.Sleep(time.Minute)
		// Der Server hat selbst eine private Adresse, also stimmt etwas nicht.
		if z := p.Zustand(); z.Stufe != Unklar {
			t.Errorf("%+v", z)
		}
		if n := len(p.f.gesendet); n != maxFragen {
			t.Errorf("%d Anfragen", n)
		}
		p.anschluesse = func() []anschluss { return []anschluss{{"eth0", 2, p.f.mac(), []netip.Addr{selbst}}} }
		p.stufe(t, KeinIPv6)
	})
}

func (f *funk) mac() net.HardwareAddr { return net.HardwareAddr{2, 0, 0, 0, 0, 0x53} }

func TestAblauf(t *testing.T) {
	t.Parallel()
	spiele(t, baue(0, 1800, oDNS(1200, fremdDNS)), func(t *testing.T, p *probe) {
		p.stufe(t, HatLuecke)
		// Eine Ankündigung ohne die Angabe hebt sie nicht auf, Dauer 0 schon.
		p.f.post <- paket{baue(0, 1800), router1}
		time.Sleep(time.Second)
		p.stufe(t, HatLuecke)
		p.f.post <- paket{baue(0, 1800, oDNS(0, fremdDNS)), router1}
		time.Sleep(time.Second)
		p.stufe(t, AllesGut)
		p.f.post <- paket{baue(0, 1800, oDNS(1200, fremdDNS)), router2}
		time.Sleep(time.Second)
		if z := p.stufe(t, HatLuecke); len(z.Router) != 2 {
			t.Errorf("%+v", z.Router)
		}
		time.Sleep(20 * time.Minute)
		p.stufe(t, AllesGut)
		// Nach einer Umstellung im Router zählt nur, was er jetzt sagt.
		p.f.post <- paket{baue(0, 1800, oDNS(1200, fremdDNS)), router1}
		time.Sleep(time.Second)
		p.stufe(t, HatLuecke)
		p.f.mu.Lock()
		p.f.antwort = baue(0, 1800, oDNS(1200, ula))
		p.f.mu.Unlock()
		p.Pruefe()
		time.Sleep(time.Second)
		p.stufe(t, AllesGut)
		// Nur Absender aus dem eigenen Netz zählen, und der andere Blocker ist kein Router.
		p.f.post <- paket{baue(0, 1800, oDNS(1200, fremdDNS)), netip.MustParseAddr("2001:db8::1")}
		p.f.post <- paket{ansage(0, mac1, ula, ansageGilt), router2}
		time.Sleep(time.Second)
		if z := p.stufe(t, AllesGut); len(z.Router) != 1 {
			t.Errorf("%+v", z.Router)
		}
	})
}

func TestFlut(t *testing.T) {
	t.Parallel()
	spiele(t, nil, func(t *testing.T, p *probe) {
		for i := range 60 {
			x := router1.As16()
			x[14] = byte(i)
			p.f.post <- paket{baue(0, 1800, oDNS(1200, fremdDNS, netip.AddrFrom16(x))), netip.AddrFrom16(x)}
		}
		time.Sleep(time.Second)
		if n := len(p.router); n != maxRouter {
			t.Errorf("%d Router gemerkt", n)
		}
	})
}

func TestNennen(t *testing.T) {
	t.Parallel()
	spiele(t, baue(flagWeitere, 1800, oDNS(1200, fremdDNS)), func(t *testing.T, p *probe) {
		p.stelle(Einstellungen{Nennen: true})
		time.Sleep(10 * time.Minute)
		a := p.f.ansagen(t)
		if len(a) < 5 || len(a) > 8 || a[0].dns[0].wert != ula || a[0].dns[0].dauer != ansageGilt || a[0].flags != flagWeitere {
			t.Fatalf("%d %+v", len(a), a)
		}
		z := p.stufe(t, HatLuecke)
		if !slices.Equal(z.Genannt, []netip.Addr{ula}) || len(z.Hinweise) != 2 {
			t.Errorf("%+v", z)
		}
		// Ein neues Gerät sucht Router und bekommt bald Antwort.
		p.f.post <- paket{anfrage(mac1), router2}
		p.f.post <- paket{anfrage(mac1), router2}
		time.Sleep(ansageAbstand + time.Second)
		if n := len(p.f.ansagen(t)); n != 1 || !p.f.gruppe {
			t.Errorf("%d Antworten", n)
		}
		p.stelle(Einstellungen{})
		time.Sleep(10 * time.Minute)
		if a := p.f.ansagen(t); len(a) != 1 || a[0].dns[0].dauer != 0 || p.f.gruppe || len(p.Zustand().Genannt) != 0 {
			t.Errorf("nicht zurückgenommen: %+v", a)
		}
		// Eine eingestellte Adresse gilt nur, wenn der Server sie hat.
		p.stelle(Einstellungen{Nennen: true, Adresse: fremdDNS})
		time.Sleep(time.Minute)
		if a := p.f.ansagen(t); len(a) != 0 {
			t.Errorf("nennt eine fremde Adresse: %+v", a)
		}
		p.stelle(Einstellungen{Nennen: true, Adresse: selbst})
		time.Sleep(time.Minute)
		if a := p.f.ansagen(t); len(a) == 0 || a[0].dns[0].wert != selbst {
			t.Errorf("%+v", a)
		}
		p.stopp()
		if a := p.f.ansagen(t); len(a) != 2 || a[1].dns[0].dauer != 0 {
			t.Errorf("beim Beenden: %+v", a)
		}
	})
	// Ohne IPv6 im Netz schweigt der Server.
	spiele(t, nil, func(t *testing.T, p *probe) {
		p.stelle(Einstellungen{Nennen: true})
		time.Sleep(10 * time.Minute)
		if a := p.f.ansagen(t); len(a) != 0 {
			t.Errorf("%+v", a)
		}
	})
}

func TestNennenZuZweit(t *testing.T) {
	t.Parallel()
	gemeinsam := netip.MustParseAddr("fd00::5")
	for _, mitGemeinsamer := range []bool{true, false} {
		spiele(t, baue(0, 1800), func(t *testing.T, p *probe) {
			haelt := false
			p.mu.Lock()
			p.DarfNennen = func() bool { p.mu.Lock(); defer p.mu.Unlock(); return haelt }
			if mitGemeinsamer {
				p.Gemeinsam = func() (netip.Addr, bool) { return gemeinsam, true }
			}
			p.e.Nennen = true
			p.mu.Unlock()
			time.Sleep(time.Minute)
			if a := p.f.ansagen(t); len(a) != 0 {
				t.Fatalf("nennt sich, ohne Halter zu sein: %+v", a)
			}
			setze := func(x bool) { p.mu.Lock(); haelt = x; p.mu.Unlock(); time.Sleep(time.Minute) }
			setze(true)
			a := p.f.ansagen(t)
			if len(a) != ansageAnfang || (a[0].dns[0].wert == gemeinsam) != mitGemeinsamer {
				t.Fatalf("%+v", a)
			}
			setze(false)
			a = p.f.ansagen(t)
			// Die gemeinsame Adresse nennt jetzt der andere, die eigene nimmt er zurück.
			if mitGemeinsamer && len(a) != 0 || !mitGemeinsamer && (len(a) != 1 || a[0].dns[0].dauer != 0) {
				t.Errorf("%v: %+v", mitGemeinsamer, a)
			}
		})
	}
}

func TestAnleitungen(t *testing.T) {
	t.Parallel()
	if l := anleitungen("AVM Audiovisuelles Marketing und Computersysteme GmbH"); len(l) != 1 || l[0].Router != "FRITZ!Box" {
		t.Errorf("%+v", l)
	}
	if l := anleitungen(""); len(l) != len(alleAnleitungen) {
		t.Error(len(l))
	}
	if l := anleitungen("Intel Corporate"); len(l) != 3 {
		t.Errorf("%+v", l)
	}
	for _, a := range alleAnleitungen {
		if len(a.Schritte) == 0 || !strings.HasPrefix(a.Quelle, "https://") {
			t.Errorf("%+v", a)
		}
	}
}
