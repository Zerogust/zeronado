package proxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

var errZiel = errors.New("Ziel nicht erlaubt")

func bereiche(l ...string) []netip.Prefix {
	aus := make([]netip.Prefix, len(l))
	for i, s := range l {
		aus[i] = netip.MustParsePrefix(s)
	}
	return aus
}

var (
	// immerZu ist der Rechner selbst und alles, was kein Webserver sein kann.
	immerZu = bereiche("0.0.0.0/8", "127.0.0.0/8", "169.254.0.0/16", "224.0.0.0/4", "240.0.0.0/4", "::/128", "::1/128", "fe80::/10", "ff00::/8", "2001::/32")
	intern  = bereiche("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "198.18.0.0/15", "fc00::/7", "fec0::/10", "64:ff9b:1::/48")
	nat64   = netip.MustParsePrefix("64:ff9b::/96")
	sechsZu = netip.MustParsePrefix("2002::/16")
	altV4   = netip.MustParsePrefix("::/96")
)

func in(l []netip.Prefix, ip netip.Addr) bool {
	return slices.ContainsFunc(l, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// eigeneAdressen merkt sich kurz, welche Adressen der Server hat.
type eigeneAdressen struct {
	mu    sync.Mutex
	stand time.Time
	netze []netip.Prefix
}

func (e *eigeneAdressen) lies() []netip.Prefix {
	e.mu.Lock()
	defer e.mu.Unlock()
	if time.Since(e.stand) > 30*time.Second {
		alle, err := net.InterfaceAddrs()
		if err != nil {
			return e.netze
		}
		e.netze = nil
		for _, a := range alle {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				e.netze = append(e.netze, p)
			}
		}
		e.stand = time.Now()
	}
	return e.netze
}

// zielErlaubt prüft eine Adresse, nachdem der Name aufgelöst ist.
func (d *Dienst) zielErlaubt(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	if !ip.IsValid() || in(immerZu, ip) {
		return false
	}
	// In manchen IPv6-Adressen steckt eine IPv4-Adresse.
	if ip.Is6() {
		b := ip.As16()
		switch {
		case nat64.Contains(ip), altV4.Contains(ip):
			return d.zielErlaubt(netip.AddrFrom4([4]byte(b[12:])))
		case sechsZu.Contains(ip):
			return d.zielErlaubt(netip.AddrFrom4([4]byte(b[2:6])))
		}
	}
	e := d.e.Load()
	if s, _, ok := teile(e.Server, "1"); ok && s == ip.String() {
		return false
	}
	eigenes := in(intern, ip)
	for _, p := range d.eigene.lies() {
		if p.Addr().Unmap() == ip {
			return false
		}
		// Auch mit öffentlicher IPv6-Adresse steht der Nachbar im Heimnetz.
		eigenes = eigenes || p.Contains(ip)
	}
	return !eigenes || e.InterneZiele
}

// waehle verbindet nur mit Adressen, die es selbst geprüft hat. Ein Name, der
// beim zweiten Nachschlagen woanders hinzeigt, hilft deshalb nicht weiter.
func (d *Dienst) waehle(ctx context.Context, netz, adresse string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(adresse)
	if err != nil {
		return nil, err
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else {
		ctx, ende := context.WithTimeout(ctx, 10*time.Second)
		defer ende()
		if d.Aufloesen != nil {
			var von netip.Addr
			if l, ok := ctx.Value(ctxLeitung{}).(*leitung); ok {
				von = l.ip
			}
			ips, err = d.Aufloesen(ctx, von, host)
		} else {
			ips, err = net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("%s hat keine Adresse", host)
		}
	}
	ips = slices.DeleteFunc(slices.Clone(ips), func(ip netip.Addr) bool { return !d.zielErlaubt(ip) })
	if len(ips) == 0 {
		return nil, errZiel
	}
	return d.schnellste(ctx, netz, ips[:min(len(ips), 6)], port)
}

// schnellste versucht die Adressen leicht versetzt. So bremst ein kaputtes
// IPv6 nicht.
func (d *Dienst) schnellste(ctx context.Context, netz string, ips []netip.Addr, port string) (net.Conn, error) {
	ctx, ende := context.WithCancel(ctx)
	defer ende()
	type ergebnis struct {
		c   net.Conn
		err error
	}
	alle := make(chan ergebnis, len(ips))
	gestartet, zurueck := 0, 0
	starte := func() {
		ziel := net.JoinHostPort(ips[gestartet].Unmap().String(), port)
		gestartet++
		go func() {
			c, err := d.verbinder(ctx, netz, ziel)
			alle <- ergebnis{c, err}
		}()
	}
	starte()
	takt := time.NewTicker(250 * time.Millisecond)
	defer takt.Stop()
	var fehler error
	for zurueck < len(ips) {
		select {
		case <-takt.C:
			if gestartet < len(ips) {
				starte()
			}
		case e := <-alle:
			zurueck++
			if e.err == nil {
				// Nachzügler wieder schließen.
				go func(n int) {
					for range n {
						if x := <-alle; x.c != nil {
							_ = x.c.Close()
						}
					}
				}(gestartet - zurueck)
				return e.c, nil
			}
			fehler = errors.Join(fehler, e.err)
			if gestartet < len(ips) {
				starte()
			}
		}
	}
	return nil, fehler
}

// teile zerlegt "host:port" und bringt den Namen in eine einheitliche Form.
// Ungewöhnliche Zeichen lehnt es ab, sie dienen nur dem Verwirren.
func teile(s, vorgabe string) (host, port string, ok bool) {
	host, port = s, vorgabe
	if ip, err := netip.ParseAddr(strings.Trim(s, "[]")); err == nil {
		return ip.WithZone("").String(), port, true
	}
	if i := strings.LastIndexByte(s, ':'); i >= 0 {
		var err error
		if host, port, err = net.SplitHostPort(s); err != nil {
			return "", "", false
		}
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return "", "", false
	}
	port = strconv.FormatUint(n, 10)
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.WithZone("").String(), port, true
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" || len(host) > 253 {
		return "", "", false
	}
	for teil := range strings.SplitSeq(host, ".") {
		if teil == "" || len(teil) > 63 {
			return "", "", false
		}
	}
	for i := range len(host) {
		if c := host[i]; !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return "", "", false
		}
	}
	return host, port, true
}

func istIP(h string) bool {
	_, err := netip.ParseAddr(h)
	return err == nil
}

// unter meldet, ob host eine der Domains ist oder darunter liegt.
func unter(l []string, host string) bool {
	return slices.ContainsFunc(l, func(d string) bool {
		return host == d || len(host) > len(d) && strings.HasSuffix(host, d) && host[len(host)-len(d)-1] == '.'
	})
}
