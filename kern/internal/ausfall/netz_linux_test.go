package ausfall

import (
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestEchtesNetz trägt echte Adressen ein, aber nur in einem eigenen
// Network-Namespace. Am Rechner selbst ändert sich nichts. Erlaubt das System
// keine Namespaces oder fehlt ip(8), entfällt der Test.
func TestEchtesNetz(t *testing.T) {
	if os.Getenv("AUSFALL_NAMENSRAUM") == "" {
		c := exec.Command(os.Args[0], "-test.run=^TestEchtesNetz$", "-test.v")
		c.Env = append(os.Environ(), "AUSFALL_NAMENSRAUM=1")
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
		return
	}
	// Ohne eigenen Namensraum gäbe es hier mehr als die Schleife.
	if l, err := net.Interfaces(); err != nil || len(l) > 1 {
		t.Fatalf("kein leerer Namensraum: %v %v", l, err)
	}
	for _, b := range []string{
		"link add v1 type veth peer name v2", "link set v1 up", "link set v2 up",
		"addr add 192.168.1.2/24 dev v1", "addr add 192.168.1.3/24 dev v2",
		"addr add fd00::2/64 dev v1 nodad", "addr add fd00::3/64 dev v2 nodad",
	} {
		if aus, err := exec.Command("ip", strings.Fields(b)...).CombinedOutput(); err != nil {
			t.Skipf("ip %s: %v %s", b, err, aus)
		}
	}
	v6 := netip.MustParseAddr("fd00::5")
	beide := []netip.Addr{vip, v6}
	a, err := oeffneNetz("v1", beide)
	if err != nil {
		t.Fatal(err)
	}
	b, err := oeffneNetz("v2", beide)
	if err != nil {
		t.Fatal(err)
	}
	l := a.(linux)
	// Beide Enden liegen hier im selben Namensraum, b soll a als fremd sehen.
	fremd := b.(linux)
	fremd.eigene = []string{fremd.i.HardwareAddr.String()}
	b = fremd
	da := func(x netip.Addr) bool {
		t.Helper()
		da, fest, err := l.vorhanden(x)
		if err != nil || fest {
			t.Fatalf("%s: fest %v, %v", x, fest, err)
		}
		return da
	}
	vergeben := func(n netz, x netip.Addr) string {
		t.Helper()
		m, err := n.vergeben(t.Context(), x)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	for _, x := range beide {
		if m := vergeben(b, x); m != "" {
			t.Errorf("%s: %s antwortet vorher", x, m)
		}
		for range 2 { // eintragen und verlängern
			if err := a.setze(x, 2*time.Second); err != nil {
				t.Fatal(err)
			}
		}
		if !da(x) || a.melde(x) != nil {
			t.Errorf("%s fehlt", x)
		}
		if m := vergeben(b, x); m != l.i.HardwareAddr.String() {
			t.Errorf("%s: gefunden %q", x, m)
		}
		if m := vergeben(a, x); m != "" {
			t.Errorf("%s: findet sich selbst als %s", x, m)
		}
		if err := a.nimm(x); err != nil || da(x) {
			t.Errorf("%s bleibt: %v", x, err)
		}
		if err := a.nimm(x); err != nil {
			t.Errorf("zweites Entfernen: %v", err)
		}
		// Nach einem Absturz verlängert niemand mehr.
		if err := a.setze(x, 2*time.Second); err != nil {
			t.Fatal(err)
		}
		time.Sleep(1200 * time.Millisecond)
		if err := a.setze(x, 2*time.Second); err != nil {
			t.Fatal(err)
		}
		time.Sleep(1200 * time.Millisecond)
		if !da(x) {
			t.Errorf("%s nicht verlängert", x)
		}
		time.Sleep(3 * time.Second)
		if da(x) {
			t.Errorf("%s läuft nicht ab", x)
		}
		// Reste räumt der nächste Start weg, eigene Adressen nicht.
		if err := a.setze(x, time.Minute); err != nil {
			t.Fatal(err)
		}
		if _, err := oeffneNetz("v1", beide); err != nil || da(x) {
			t.Errorf("%s: Rest bleibt: %v", x, err)
		}
	}
	if _, err := oeffneNetz("v1", []netip.Addr{netip.MustParseAddr("192.168.1.2")}); err == nil {
		t.Error("eigene Adresse angenommen")
	}
	if unix.Getuid() != 0 {
		t.Error("nicht im eigenen Namensraum")
	}
}
