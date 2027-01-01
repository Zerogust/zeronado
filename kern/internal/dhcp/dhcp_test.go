package dhcp

import (
	"fmt"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"

	"dnsblocker/internal/einstellungen"
)

type stand struct {
	t     *testing.T
	d     *Dienst
	e     *einstellungen.Einstellungen
	jetzt time.Time
	s     Schnittstelle
}

func bau(t *testing.T) *stand {
	x := &stand{t: t, e: einstellungen.Vorgabe(), jetzt: time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC), s: Schnittstelle{"eth0", []netip.Prefix{netip.MustParsePrefix("192.168.1.2/24")}}}
	x.e.Netze = []einstellungen.Netz{
		{ID: "heim", Name: "Heim", Bereich: "192.168.1.0/24", DHCP: &einstellungen.DHCP{An: true, Von: "192.168.1.100", Bis: "192.168.1.103", Gateway: "192.168.1.1", Stunden: 24}},
		{ID: "gast", Name: "Gast", Bereich: "10.0.20.0/24", VLAN: 20, DHCP: &einstellungen.DHCP{An: true, Von: "10.0.20.10", Bis: "10.0.20.20", Gateway: "10.0.20.1", Stunden: 2}},
		{ID: "aus", Name: "Aus", Bereich: "10.0.30.0/24", DHCP: &einstellungen.DHCP{Von: "10.0.30.10", Bis: "10.0.30.20", Stunden: 2}},
	}
	x.e.Geraete = []einstellungen.Geraet{
		{ID: "fest", Name: "Drucker", MAC: mac(9).String(), IPs: []string{"192.168.1.50"}},
		{ID: "ohne", Name: "Alt", IPs: []string{"192.168.1.100"}},
	}
	if err := x.e.Pruefe(); err != nil {
		t.Fatal(err)
	}
	d, err := Oeffne(t.TempDir(), func() *einstellungen.Einstellungen { return x.e })
	if err != nil {
		t.Fatal(err)
	}
	d.Jetzt = func() time.Time { return x.jetzt }
	x.d = d
	return x
}

func mac(n byte) net.HardwareAddr { return net.HardwareAddr{2, 0, 0, 0, 0, n} }

func (x *stand) frag(art dhcpv4.MessageType, n byte, m ...dhcpv4.Modifier) *dhcpv4.DHCPv4 {
	x.t.Helper()
	f, err := dhcpv4.New(append([]dhcpv4.Modifier{dhcpv4.WithHwAddr(mac(n)), dhcpv4.WithMessageType(art)}, m...)...)
	if err != nil {
		x.t.Fatal(err)
	}
	return x.d.antworte(f, x.s)
}

func will(ip string) dhcpv4.Modifier {
	return dhcpv4.WithOption(dhcpv4.OptRequestedIPAddress(net.ParseIP(ip)))
}

// hole durchläuft die ganze Vergabe und liefert die Adresse.
func (x *stand) hole(n byte, m ...dhcpv4.Modifier) string {
	x.t.Helper()
	a := x.frag(dhcpv4.MessageTypeDiscover, n, m...)
	if a == nil {
		return ""
	}
	if a.MessageType() != dhcpv4.MessageTypeOffer {
		x.t.Fatalf("statt Angebot: %s", a.MessageType())
	}
	b := x.frag(dhcpv4.MessageTypeRequest, n, append(m, will(a.YourIPAddr.String()), dhcpv4.WithOption(dhcpv4.OptServerIdentifier(a.ServerIdentifier())))...)
	if b == nil || b.MessageType() != dhcpv4.MessageTypeAck || !b.YourIPAddr.Equal(a.YourIPAddr) {
		x.t.Fatalf("statt Zusage: %v", b)
	}
	return b.YourIPAddr.String()
}

