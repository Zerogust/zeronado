//go:build !linux

package erkennung

import "net/netip"

func liesNachbarn() ([]nachbar, error) { return nil, nil }

func standardweg() netip.Addr { return netip.Addr{} }
