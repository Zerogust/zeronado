package dhcp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"syscall"

	"golang.org/x/sys/unix"
)

// Moeglich meldet, ob der DHCP-Server auf diesem System laufen kann.
const Moeglich = true

// lausche bindet an genau eine Schnittstelle. Sonst kämen Rundrufe aus allen
// Netzen an derselben Stelle an und ließen sich nicht mehr zuordnen.
func lausche(ctx context.Context, schnittstelle string, port int) (net.PacketConn, error) {
	c := net.ListenConfig{Control: func(_, _ string, r syscall.RawConn) error {
		var f error
		err := r.Control(func(fd uintptr) {
			f = errors.Join(
				unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEADDR, 1),
				unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_BROADCAST, 1),
				unix.BindToDevice(int(fd), schnittstelle),
			)
		})
		return errors.Join(err, f)
	}}
	return c.ListenPacket(ctx, "udp4", fmt.Sprintf("0.0.0.0:%d", port))
}
