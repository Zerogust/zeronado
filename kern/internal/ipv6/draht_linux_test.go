package ipv6

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestEchtesNetz sendet nur in einem eigenen Network-Namespace, nie ins
// wirkliche Netz. Ohne Namespaces oder ip(8) entfällt der Test.
func TestEchtesNetz(t *testing.T) {
	if os.Getenv("IPV6_NAMENSRAUM") == "" {
		c := exec.Command(os.Args[0], "-test.run=^TestEchtesNetz$", "-test.v")
		c.Env = append(os.Environ(), "IPV6_NAMENSRAUM=1")
		c.SysProcAttr = &syscall.SysProcAttr{
			Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWNET,
			UidMappings: []syscall.SysProcIDMap{{HostID: os.Getuid(), Size: 1}},
			GidMappings: []syscall.SysProcIDMap{{HostID: os.Getgid(), Size: 1}},
		}
		aus, err := c.CombinedOutput()
		if _, lief := err.(*exec.ExitError); err != nil && !lief {
			t.Skipf("keine Namespaces: %v", err)
		}
		if strings.Contains(string(aus), "--- SKIP") {
			t.Skipf("%s", aus)
		}
		if err != nil {
			t.Fatalf("%v\n%s", err, aus)
		}
		t.Logf("%s", aus)
		return
	}
	if l, err := net.Interfaces(); err != nil || len(l) > 1 {
		t.Fatalf("kein leerer Namensraum: %v %v", l, err)
	}
	ip := func(b string) string {
		t.Helper()
		aus, err := exec.Command("ip", strings.Fields(b)...).CombinedOutput()
		if err != nil {
			t.Skipf("ip %s: %v %s", b, err, aus)
		}
		return string(aus)
	}
	ip("link add v1 type veth peer name v2")
	for _, n := range []string{"v1", "v2"} {
		// v2 ist zugleich das Gerät, das auf Ankündigungen hört.
		if err := os.WriteFile("/proc/sys/net/ipv6/conf/"+n+"/accept_ra", []byte(map[string]string{"v1": "0", "v2": "2"}[n]), 0); err != nil {
			t.Skip(err)
		}
		ip("link set " + n + " up")
	}
	ip("addr add fd00::53/64 dev v1 nodad")
	time.Sleep(3 * time.Second) // bis die fe80-Adressen geprüft sind

	finde := func(name string) anschluss {
		t.Helper()
		l := anschluesse()
		i := slices.IndexFunc(l, func(a anschluss) bool { return a.name == name })
		if i < 0 {
			t.Fatalf("%s fehlt: %+v", name, l)
		}
		return l[i]
	}
	router, err := oeffneDraht(finde("v2"))
	if err != nil {
		t.Fatal(err)
	}
	if err := router.hoereAnfragen(true); err != nil {
		t.Fatal(err)
	}
	post := make(chan paket, 100)
	go func() {
		for {
			b, von, err := router.empfange()
			if err != nil {
				return
			}
			post <- paket{b, von}
		}
	}()
	warte := func(was string, passt func(paket) bool) {
		t.Helper()
		for ende := time.After(10 * time.Second); ; {
			select {
			case p := <-post:
				if passt(p) {
					return
				}
			case <-ende:
				t.Fatalf("kommt nicht: %s", was)
			}
		}
	}

	e := make(chan Einstellungen, 1)
	jetzt := Einstellungen{}
	d := Neu(func() Einstellungen {
		select {
		case jetzt = <-e:
		default:
		}
		return jetzt
	})
	d.anschluesse = func() []anschluss { return []anschluss{finde("v1")} }
	ctx, stopp := context.WithCancel(t.Context())
	fertig := make(chan struct{})
	go func() { d.Laufe(ctx); close(fertig) }()

	warte("Anfrage", func(p paket) bool { return p.b[0] == typAnfrage && p.von.IsLinkLocalUnicast() })
	stufe := func(soll string) {
		t.Helper()
		time.Sleep(300 * time.Millisecond)
		if z := d.Zustand(); z.Stufe != soll {
			t.Fatalf("statt %s: %+v", soll, z)
		}
	}
	mac := finde("v2").mac
	fremd := func(dauer time.Duration) []byte {
		b := ansage(0, mac, netip.MustParseAddr("fd00::1"), dauer)
		b[6], b[7] = 7, 8 // ein echter Router
		return b
	}
	// Von weiter weg darf niemand mitreden.
	sprung := func(n int) {
		t.Helper()
		var f error
		err := router.(*steckdose).r.Control(func(fd uintptr) {
			f = unix.SetsockoptInt(int(fd), unix.IPPROTO_IPV6, unix.IPV6_MULTICAST_HOPS, n)
		})
		if err := errors.Join(err, f); err != nil {
			t.Fatal(err)
		}
	}
	sprung(64)
	if err := router.sende(alleGeraete, fremd(time.Hour)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if z := d.Zustand(); len(z.Router) != 0 {
		t.Errorf("Ankündigung aus der Ferne angenommen: %+v", z)
	}
	sprung(255)
	if err := router.sende(alleGeraete, fremd(time.Hour)); err != nil {
		t.Fatal(err)
	}
	stufe(HatLuecke)
	if err := router.sende(alleGeraete, fremd(0)); err != nil {
		t.Fatal(err)
	}
	stufe(AllesGut)

	unsere := func(dauer time.Duration) func(paket) bool {
		return func(p paket) bool {
			a, ok := lies(p.b)
			return ok && a.dauer == 0 && len(a.dns) == 1 && a.dns[0].wert == ula && a.dns[0].dauer == dauer
		}
	}
	e <- Einstellungen{Nennen: true}
	warte("Ansage", unsere(ansageGilt))
	if r := ip("-6 route show default dev v2"); r != "" {
		t.Errorf("Geräte halten den Blocker für einen Router: %s", r)
	}
	// Ein Gerät, das neu dazukommt, fragt nach Routern.
	time.Sleep(ansageAbstand)
	if err := router.sende(alleRouter, anfrage(mac)); err != nil {
		t.Fatal(err)
	}
	warte("Antwort auf eine Anfrage", unsere(ansageGilt))
	stopp()
	warte("Rücknahme", unsere(0))
	<-fertig

	// Gegenprobe: Mit Router Lifetime entstünde wirklich eine Route.
	a, err := oeffneDraht(finde("v1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.sende(alleGeraete, fremd(time.Hour)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if r := ip("-6 route show default dev v2"); r == "" {
		t.Error("Gegenprobe ohne Wirkung")
	}
	a.schliesse()
	router.schliesse()
}
