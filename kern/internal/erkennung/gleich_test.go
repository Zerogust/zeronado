package erkennung

import (
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"dnsblocker/internal/dhcp"
	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
)

// meldung baut einen Eintrag so, wie ihn der Kernel liefert.
func meldung(typ uint16, ip, mac string, zustand uint16, flags byte) []byte {
	ne := binary.NativeEndian
	attr := func(b []byte, typ uint16, wert []byte) []byte {
		b = ne.AppendUint16(b, uint16(4+len(wert)))
		b = append(ne.AppendUint16(b, typ), wert...)
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
		return b
	}
	x := ne.AppendUint32(make([]byte, 4), 2) // Familie, Schnittstelle
	x = append(ne.AppendUint16(x, zustand), flags, 1)
	x = attr(x, 1, netip.MustParseAddr(ip).AsSlice())
	if mac != "" {
		h, _ := net.ParseMAC(mac)
		x = attr(x, 2, h)
	}
	x = attr(x, 3, make([]byte, 16)) // NDA_CACHEINFO
	b := ne.AppendUint32(nil, uint32(16+len(x)))
	b = ne.AppendUint16(b, typ)
	return append(append(b, make([]byte, 10)...), x...)
}

func TestNetlink(t *testing.T) {
	t.Parallel()
	const m1, m2 = "aa:bb:cc:00:11:22", "da:bb:cc:00:11:33"
	var b []byte
	for _, x := range [][]byte{
		meldung(28, "2001:db8::5", m1, 0x02, 0),
		meldung(28, "fe80::1", m2, 0x04, 0x80),
		meldung(28, "192.168.1.5", m1, 0x08, 0),
		meldung(28, "2001:db8::6", "", 0x20, 0),   // unbeantwortet
		meldung(28, "ff02::1", m1, 0x40, 0),       // Sammeladresse
		meldung(28, "2001:db8::7", m1, 0x80, 0),   // fest eingetragen
		meldung(24, "2001:db8::8", m1, 0x02, 0),   // etwas anderes
		meldung(28, "2001:db8::9", m2, 0x10, 0),   // wird gerade geprüft
		meldung(3, "2001:db8::10", m1, 0x02, 0)} { // NLMSG_DONE
		b = append(b, x...)
	}
	soll := []nachbar{
		{netip.MustParseAddr("2001:db8::5"), m1, true, false}, {netip.MustParseAddr("fe80::1"), m2, false, true},
		{netip.MustParseAddr("192.168.1.5"), m1, false, false}, {netip.MustParseAddr("2001:db8::9"), m2, false, false},
	}
	ist := liesNetlink(b)
	if len(ist) != len(soll) {
		t.Fatalf("%+v", ist)
	}
	for i := range soll {
		if ist[i] != soll[i] {
			t.Errorf("%+v statt %+v", ist[i], soll[i])
		}
	}
	for i := range b { // Abgeschnittenes darf nur weniger ergeben.
		if n := len(liesNetlink(b[:i])); n > len(soll) {
			t.Errorf("%d Einträge aus %d Bytes", n, i)
		}
	}
}

func FuzzNetlink(f *testing.F) {
	f.Add(meldung(28, "2001:db8::5", "aa:bb:cc:00:11:22", 2, 0))
	f.Fuzz(func(_ *testing.T, b []byte) { liesNetlink(b) })
}

// Läuft nur unter Linux gegen den echten Kernel.
func TestNachbarnEcht(t *testing.T) {
	t.Parallel()
	l, err := liesNachbarn()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: %d Nachbarn, Router %v", runtime.GOOS, len(l), standardweg())
}

func TestWeg(t *testing.T) {
	t.Parallel()
	if binary.NativeEndian.Uint16([]byte{1, 0}) != 1 {
		t.Skip("Das Beispiel stammt von einem Little-Endian-System")
	}
	r := liesWeg(strings.NewReader("Iface\tDestination\tGateway \tFlags\neth0\t0001A8C0\t00000000\t0001\neth0\t00000000\t0101A8C0\t0003\n"))
	if r != netip.MustParseAddr("192.168.1.1") {
		t.Error(r)
	}
	if liesWeg(strings.NewReader("Iface\n")).IsValid() {
		t.Error("Router erfunden")
	}
}

