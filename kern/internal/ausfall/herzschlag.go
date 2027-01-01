package ausfall

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"time"
)

const zweck = "dnsblocker herzschlag 1"

func versiegle(schluessel []byte, n nachricht) ([]byte, error) {
	g, err := siegel(schluessel)
	if err != nil {
		return nil, err
	}
	roh, err := json.Marshal(n)
	if err != nil {
		return nil, err
	}
	return g.Seal(nil, nil, roh, []byte(zweck)), nil
}

func oeffne(schluessel, b []byte) (n nachricht, ok bool) {
	g, err := siegel(schluessel)
	if err != nil {
		return n, false
	}
	roh, err := g.Open(nil, nil, b, []byte(zweck))
	ok = err == nil && json.Unmarshal(roh, &n) == nil
	return n, ok
}

// siegel ist AES-GCM. Die Zufallszahl steckt es selbst vor die Nachricht.
func siegel(schluessel []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(schluessel)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(b)
}

// leitung bringt den Herzschlag zum anderen Server.
type leitung interface {
	sende(b []byte, an netip.AddrPort) error
	empfange() ([]byte, error)
	schliesse()
}

type udp struct{ c *net.UDPConn }

func oeffneLeitung(port int) (leitung, error) {
	c, err := net.ListenUDP("udp", &net.UDPAddr{Port: port})
	if err != nil {
		return nil, err
	}
	return udp{c}, nil
}

func (u udp) sende(b []byte, an netip.AddrPort) error {
	_, err := u.c.WriteToUDPAddrPort(b, an)
	return err
}

func (u udp) empfange() ([]byte, error) {
	b := make([]byte, 2048)
	for {
		n, _, err := u.c.ReadFromUDPAddrPort(b)
		if err == nil {
			return b[:n], nil
		}
		if errors.Is(err, net.ErrClosed) {
			return nil, err
		}
		time.Sleep(takt) // etwa: der andere Server ist gerade nicht erreichbar
	}
}

func (u udp) schliesse() { _ = u.c.Close() }
