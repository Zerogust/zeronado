package dnsdienst

import (
	"context"
	"errors"
	"net"
	"net/netip"

	"github.com/miekg/dns"
)

type geraetKey struct{}

// Unterwegs steht im Protokoll hinter dem Namen eines Geräts, das von
// außerhalb gefragt hat.
const Unterwegs = " (unterwegs)"

// Frage beantwortet eine Anfrage, die nicht über die DNS-Ports kam. Mit
// geraet gelten dessen Regeln, egal von welcher Adresse es fragt. Ohne zählt
// die Adresse wie bei jeder anderen Anfrage.
func (d *Dienst) Frage(ctx context.Context, ip netip.Addr, geraet string, m *dns.Msg) (*dns.Msg, error) {
	if geraet != "" {
		// Ausgewiesen ist das Gerät schon, die fremde Adresse würde nur an der
		// Liste der erlaubten Netze scheitern.
		ip = netip.AddrFrom4([4]byte{127, 0, 0, 1})
		ctx = context.WithValue(ctx, geraetKey{}, geraet)
	}
	f := &fang{von: &net.TCPAddr{IP: ip.AsSlice(), Port: 53}}
	d.server.ServeMsg(ctx, f, m)
	if f.m == nil {
		return nil, errors.New("keine Antwort")
	}
	return f.m, nil
}

// fang nimmt die Antwort auf, statt sie zu verschicken.
type fang struct {
	von net.Addr
	m   *dns.Msg
}

func (f *fang) LocalAddr() net.Addr  { return f.von }
func (f *fang) RemoteAddr() net.Addr { return f.von }
func (f *fang) Close() error         { return nil }

func (f *fang) WriteMsg(m *dns.Msg) error { f.m = m.Copy(); return nil }

func (f *fang) Write(b []byte) (int, error) {
	m := new(dns.Msg)
	if err := m.Unpack(b); err != nil {
		return 0, err
	}
	f.m = m
	return len(b), nil
}
