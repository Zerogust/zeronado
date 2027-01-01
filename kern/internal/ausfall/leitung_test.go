package ausfall

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestLeitung(t *testing.T) {
	t.Parallel()
	l, err := oeffneLeitung(0)
	if err != nil {
		t.Fatal(err)
	}
	port := l.(udp).c.LocalAddr().(*net.UDPAddr).Port
	if err := l.sende([]byte("hallo"), netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port))); err != nil {
		t.Fatal(err)
	}
	if b, err := l.empfange(); err != nil || string(b) != "hallo" {
		t.Errorf("%q %v", b, err)
	}
	time.AfterFunc(50*time.Millisecond, l.schliesse)
	if _, err := l.empfange(); err == nil {
		t.Error("nach dem Schließen kommt noch etwas")
	}
}

func TestPruefeDNS(t *testing.T) {
	t.Parallel()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	antwort := make(chan int, 1)
	s := &dns.Server{PacketConn: c, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		_ = w.WriteMsg(new(dns.Msg).SetRcode(r, <-antwort))
	})}
	go s.ActivateAndServe()
	t.Cleanup(func() { _ = s.Shutdown() })
	_, port, _ := net.SplitHostPort(c.LocalAddr().String())
	stoerung := false
	p := PruefeDNS(func() string { return ":" + port }, func() bool { return stoerung })
	for _, x := range []struct {
		rcode int
		stoer bool
		soll  Guete
	}{{dns.RcodeNameError, false, Gesund}, {dns.RcodeServerFailure, false, Begrenzt}, {dns.RcodeNameError, true, Begrenzt}, {dns.RcodeRefused, false, Stumm}} {
		stoerung = x.stoer
		antwort <- x.rcode
		if g := p(t.Context()); g != x.soll {
			t.Errorf("%+v: %d", x, g)
		}
	}
	if PruefeDNS(func() string { return "quatsch" }, nil)(t.Context()) != Stumm {
		t.Error("ungültige Adresse")
	}
}