func TestVergabe(t *testing.T) {
	x := bau(t)
	a := x.frag(dhcpv4.MessageTypeDiscover, 1)
	if got := fmt.Sprint(a.YourIPAddr, a.Router(), a.DNS(), net.IP(a.SubnetMask()), a.IPAddressLeaseTime(0)); got != "192.168.1.101 [192.168.1.1] [192.168.1.2] 255.255.255.0 24h0m0s" {
		t.Errorf("Angebot: %s", got)
	}
	for i, soll := range map[byte]string{1: "192.168.1.101", 9: "192.168.1.50"} {
		if ip := x.hole(i); ip != soll {
			t.Errorf("Gerät %d bekommt %s statt %s", i, ip, soll)
		}
	}
	x.hole(2)
	x.hole(3)
	if ip := x.hole(4); ip != "" {
		t.Errorf("Bereich voll, trotzdem %s", ip)
	}
	// Nach Ablauf bekommt ein neues Gerät die älteste Adresse, ein bekanntes seine.
	x.jetzt = x.jetzt.Add(25 * time.Hour)
	if ip := x.hole(1); ip != "192.168.1.101" {
		t.Errorf("wechselt grundlos zu %s", ip)
	}
	if ip := x.hole(4); ip != "192.168.1.102" && ip != "192.168.1.103" {
		t.Errorf("abgelaufene Adresse nicht wieder vergeben: %q", ip)
	}
}

func TestNeustartUndFremde(t *testing.T) {
	x := bau(t)
	x.hole(1, dhcpv4.WithOption(dhcpv4.OptHostName("Mias<b>Handy")))
	neu, err := Oeffne(x.d.datei[:len(x.d.datei)-len("dhcp.json")], x.d.Einstellungen)
	if err != nil {
		t.Fatal(err)
	}
	neu.Jetzt = x.d.Jetzt
	if v := neu.Vergaben(); len(v) != 1 || v[0].IP.String() != "192.168.1.101" || v[0].Name != "MiasbHandy" {
		t.Errorf("nach dem Neustart: %+v", v)
	}
	// Eine Adresse, die einem anderen gehört oder nicht hierher passt.
	for _, ip := range []string{"192.168.1.101", "192.168.1.50", "192.168.1.1", "192.168.1.2", "172.16.0.9"} {
		if a := x.frag(dhcpv4.MessageTypeRequest, 2, will(ip)); a == nil || a.MessageType() != dhcpv4.MessageTypeNak {
			t.Errorf("%s: %v", ip, a)
		}
	}
	// Entscheidet sich das Gerät für einen anderen Server, bleibt dieser still.
	if a := x.frag(dhcpv4.MessageTypeRequest, 2, will("192.168.1.102"), dhcpv4.WithOption(dhcpv4.OptServerIdentifier(net.IPv4(192, 168, 1, 1)))); a != nil {
		t.Errorf("mischt sich ein: %v", a)
	}
}

func TestBelegtUndFreigegeben(t *testing.T) {
	x := bau(t)
	x.hole(1)
	// Ein fremdes Gerät kann keine Adresse sperren, die es nicht hat.
	x.frag(dhcpv4.MessageTypeDecline, 2, will("192.168.1.102"))
	if ip := x.hole(2); ip != "192.168.1.102" {
		t.Errorf("fremde Sperre wirkt: %s", ip)
	}
	x.frag(dhcpv4.MessageTypeDecline, 1, will("192.168.1.101"))
	if ip := x.hole(1); ip != "192.168.1.103" {
		t.Errorf("belegte Adresse erneut vergeben: %s", ip)
	}
}

func TestNetzwahl(t *testing.T) {
	x := bau(t)
	relay := dhcpv4.WithGatewayIP(net.IPv4(10, 0, 20, 1))
	if ip := x.hole(1, relay); ip != "10.0.20.10" {
		t.Errorf("über das Relay: %s", ip)
	}
	if a := x.frag(dhcpv4.MessageTypeDiscover, 1, dhcpv4.WithGatewayIP(net.IPv4(10, 0, 30, 1))); a != nil {
		t.Errorf("antwortet in einem ausgeschalteten Netz: %v", a)
	}
	x.s.Adressen = []netip.Prefix{netip.MustParsePrefix("172.16.0.2/24")}
	if a := x.frag(dhcpv4.MessageTypeDiscover, 2); a != nil {
		t.Errorf("antwortet in einem unbekannten Netz: %v", a)
	}
}