func dienst(t *testing.T) (*Dienst, *einstellungen.Einstellungen) {
	e := einstellungen.Vorgabe()
	d := Oeffne(t.TempDir(), func() *einstellungen.Einstellungen { return e })
	d.Vergaben = func() []dhcp.Vergabe { return nil }
	d.Hersteller = func() (io.ReadCloser, error) { return nil, os.ErrNotExist }
	return d, e
}

// Eine IPv6-Adresse gehört weiter zum Gerät, auch wenn der Kernel sie vergisst.
func TestIPv6Zuordnung(t *testing.T) {
	t.Parallel()
	d, _ := dienst(t)
	const mac = "da:bb:cc:00:11:33"
	v4, v6 := netip.MustParseAddr("192.168.1.5"), netip.MustParseAddr("2001:db8::5")
	bis := time.Now().Add(time.Hour)
	d.Vergaben = func() []dhcp.Vergabe {
		return []dhcp.Vergabe{{MAC: mac, IP: v4, Name: "Mias-iPad", Bis: bis}}
	}
	var gesehen []netip.Addr
	// Unter Linux stehen auch echte Nachbarn des Rechners in der Tabelle.
	d.Gesehen = func(ip netip.Addr, m string, _ time.Time) {
		if m == mac {
			gesehen = append(gesehen, ip)
		}
	}
	d.v6[v6] = zuordnung{mac, time.Now().Add(-23 * time.Hour)}
	d.frische()
	if d.MAC(v6) != mac || d.Zu(v6).Name != "Mias-iPad" || d.Art(v6) != "tablet" {
		t.Errorf("%+v", d.Zu(v6))
	}
	d.v6[v6] = zuordnung{mac, time.Now().Add(-25 * time.Hour)}
	d.frische()
	if d.MAC(v6) != "" {
		t.Error("alte Zuordnung bleibt")
	}
	if len(gesehen) != 0 {
		t.Error("gilt ohne Nachweis als anwesend")
	}
	bis = bis.Add(time.Hour)
	d.frische()
	if len(gesehen) != 1 || gesehen[0] != v4 {
		t.Errorf("Verlängerung nicht bemerkt: %v", gesehen)
	}
	d.router = map[string]bool{mac: true}
	if !d.Router(v4) || d.Router(netip.MustParseAddr("192.168.1.9")) {
		t.Error("Router")
	}
	d.Nimm(dnsdienst.Eintrag{Zeit: time.Now(), IP: v6, Domain: "a.de"})
	select {
	case <-d.weck:
	default:
		t.Error("neue IPv6-Adresse weckt nicht")
	}
}

