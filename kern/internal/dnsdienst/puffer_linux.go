package dnsdienst

import (
	"net"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// empfang reicht für einige Tausend wartende Anfragen je Port. Mit der Vorgabe
// von Linux (208 KB) verwirft der Kern bei Lastspitzen Anfragen, bevor der
// Dienst sie sieht.
const empfang = 2 << 20

// groesserePuffer vergrößert den Empfangspuffer der DNS-Ports. sdns öffnet sie
// selbst und bietet dafür keine Einstellung, deshalb der Weg über /proc. Ohne
// Rechte gilt die Obergrenze des Systems (net.core.rmem_max).
func groesserePuffer(adressen []string) {
	ports := map[int]bool{}
	for _, a := range adressen {
		if _, p, err := net.SplitHostPort(a); err == nil {
			n, _ := strconv.Atoi(p)
			ports[n] = true
		}
	}
	l, _ := os.ReadDir("/proc/self/fd")
	for _, e := range l {
		fd, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if art, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_TYPE); err != nil || art != unix.SOCK_DGRAM {
			continue
		}
		port := 0
		switch a, _ := unix.Getsockname(fd); a := a.(type) {
		case *unix.SockaddrInet4:
			port = a.Port
		case *unix.SockaddrInet6:
			port = a.Port
		}
		if port != 0 && ports[port] && unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUFFORCE, empfang) != nil {
			unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUF, empfang)
		}
	}
}
