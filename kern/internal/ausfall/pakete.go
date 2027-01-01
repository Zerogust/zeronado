package ausfall

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"time"
)

// netz trägt die gemeinsame Adresse ein und macht sie bekannt.
type netz interface {
	// setze trägt die Adresse für die Dauer ein oder verlängert sie.
	setze(a netip.Addr, dauer time.Duration) error
	nimm(a netip.Addr) error
	melde(a netip.Addr) error
	// vergeben liefert die MAC eines anderen Geräts mit dieser Adresse oder "".
	vergeben(ctx context.Context, a netip.Addr) (string, error)
	schliesse()
}

const (
	arpFrage   = 1
	arpAntwort = 2
	ndFrage    = 135
	ndAntwort  = 136
)

var (
	alleMAC = net.HardwareAddr{0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
	keine   = net.HardwareAddr{0, 0, 0, 0, 0, 0}
)

// arp baut ein Paket nach RFC 826. Mit von 0.0.0.0 ist es die Nachfrage, mit
// von gleich ziel die Bekanntmachung aus RFC 5227.
func arp(art uint16, mac net.HardwareAddr, von netip.Addr, zielMAC net.HardwareAddr, ziel netip.Addr) []byte {
	b := []byte{0, 1, 8, 0, 6, 4}
	b = binary.BigEndian.AppendUint16(b, art)
	b = append(b, mac[:6]...)
	b = append(b, von.AsSlice()...)
	b = append(b, zielMAC[:6]...)
	return append(b, ziel.AsSlice()...)
}

// liesARP liefert die MAC des Absenders, wenn er sich a zuschreibt.
func liesARP(b []byte, a netip.Addr) (net.HardwareAddr, bool) {
	if len(b) < 28 || binary.BigEndian.Uint32(b) != 0x00010800 || b[4] != 6 || b[5] != 4 {
		return nil, false
	}
	return net.HardwareAddr(b[8:14]), netip.AddrFrom4([4]byte(b[14:18])) == a
}

// nd baut eine Neighbor Solicitation (von ist dann ::) oder ein unverlangtes
// Neighbor Advertisement nach RFC 4861, jeweils samt IPv6-Kopf.
func nd(art byte, mac net.HardwareAddr, von, an, ziel netip.Addr) []byte {
	i := []byte{art, 0, 0, 0, 0, 0, 0, 0}
	i = append(i, ziel.AsSlice()...)
	if art == ndAntwort {
		i[4] = 0x20 // Override: alte Einträge ersetzen
		i = append(i, 2, 1)
		i = append(i, mac[:6]...)
	}
	b := []byte{0x60, 0, 0, 0, 0, byte(len(i)), 58, 255}
	b = append(b, von.AsSlice()...)
	b = append(b, an.AsSlice()...)
	binary.BigEndian.PutUint16(i[2:], pruefsumme(append(append([]byte{}, b[8:40]...), 0, 0, 0, byte(len(i)), 0, 0, 0, 58), i))
	return append(b, i...)
}

// liesND liefert die MAC, unter der sich jemand mit a meldet.
func liesND(b []byte, a netip.Addr) (net.HardwareAddr, bool) {
	if len(b) < 64 || b[0]>>4 != 6 || b[6] != 58 || b[7] != 255 || b[40] != ndAntwort || netip.AddrFrom16([16]byte(b[48:64])) != a {
		return nil, false
	}
	for o := b[64:]; len(o) >= 8 && o[1] > 0 && len(o) >= int(o[1])*8; o = o[int(o[1])*8:] {
		if o[0] == 2 {
			return net.HardwareAddr(o[2:8]), true
		}
	}
	return nil, true
}

func pruefsumme(teile ...[]byte) uint16 {
	var s uint32
	for _, t := range teile { // Jeder Teil hat eine gerade Länge.
		for ; len(t) >= 2; t = t[2:] {
			s += uint32(binary.BigEndian.Uint16(t))
		}
	}
	for s > 0xffff {
		s = s>>16 + s&0xffff
	}
	return ^uint16(s)
}

// gruppe ist die Adresse, auf der ein Gerät mit a nach RFC 4291 mithört.
func gruppe(a netip.Addr) netip.Addr {
	g, x := netip.MustParseAddr("ff02::1:ff00:0").As16(), a.As16()
	copy(g[13:], x[13:])
	return netip.AddrFrom16(g)
}

func gruppenMAC(g netip.Addr) net.HardwareAddr {
	x := g.As16()
	return net.HardwareAddr{0x33, 0x33, x[12], x[13], x[14], x[15]}
}
