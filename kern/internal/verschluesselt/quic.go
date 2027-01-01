package verschluesselt

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/miekg/dns"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

// Fehlernummern nach RFC 9250, Abschnitt 4.3.
const (
	doqOhneFehler = 0
	doqVerstoss   = 2
	doqAbgewiesen = 5
)

// Ab so vielen Verbindungen muss ein Absender erst zeigen, dass er unter seiner
// Adresse wirklich erreichbar ist. Bei UDP ließe sie sich sonst fälschen, um
// andere auszusperren.
const (
	nachweisAb    = 100
	nachweisJeIP  = 4
	quicLeer      = time.Minute
	http3Anfragen = 100 // gleichzeitig je Verbindung
)

var errVoll = errors.New("zu viele Verbindungen")

// oeffneQUIC lauscht über UDP. jede bedient eine Verbindung bis zu ihrem Ende.
func (d *Dienst) oeffneQUIC(protokoll string, c quic.Config, jede func(context.Context, *quic.Conn)) oeffner {
	return func(ctx context.Context, adresse string) (func(context.Context) error, error) {
		pc, err := new(net.ListenConfig).ListenPacket(ctx, "udp", adresse)
		if err != nil {
			return nil, err
		}
		var z zaehler
		t := &quic.Transport{
			Conn:                pc,
			VerifySourceAddress: func(a net.Addr) bool { return z.verdaechtig(ipVon(a)) },
			ConnContext: func(ctx context.Context, i *quic.ClientInfo) (context.Context, error) {
				frei, ok := z.nimm(ipVon(i.RemoteAddr))
				if !ok {
					return nil, errVoll
				}
				context.AfterFunc(ctx, frei)
				return ctx, nil
			},
		}
		zu := func() { _, _ = t.Close(), pc.Close() }
		cfg := d.zert.tls()
		cfg.MinVersion, cfg.NextProtos = tls.VersionTLS13, []string{protokoll}
		c.HandshakeIdleTimeout, c.MaxIdleTimeout = zeitEinzeln, quicLeer
		ln, err := t.Listen(cfg, &c)
		if err != nil {
			zu()
			return nil, err
		}
		return func(ctx context.Context) error {
			var fertig sync.WaitGroup
			defer fertig.Wait()
			defer zu() // beendet auch die offenen Verbindungen
			for {
				v, err := ln.Accept(ctx)
				if ctx.Err() != nil {
					return nil
				} else if err != nil {
					return err
				}
				fertig.Go(func() { jede(ctx, v) })
			}
		}, nil
	}
}

func ipVon(a net.Addr) netip.Addr {
	ap, _ := netip.ParseAddrPort(a.String())
	return ap.Addr().Unmap().WithZone("")
}

// oeffneHTTP3 bedient DNS over HTTPS über HTTP/3.
func (d *Dienst) oeffneHTTP3() oeffner {
	s := &http3.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, jetzt := http.NewResponseController(w), time.Now()
			_ = c.SetReadDeadline(jetzt.Add(zeitEinzeln))
			_ = c.SetWriteDeadline(jetzt.Add(2 * zeitAntwort))
			d.ServeHTTP(w, r)
		}),
		MaxHeaderBytes: 16 << 10, ReadHeaderTimeout: zeitEinzeln, IdleTimeout: 2 * time.Minute,
	}
	return d.oeffneQUIC(http3.NextProtoH3, quic.Config{MaxIncomingStreams: http3Anfragen}, func(_ context.Context, c *quic.Conn) { _ = s.ServeQUICConn(c) })
}

// oeffneDoQ bedient DNS over QUIC (RFC 9250), jede Frage in einem eigenen Strom.
func (d *Dienst) oeffneDoQ() oeffner {
	return d.oeffneQUIC("doq", quic.Config{MaxIncomingStreams: maxGleichzeitg, MaxIncomingUniStreams: -1}, d.quicVerbindung)
}

func (d *Dienst) quicVerbindung(ctx context.Context, c *quic.Conn) {
	ip, sni := ipVon(c.RemoteAddr()), c.ConnectionState().TLS.ServerName
	var offen sync.WaitGroup
	defer offen.Wait()
	// Wie bei DoT zählt der Zugang bei jeder Anfrage neu.
	darf := func() (string, int, bool) {
		st := d.stand.Load()
		kennung, ok := st.darf(ip, st.ausSNI(sni))
		if !ok {
			d.abgelehnt.Add(1)
			_ = c.CloseWithError(doqAbgewiesen, "")
		}
		return kennung, st.limit, ok
	}
	if _, _, ok := darf(); !ok {
		return
	}
	for {
		s, err := c.AcceptStream(ctx)
		if err != nil {
			return
		}
		offen.Go(func() {
			_ = s.SetReadDeadline(time.Now().Add(zeitEinzeln))
			b, err := liesFrage(s)
			if err != nil {
				s.CancelRead(doqVerstoss)
				s.CancelWrite(doqVerstoss)
				return
			}
			kennung, limit, ok := darf()
			if !ok {
				return
			}
			var a []byte
			if d.grenze.frei(ip, kennung, limit) {
				a, _, err = d.beantworte(ctx, ip, kennung, b)
			} else {
				d.abgelehnt.Add(1)
				m := new(dns.Msg)
				if err = m.Unpack(b); err == nil {
					a, err = new(dns.Msg).SetRcode(m, dns.RcodeRefused).Pack()
				}
			}
			if err != nil {
				_ = c.CloseWithError(doqVerstoss, "")
				return
			}
			_ = s.SetWriteDeadline(time.Now().Add(zeitEinzeln))
			_, _ = s.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(a))), a...))
			s.CancelRead(doqOhneFehler)
			_ = s.Close()
		})
	}
}

func liesFrage(r io.Reader) ([]byte, error) {
	var kopf [2]byte
	if _, err := io.ReadFull(r, kopf[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint16(kopf[:])
	if n < 12 || n > maxAnfrage {
		return nil, errors.New("keine gültige DNS-Anfrage")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}
