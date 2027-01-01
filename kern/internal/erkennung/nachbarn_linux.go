package erkennung

import (
	"net/netip"
	"os"
	"syscall"
)

// liesNachbarn fragt den Kernel. Zum Lesen braucht das keine Rechte.
func liesNachbarn() ([]nachbar, error) {
	var aus []nachbar
	for _, familie := range []int{syscall.AF_INET, syscall.AF_INET6} {
		roh, err := syscall.NetlinkRIB(syscall.RTM_GETNEIGH, familie)
		if err != nil {
			return aus, os.NewSyscallError("netlink", err)
		}
		aus = append(aus, liesNetlink(roh)...)
	}
	return aus, nil
}

func standardweg() netip.Addr {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return netip.Addr{}
	}
	defer f.Close()
	return liesWeg(f)
}
