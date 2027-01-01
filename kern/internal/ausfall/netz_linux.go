package ausfall

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Moeglich meldet, ob es die gemeinsame Adresse auf diesem System gibt.
const Moeglich = true

type linux struct {
	i net.Interface
	// eigene MACs: Hängt der Server mit zwei Anschlüssen im selben Netz,
	// antwortet der Kernel auf beiden für jede eigene Adresse.
	eigene []string
}

func oeffneNetz(name string, adressen []netip.Addr) (netz, error) {
	if err := rechte(); err != nil {
		return nil, err
	}
	i, _, err := anschluss(name, adressen[0])
	if err != nil {
		return nil, err
	}
	if len(i.HardwareAddr) != 6 {
		return nil, Fehler("Die Schnittstelle " + i.Name + " eignet sich nicht für eine gemeinsame Adresse.")
	}
	l := linux{i: i}
	alle, _ := net.Interfaces()
	for _, x := range alle {
		l.eigene = append(l.eigene, x.HardwareAddr.String())
	}
	for _, a := range adressen {
		da, fest, err := l.vorhanden(a)
		if err != nil {
			return nil, err
		}
		if fest {
			return nil, Fehler(a.String() + " ist auf diesem Server fest eingetragen. Die gemeinsame Adresse muss eine zusätzliche sein.")
		}
		if da { // übrig von einem Absturz
			if err := l.nimm(a); err != nil {
				return nil, err
			}
		}
	}
	return l, nil
}

func (l linux) schliesse() {}

func (l linux) setze(a netip.Addr, dauer time.Duration) error {
	s := uint32(dauer / time.Second)
	// Ohne diese Angabe bliebe die Adresse nach einem Absturz für immer.
	// Als veraltet markiert nimmt IPv6 sie nicht für eigene Verbindungen.
	bevorzugt := s
	if a.Is6() {
		bevorzugt = 0
	}
	zeiten := binary.NativeEndian.AppendUint32(nil, bevorzugt)
	zeiten = binary.NativeEndian.AppendUint32(zeiten, s)
	zeiten = append(zeiten, make([]byte, 8)...)
	flags := uint32(unix.IFA_F_NOPREFIXROUTE)
	if a.Is6() {
		flags |= unix.IFA_F_NODAD // Doppelte sucht der Automat selbst.
	}
	b := l.adresse(a)
	b = attribut(b, unix.IFA_FLAGS, binary.NativeEndian.AppendUint32(nil, flags))
	b = attribut(b, unix.IFA_CACHEINFO, zeiten)
	if err := netlink(unix.RTM_NEWADDR, unix.NLM_F_CREATE|unix.NLM_F_REPLACE, b); err != nil {
		return Fehler(fmt.Sprintf("%s ließ sich auf %s nicht eintragen: %v", a, l.i.Name, err))
	}
	return nil
}

func (l linux) nimm(a netip.Addr) error {
	err := netlink(unix.RTM_DELADDR, 0, l.adresse(a))
	if errors.Is(err, unix.EADDRNOTAVAIL) {
		return nil // schon abgelaufen
	}
	return err
}

// adresse ist der Anfang einer Nachricht nach rtnetlink(7), immer mit voller
// Maske. So entsteht keine Route und der Server nutzt weiter seine eigene IP.
func (l linux) adresse(a netip.Addr) []byte {
	familie := byte(unix.AF_INET)
	if a.Is6() {
		familie = unix.AF_INET6
	}
	b := []byte{familie, byte(a.BitLen()), 0, unix.RT_SCOPE_UNIVERSE}
	b = binary.NativeEndian.AppendUint32(b, uint32(l.i.Index))
	b = attribut(b, unix.IFA_LOCAL, a.AsSlice())
	return attribut(b, unix.IFA_ADDRESS, a.AsSlice())
}

func attribut(b []byte, art uint16, wert []byte) []byte {
	b = binary.NativeEndian.AppendUint16(b, uint16(4+len(wert)))
	b = binary.NativeEndian.AppendUint16(b, art)
	b = append(b, wert...)
	return append(b, make([]byte, -len(b)&3)...)
}

// netlink schickt einen Auftrag an den Kernel und wartet auf die Quittung.
func netlink(art, flags uint16, inhalt []byte) error {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.NETLINK_ROUTE)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 1}); err != nil {
		return err
	}
	b := binary.NativeEndian.AppendUint32(nil, uint32(unix.SizeofNlMsghdr+len(inhalt)))
	b = binary.NativeEndian.AppendUint16(b, art)
	b = binary.NativeEndian.AppendUint16(b, unix.NLM_F_REQUEST|unix.NLM_F_ACK|flags)
	b = binary.NativeEndian.AppendUint32(b, 1)
	b = append(b, 0, 0, 0, 0)
	if err := unix.Sendto(fd, append(b, inhalt...), 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return err
	}
	r := make([]byte, 4096)
	n, _, err := unix.Recvfrom(fd, r, 0)
	if err != nil {
		return err
	}
	if n < unix.SizeofNlMsghdr+4 || binary.NativeEndian.Uint16(r[4:]) != unix.NLMSG_ERROR {
		return errors.New("unerwartete Antwort des Kernels")
	}
	if e := int32(binary.NativeEndian.Uint32(r[unix.SizeofNlMsghdr:])); e != 0 {
		return unix.Errno(-e)
	}
	return nil
}

