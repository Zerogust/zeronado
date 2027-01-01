package erkennung

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// nachbar ist ein Eintrag aus der Nachbartabelle des Kernels.
type nachbar struct {
	ip  netip.Addr
	mac string
	// da: In den letzten Sekunden bestätigt. Alles andere kann längst aus sein.
	da     bool
	router bool // meldet sich per IPv6 als Router
}

// Werte aus linux/neighbour.h und linux/rtnetlink.h.
const (
	nachbarNeu     = 28 // RTM_NEWNEIGH
	kopfLaenge     = 16 // nlmsghdr
	ndmLaenge      = 12 // ndmsg
	attrIP         = 1  // NDA_DST
	attrMAC        = 2  // NDA_LLADDR
	flagRouter     = 0x80
	zustandDa      = 0x02                      // NUD_REACHABLE
	zustandBekannt = 0x02 | 0x04 | 0x08 | 0x10 // dazu STALE, DELAY, PROBE
)

// liesNetlink zerlegt die Antwort des Kernels auf RTM_GETNEIGH. Was nicht
// passt, wird übersprungen.
func liesNetlink(b []byte) []nachbar {
	ne := binary.NativeEndian
	var aus []nachbar
	for len(b) >= kopfLaenge {
		n := int(ne.Uint32(b))
		if n < kopfLaenge || n > len(b) {
			break
		}
		x := b[kopfLaenge:n]
		typ := ne.Uint16(b[4:])
		b = b[min((n+3)&^3, len(b)):]
		if typ != nachbarNeu || len(x) < ndmLaenge {
			continue
		}
		zustand, flags := ne.Uint16(x[8:]), x[10]
		if zustand&zustandBekannt == 0 {
			continue // unbeantwortet, fest eingetragen oder eine Sammeladresse
		}
		e := nachbar{da: zustand&zustandDa != 0, router: flags&flagRouter != 0}
		for x = x[ndmLaenge:]; len(x) >= 4; {
			l := int(ne.Uint16(x))
			if l < 4 || l > len(x) {
				break
			}
			switch wert := x[4:l]; ne.Uint16(x[2:]) {
			case attrIP:
				ip, _ := netip.AddrFromSlice(wert)
				e.ip = ip.Unmap()
			case attrMAC:
				if len(wert) == 6 {
					e.mac = net.HardwareAddr(wert).String()
				}
			}
			x = x[min((l+3)&^3, len(x)):]
		}
		if e.ip.IsValid() && !e.ip.IsMulticast() && e.mac != "" && e.mac != "00:00:00:00:00:00" {
			aus = append(aus, e)
		}
	}
	return aus
}

// liesWeg sucht in /proc/net/route den Router für IPv4.
func liesWeg(r io.Reader) netip.Addr {
	s := bufio.NewScanner(r)
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) < 4 || f[1] != "00000000" {
			continue
		}
		flags, err1 := strconv.ParseUint(f[3], 16, 16)
		roh, err2 := hex.DecodeString(f[2])
		if err1 != nil || err2 != nil || len(roh) != 4 || flags&2 == 0 {
			continue
		}
		var ip [4]byte // Die Datei nennt die Zahl in der Reihenfolge des Prozessors.
		binary.NativeEndian.PutUint32(ip[:], binary.BigEndian.Uint32(roh))
		return netip.AddrFrom4(ip)
	}
	return netip.Addr{}
}

const (
	behalten = 24 * time.Hour
	maxV6    = 4096
)

type zuordnung struct {
	mac  string
	zeit time.Time
}

// behalteV6 ergänzt IPv6-Adressen, die der Kernel schon vergessen hat. Anders
// als bei IPv4 bekommt sie so schnell kein anderes Gerät. mu ist gehalten.
func (d *Dienst) behalteV6(macs map[netip.Addr]string, jetzt time.Time) {
	for ip, m := range macs {
		if _, da := d.v6[ip]; ip.Is6() && (da || len(d.v6) < maxV6) {
			d.v6[ip] = zuordnung{m, jetzt}
		}
	}
	for ip, z := range d.v6 {
		if jetzt.Sub(z.zeit) > behalten {
			delete(d.v6, ip)
		} else {
			macs[ip] = z.mac
		}
	}
}

// Ausgang nennt den Router, über den dieser Server ins Internet geht. Im selben
// Netz ist es auch der Router der Geräte. Unbekanntes bleibt leer.
func (d *Dienst) Ausgang() (ip netip.Addr, hersteller string) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.weg, d.herstellerZu(d.macs[d.weg])
}

// Router meldet, ob die Adresse zu einem Router gehört. Fragt er, kann jedes
// Gerät dahinterstecken.
func (d *Dienst) Router(ip netip.Addr) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.router[d.macs[ip]]
}
