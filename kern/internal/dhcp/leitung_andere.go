//go:build !linux

package dhcp

import (
	"context"
	"errors"
	"net"
)

// Moeglich meldet, ob der DHCP-Server auf diesem System laufen kann.
const Moeglich = false

func lausche(context.Context, string, int) (net.PacketConn, error) {
	return nil, errors.New("DHCP gibt es nur auf Linux")
}