// vorhanden sucht a auf allen Schnittstellen. fest heißt:
// nicht von diesem Programm eingetragen.
func (l linux) vorhanden(a netip.Addr) (da, fest bool, err error) {
	roh, err := syscall.NetlinkRIB(syscall.RTM_GETADDR, syscall.AF_UNSPEC)
	if err != nil {
		return false, false, err
	}
	m, err := syscall.ParseNetlinkMessage(roh)
	if err != nil {
		return false, false, err
	}
	for i := range m {
		if m[i].Header.Type != syscall.RTM_NEWADDR || len(m[i].Data) < unix.SizeofIfAddrmsg {
			continue
		}
		attr, err := syscall.ParseNetlinkRouteAttr(&m[i])
		if err != nil {
			return false, false, err
		}
		gefunden := false
		for _, x := range attr {
			// IPv6 kennt nur IFA_ADDRESS, bei IPv4 ist beides gleich.
			if x.Attr.Type == unix.IFA_ADDRESS || x.Attr.Type == unix.IFA_LOCAL {
				gefunden = gefunden || bytes.Equal(x.Value, a.AsSlice())
			}
		}
		if gefunden {
			index := binary.NativeEndian.Uint32(m[i].Data[4:])
			da = true
			// Eigene Reste haben die volle Maske und laufen ab, bei IPv6 gelten
			// sie außerdem als veraltet. Alles andere stammt nicht von hier.
			flags := m[i].Data[2]
			fest = fest || int(index) != l.i.Index || flags&unix.IFA_F_PERMANENT != 0 ||
				int(m[i].Data[1]) != a.BitLen() || a.Is6() && flags&unix.IFA_F_DEPRECATED == 0
		}
	}
	return da, fest, nil
}

func (l linux) paketdose(protokoll uint16) (int, error) {
	p := protokoll<<8 | protokoll>>8 // Der Kernel will hier Netzwerkreihenfolge.
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return 0, err
	}
	err = errors.Join(
		unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: p, Ifindex: l.i.Index}),
		unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Usec: 50_000}),
	)
	if err != nil {
		unix.Close(fd)
		return 0, err
	}
	return fd, nil
}

func (l linux) schicke(fd int, protokoll uint16, an net.HardwareAddr, b []byte) error {
	z := unix.SockaddrLinklayer{Protocol: protokoll<<8 | protokoll>>8, Ifindex: l.i.Index, Halen: 6}
	copy(z.Addr[:], an)
	return unix.Sendto(fd, b, 0, &z)
}

func (l linux) melde(a netip.Addr) error {
	art := uint16(unix.ETH_P_ARP)
	if a.Is6() {
		art = unix.ETH_P_IPV6
	}
	fd, err := l.paketdose(art)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	mac := l.i.HardwareAddr
	if a.Is6() {
		alle := netip.IPv6LinkLocalAllNodes()
		return l.schicke(fd, art, gruppenMAC(alle), nd(ndAntwort, mac, a, alle, a))
	}
	// Manche Geräte achten nur auf die eine Form, manche nur auf die andere.
	return errors.Join(
		l.schicke(fd, art, alleMAC, arp(arpFrage, mac, a, keine, a)),
		l.schicke(fd, art, alleMAC, arp(arpAntwort, mac, a, mac, a)),
	)
}

func (l linux) vergeben(ctx context.Context, a netip.Addr) (string, error) {
	art, an, frage, lies := uint16(unix.ETH_P_ARP), alleMAC, arp(arpFrage, l.i.HardwareAddr, netip.IPv4Unspecified(), keine, a), liesARP
	if a.Is6() {
		g := gruppe(a)
		art, an, frage, lies = unix.ETH_P_IPV6, gruppenMAC(g), nd(ndFrage, l.i.HardwareAddr, netip.IPv6Unspecified(), g, a), liesND
	}
	fd, err := l.paketdose(art)
	if err != nil {
		return "", Fehler("Die Prüfung auf doppelte Adressen ging nicht: " + err.Error())
	}
	defer unix.Close(fd)
	b := make([]byte, 2048)
	for range 3 {
		if err := l.schicke(fd, art, an, frage); err != nil {
			return "", Fehler("Die Prüfung auf doppelte Adressen ging nicht: " + err.Error())
		}
		for ende := time.Now().Add(200 * time.Millisecond); time.Now().Before(ende) && ctx.Err() == nil; {
			n, von, err := unix.Recvfrom(fd, b, 0)
			if err != nil {
				continue // nichts da
			}
			s, _ := von.(*unix.SockaddrLinklayer)
			if s == nil || s.Pkttype == unix.PACKET_OUTGOING {
				continue
			}
			mac, ok := lies(b[:n], a)
			if ok && mac == nil {
				mac = net.HardwareAddr(s.Addr[:6])
			}
			if ok && !slices.Contains(l.eigene, mac.String()) {
				return mac.String(), nil
			}
		}
	}
	return "", ctx.Err()
}

// rechte prüft, ob Adressen eingetragen und Pakete selbst gebaut werden dürfen.
func rechte() error {
	roh, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return err
	}
	_, nach, _ := strings.Cut(string(roh), "\nCapEff:")
	zeile, _, _ := strings.Cut(nach, "\n")
	hat, err := strconv.ParseUint(strings.TrimSpace(zeile), 16, 64)
	if err != nil {
		return err
	}
	var fehlt []string
	for _, r := range []struct {
		nr   int
		name string
	}{{unix.CAP_NET_ADMIN, "CAP_NET_ADMIN"}, {unix.CAP_NET_RAW, "CAP_NET_RAW"}} {
		if hat>>r.nr&1 == 0 {
			fehlt = append(fehlt, r.name)
		}
	}
	if fehlt != nil {
		return Fehler("Dem Programm fehlt das Recht " + strings.Join(fehlt, " und ") + ".")
	}
	return nil
}
