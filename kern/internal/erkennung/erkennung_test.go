package erkennung

import (
	"io"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"dnsblocker/internal/dhcp"
	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
)

func TestErkennung(t *testing.T) {
	t.Parallel()
	e := einstellungen.Vorgabe()
	d := Oeffne(t.TempDir(), func() *einstellungen.Einstellungen { return e })
	ip := func(n string) netip.Addr { return netip.MustParseAddr("192.168.1." + n) }
	d.Vergaben = func() []dhcp.Vergabe {
		return []dhcp.Vergabe{
			{MAC: "00:09:bf:00:00:01", IP: ip("10")},
			{MAC: "da:00:00:00:00:02", IP: ip("11"), Name: "Mias-iPad"},
			{MAC: "00:11:22:00:00:03", IP: ip("12"), Klasse: "android-dhcp-15"},
		}
	}
	d.Hersteller = func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("# x\n00:09:BF         \tNintendo    \tNintendo Co., Ltd.\n70:B3:D5:00:00:00/36\tKlein\tKleine Firma\n")), nil
	}
	d.frische()
	frage := func(n, domain string, mal int) {
		for range mal {
			d.Nimm(dnsdienst.Eintrag{Zeit: time.Now(), IP: ip(n), Domain: domain})
		}
	}
	frage("20", "lgtvsdp.com", 1)
	frage("20", "www.example.org", 50)
	frage("21", "app.roborock.com", 5) // die App auf dem Handy, nicht der Roboter
	frage("21", "www.example.org", 50)
	frage("22", "eu.roborock.com", 30)
	for n, soll := range map[string]string{"10": "game", "11": "tablet", "12": "phone", "20": "tv", "21": "", "22": "robo", "99": ""} {
		if a := d.Art(ip(n)); a != soll {
			t.Errorf("%s: %q statt %q, %+v", n, a, soll, d.Zu(ip(n)))
		}
	}
	if h := d.Zu(ip("11")).Hersteller; !strings.HasPrefix(h, "Zufällige") {
		t.Errorf("Hersteller %q", h)
	}
	if h := d.herstellerZu("70:b3:d5:00:01:23"); h != "Kleine Firma" {
		t.Errorf("Hersteller %q", h)
	}
	d.sichere()
	if _, err := os.Stat(d.datei); err != nil {
		t.Error(err)
	}
	e.Erkennung.An = false
	if d.Art(ip("10")) != "" {
		t.Error("ausgeschaltet und trotzdem aktiv")
	}
}

func TestARP(t *testing.T) {
	t.Parallel()
	m := liesARP(strings.NewReader("IP address HW type Flags HW address Mask Device\n192.168.1.5 0x1 0x2 AA:bb:cc:00:11:22 * eth0\n192.168.1.6 0x1 0x0 00:00:00:00:00:00 * eth0\n"))
	if len(m) != 1 || m[netip.MustParseAddr("192.168.1.5")] != "aa:bb:cc:00:11:22" {
		t.Errorf("%v", m)
	}
}
