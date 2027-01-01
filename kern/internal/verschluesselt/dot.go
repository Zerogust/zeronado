package verschluesselt

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/miekg/dns"
)

func (d *Dienst) bedieneDoT(ctx context.Context, ln net.Listener) error {
	stopp := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stopp()
	cfg := d.zert.tls("dot")
	var fertig sync.WaitGroup
	defer fertig.Wait()
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			} else if errors.Is(err, net.ErrClosed) {
				return err
			}
			select { // etwa zu viele offene Dateien
			case <-ctx.Done():
			case <-time.After(100 * time.Millisecond):
			}
			continue
		}
		fertig.Go(func() {
			defer c.Close()
			zu := context.AfterFunc(ctx, func() { _ = c.Close() })
			defer zu()
			d.verbindung(ctx, c, cfg)
		})
	}
}

// verbindung beantwortet Anfragen einer DoT-Verbindung. Mehrere dürfen
// gleichzeitig offen sein, die Antworten kommen dann in beliebiger Reihenfolge
// (RFC 7766, Abschnitt 6.2.1.1).
func (d *Dienst) verbindung(ctx context.Context, roh net.Conn, cfg *tls.Config) {
	ap, _ := netip.ParseAddrPort(roh.RemoteAddr().String())
	ip := ap.Addr().Unmap().WithZone("")
	c := tls.Server(roh, cfg)
	_ = c.SetDeadline(time.Now().Add(zeitEinzeln))
	if c.HandshakeContext(ctx) != nil {
		return
	}
	// Bei jeder Anfrage neu prüfen, sonst bliebe ein entzogener Zugang gültig,
	// solange die Verbindung steht.
	darf := func() (string, int, bool) {
		st := d.stand.Load()
		kennung, ok := st.darf(ip, st.ausSNI(c.ConnectionState().ServerName))
		if !ok {
			d.abgelehnt.Add(1)
		}
		return kennung, st.limit, ok
	}
	if _, _, ok := darf(); !ok {
		return
	}

	var mu sync.Mutex // schützt das Schreiben
	schreibe := func(b []byte) {
		mu.Lock()
		defer mu.Unlock()
		_ = c.SetWriteDeadline(time.Now().Add(zeitEinzeln))
		if _, err := c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...)); err != nil {
			_ = roh.Close()
		}
	}
	var offen sync.WaitGroup
	defer offen.Wait()
	platz := make(chan struct{}, maxGleichzeitg)
	for {
		var kopf [2]byte
		_ = c.SetReadDeadline(time.Now().Add(zeitLeer))
		if _, err := io.ReadFull(c, kopf[:]); err != nil {
			return
		}
		n := binary.BigEndian.Uint16(kopf[:])
		if n < 12 || n > maxAnfrage {
			return
		}
		b := make([]byte, n)
		_ = c.SetReadDeadline(time.Now().Add(zeitEinzeln))
		if _, err := io.ReadFull(c, b); err != nil {
			return
		}
		kennung, limit, ok := darf()
		if !ok {
			return
		}
		if !d.grenze.frei(ip, kennung, limit) {
			d.abgelehnt.Add(1)
			m := new(dns.Msg)
			if m.Unpack(b) != nil {
				return
			}
			if a, err := new(dns.Msg).SetRcode(m, dns.RcodeRefused).Pack(); err == nil {
				schreibe(a)
			}
			continue
		}
		platz <- struct{}{}
		offen.Go(func() {
			defer func() { <-platz }()
			a, _, err := d.beantworte(ctx, ip, kennung, b)
			if err != nil {
				_ = roh.Close()
				return
			}
			schreibe(a)
		})
	}
}

// begrenzt nimmt höchstens maxVerbindung Verbindungen an, je Absender maxJeIP.
type begrenzt struct {
	net.Listener
	zaehler
}

func (l *begrenzt) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		ap, _ := netip.ParseAddrPort(c.RemoteAddr().String())
		if frei, ok := l.nimm(ap.Addr()); ok {
			return &gezaehlt{Conn: c, frei: frei}, nil
		}
		_ = c.Close()
	}
}

// zaehler zählt offene Verbindungen, insgesamt und je Absender.
type zaehler struct {
	mu     sync.Mutex
	gesamt int
	jeIP   map[netip.Addr]int
}

// nimm belegt einen Platz. frei gibt ihn wieder her, auch mehrfach gerufen nur
// einmal.
func (z *zaehler) nimm(ip netip.Addr) (frei func(), ok bool) {
	ip = absender(ip)
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.gesamt >= maxVerbindung || z.jeIP[ip] >= maxJeIP {
		return nil, false
	}
	if z.jeIP == nil {
		z.jeIP = map[netip.Addr]int{}
	}
	z.gesamt++
	z.jeIP[ip]++
	return sync.OnceFunc(func() {
		z.mu.Lock()
		defer z.mu.Unlock()
		z.gesamt--
		if z.jeIP[ip]--; z.jeIP[ip] <= 0 {
			delete(z.jeIP, ip)
		}
	}), true
}

func (z *zaehler) verdaechtig(ip netip.Addr) bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.gesamt >= nachweisAb || z.jeIP[absender(ip)] >= nachweisJeIP
}

type gezaehlt struct {
	net.Conn
	frei func()
}

func (c *gezaehlt) Close() error {
	c.frei()
	return c.Conn.Close()
}

// absender fasst bei IPv6 einen ganzen Anschluss (/64) zusammen, denn dort hat
// jedes Gerät beliebig viele Adressen.
func absender(ip netip.Addr) netip.Addr {
	ip = ip.Unmap().WithZone("")
	if ip.Is6() {
		if p, err := ip.Prefix(64); err == nil {
			return p.Addr()
		}
	}
	return ip
}

// grenze zählt Anfragen je Minute: je Kennung bis limit, je Absender bis zum
// Fünffachen, weil sich eine Familie unterwegs oft eine Adresse teilt. Ohne
// Kennung zählt nur der Absender, dann aber mit dem einfachen limit.
type grenze struct {
	mu     sync.Mutex
	minute int64
	zahl   map[string]int
}

func (g *grenze) frei(ip netip.Addr, kennung string, limit int) bool {
	wer := absender(ip).String()
	g.mu.Lock()
	defer g.mu.Unlock()
	if m := time.Now().Unix() / 60; m != g.minute || g.zahl == nil {
		g.minute, g.zahl = m, map[string]int{}
	}
	if kennung == "" {
		g.zahl[wer]++
		return g.zahl[wer] <= limit
	}
	g.zahl["5"+wer]++
	g.zahl["k"+kennung]++
	return g.zahl["k"+kennung] <= limit && g.zahl["5"+wer] <= 5*limit
}