func TestVorschlaege(t *testing.T) {
	t.Parallel()
	d, e := dienst(t)
	const alt, neu, tv, fest = "da:00:00:00:00:01", "da:00:00:00:00:02", "00:11:22:00:00:03", "00:11:22:00:00:04"
	e.Geraete = []einstellungen.Geraet{
		{ID: "mia", Name: "Mia", IPs: []string{"192.168.1.21"}, MAC: fest, MACs: []string{alt}},
		{ID: "tv", Name: "Fernseher", IPs: []string{"192.168.1.40"}, MAC: tv},
	}
	jetzt := time.Date(2026, 3, 2, 8, 0, 0, 0, time.Local)
	name := func(m, n string) {
		d.klassMAC = map[string]dhcp.Vergabe{m: {MAC: m, Name: n}}
	}
	lauf := func(mal int, macs ...string) {
		for range mal {
			jetzt = jetzt.Add(20 * time.Second)
			aktiv := map[string]bool{}
			for _, m := range macs {
				aktiv[m] = true
			}
			d.fuehre(jetzt, aktiv)
		}
	}
	name(alt, "Mias-iPad")
	lauf(30, alt, tv)
	name(neu, "mias-ipad")
	lauf(2, alt, neu, tv) // Die alte Adresse klingt noch kurz nach.
	lauf(30, neu, tv)
	if l := d.vorschlaege(jetzt); len(l) != 0 {
		t.Errorf("zu früh: %+v", l)
	}
	lauf(30, neu, tv)
	l := d.vorschlaege(jetzt)
	if len(l) != 1 || l[0].MAC != neu || l[0].Geraet != "mia" || l[0].Sicher != 3 || !strings.Contains(l[0].Grund, "die bisherige zuletzt am 02.03. um 08:10 Uhr, die neue zuerst am 02.03. um 08:10 Uhr") {
		t.Fatalf("%+v", l)
	}

	// Der Verlauf übersteht einen Neustart.
	d.sichere()
	d.verlauf = liesVerlauf(d.dateiMACs())
	if len(d.vorschlaege(jetzt)) != 1 {
		t.Error("nach dem Neustart vergessen")
	}

	// Zwei Geräte mit passendem Namen: nur noch vage.
	e.Geraete = append(e.Geraete, einstellungen.Geraet{ID: "alt", Name: "Mias iPad", IPs: []string{"192.168.1.50"}})
	if l = d.vorschlaege(jetzt); len(l) != 2 || l[0].Sicher != 1 {
		t.Errorf("%+v", l)
	}
	if !d.Lehne(neu, "alt") || d.Lehne("fehlt", "alt") {
		t.Error("Lehne")
	}
	if l = d.vorschlaege(jetzt); len(l) != 1 || l[0].Geraet != "mia" {
		t.Errorf("%+v", l)
	}

	// Schon zugeordnet, über MAC oder IP-Adresse.
	e.Geraete[0].MACs = []string{alt, neu}
	if l = d.vorschlaege(jetzt); len(l) != 0 {
		t.Errorf("%+v", l)
	}
	e.Geraete[0].MACs = []string{alt}
	d.macs = map[netip.Addr]string{netip.MustParseAddr("192.168.1.40"): neu}
	if l = d.vorschlaege(jetzt); len(l) != 0 {
		t.Errorf("%+v", l)
	}
	d.macs = map[netip.Addr]string{}

	// Beide länger gleichzeitig da: zwei verschiedene Geräte.
	lauf(5, alt, neu)
	if l = d.vorschlaege(jetzt); len(l) != 0 {
		t.Errorf("%+v", l)
	}
	e.Erkennung.An = false
	if l = d.vorschlaege(jetzt); l == nil || len(l) != 0 {
		t.Errorf("%+v", l)
	}
}

func TestVorschlagAllerweltsname(t *testing.T) {
	t.Parallel()
	d, e := dienst(t)
	const alt, neu = "da:00:00:00:00:01", "da:00:00:00:00:02"
	e.Geraete = []einstellungen.Geraet{{ID: "papa", Name: "Papas Handy", IPs: []string{"192.168.1.21"}, MAC: alt}}
	j := time.Date(2026, 3, 9, 8, 0, 0, 0, time.Local)
	d.verlauf = map[string]*verlauf{
		alt: {Name: "iPhone", Erst: j.AddDate(0, -1, 0), Zuletzt: j.AddDate(0, 0, -2)},
		neu: {Name: "iPhone", Erst: j.AddDate(0, 0, -1), Zuletzt: j},
	}
	if l := d.vorschlaege(j); len(l) != 1 || l[0].Sicher != 1 || !strings.HasSuffix(l[0].Grund, "So heißen allerdings viele Geräte.") {
		t.Errorf("%+v", l)
	}
	d.verlauf[alt].Zuletzt = j // Das alte ist noch da.
	if l := d.vorschlaege(j); len(l) != 0 {
		t.Errorf("%+v", l)
	}
	for n, soll := range map[string]bool{"iPhone": true, "iPhone-15": true, "Galaxy-S23": true, "Pixel 8": true, "Mias-iPhone": false, "Müllers PC": false} {
		if allerweltsname(kern(n)) != soll {
			t.Errorf("%s: nicht %v", n, soll)
		}
	}
	if kern("Müllers iPhone") != "mullersiphone" {
		t.Error(kern("Müllers iPhone"))
	}
	for i := range maxVerlauf + 5 {
		d.fuehre(j.Add(time.Duration(i)*time.Second), map[string]bool{net.HardwareAddr{0, 1, 2, 3, byte(i >> 8), byte(i)}.String(): true})
	}
	if len(d.verlauf) != maxVerlauf {
		t.Errorf("%d Einträge", len(d.verlauf))
	}
}
