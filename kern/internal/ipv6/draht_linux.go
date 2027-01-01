package ipv6

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"syscall"

	"golang.org/x/sys/unix"
)

// Moeglich meldet, ob es die Prüfung auf diesem System gibt.
const Moeglich = true

type steckdose struct {
	c     *net.IPConn
	r     syscall.RawConn
	name  string
	index int
	b     []byte
	oob   []byte
}

func oeffneDraht(a anschluss) (draht, error) {
	k := net.ListenConfig{Control: func(_, _ string, r syscall.RawConn) error {
		var f error
		err := r.Control(func(fd uintptr) {
			s := int(fd)
			// Nur diese beiden Arten kommen durch, alles andere sortiert der Kernel aus.
			var filter unix.ICMPv6Filter
			for i := range filter.Data {
				filter.Data[i] = ^uint32(0)
			}
			for _, t := range []int{typAnfrage, typAnkuendigung} {
				filter.Data[t>>5] &^= 1 << (t & 31)
			}
			f = errors.Join(
				unix.BindToDevice(s, a.name),
				unix.SetsockoptICMPv6Filter(s, unix.IPPROTO_ICMPV6, unix.ICMPV6_FILTER, &filter),
				unix.SetsockoptInt(s, unix.IPPROTO_IPV6, unix.IPV6_RECVHOPLIMIT, 1),
				unix.SetsockoptInt(s, unix.IPPROTO_IPV6, unix.IPV6_MULTICAST_IF, a.index),
				unix.SetsockoptInt(s, unix.IPPROTO_IPV6, unix.IPV6_MULTICAST_HOPS, 255),
				unix.SetsockoptInt(s, unix.IPPROTO_IPV6, unix.IPV6_UNICAST_HOPS, 255),
				unix.SetsockoptInt(s, unix.IPPROTO_IPV6, unix.IPV6_MULTICAST_LOOP, 0),
			)
		})
		return errors.Join(err, f)
	}}
	c, err := k.ListenPacket(context.Background(), "ip6:ipv6-icmp", "::")
	if errors.Is(err, unix.EPERM) {
		return nil, Fehler("Dem Programm fehlt das Recht CAP_NET_RAW, um Router-Ankündigungen zu hören.")
	}
	if errors.Is(err, unix.EAFNOSUPPORT) {
		return nil, Fehler("IPv6 ist auf diesem Server abgeschaltet. Lücken in IPv6 lassen sich von hier aus nicht erkennen.")
	}
	if err != nil {
		return nil, Fehler("Router-Ankündigungen auf " + a.name + " lassen sich nicht hören: " + err.Error())
	}
	ip := c.(*net.IPConn)
	r, err := ip.SyscallConn()
	if err != nil {
		ip.Close()
		return nil, err
	}
	return &steckdose{c: ip, r: r, name: a.name, index: a.index, b: make([]byte, 4096), oob: make([]byte, 128)}, nil
}

func (s *steckdose) empfange() ([]byte, netip.Addr, error) {
	for {
		n, o, _, von, err := s.c.ReadMsgIP(s.b, s.oob)
		if err != nil {
			return nil, netip.Addr{}, err
		}
		// Ein Router im Internet kann 255 nicht vortäuschen, jeder Sprung zieht eins ab.
		if ip, ok := netip.AddrFromSlice(von.IP); ok && sprungzahl(s.oob[:o]) == 255 {
			return append([]byte(nil), s.b[:n]...), ip, nil
		}
	}
}

func sprungzahl(oob []byte) int {
	l, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return -1
	}
	for _, m := range l {
		if m.Header.Level == unix.IPPROTO_IPV6 && m.Header.Type == unix.IPV6_HOPLIMIT && len(m.Data) >= 4 {
			return int(int32(binary.NativeEndian.Uint32(m.Data)))
		}
	}
	return -1
}

func (s *steckdose) sende(an netip.Addr, b []byte) error {
	_, err := s.c.WriteToIP(b, &net.IPAddr{IP: an.AsSlice(), Zone: s.name})
	return err
}

// hoereAnfragen tritt der Gruppe aller Router bei, dorthin fragen Geräte.
func (s *steckdose) hoereAnfragen(an bool) error {
	art := unix.IPV6_JOIN_GROUP
	if !an {
		art = unix.IPV6_LEAVE_GROUP
	}
	var f error
	err := s.r.Control(func(fd uintptr) {
		f = unix.SetsockoptIPv6Mreq(int(fd), unix.IPPROTO_IPV6, art, &unix.IPv6Mreq{Multiaddr: alleRouter.As16(), Interface: uint32(s.index)})
	})
	return errors.Join(err, f)
}

func (s *steckdose) schliesse() { _ = s.c.Close() }
