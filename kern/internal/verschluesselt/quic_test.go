package verschluesselt

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

func (u *umgebung) doq(t *testing.T, sni string) *quic.Conn {
	t.Helper()
	ctx, stopp := context.WithTimeout(t.Context(), ende)
	defer stopp()
	c, err := quic.DialAddr(ctx, u.e.DoT, &tls.Config{RootCAs: u.pool, ServerName: sni, NextProtos: []string{"doq"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseWithError(0, "") })
	return c
}

func frageDoQ(c *quic.Conn, b []byte) (*dns.Msg, error) {
	ctx, stopp := context.WithTimeout(context.Background(), ende)
	defer stopp()
	s, err := c.OpenStreamSync(ctx)
	if err != nil {
		return nil, err
	}
	_ = s.SetDeadline(time.Now().Add(ende))
	if _, err := s.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...)); err != nil {
		return nil, err
	}
	_ = s.Close()
	x, err := io.ReadAll(s)
	if err != nil {
		return nil, err
	}
	if len(x) < 2 || int(binary.BigEndian.Uint16(x)) != len(x)-2 {
		return nil, errors.New("falsche Länge")
	}
	m := new(dns.Msg)
	return m, m.Unpack(x[2:])
}

func TestDoQ(t *testing.T) {
	t.Parallel()
	u := starte(t, nil)
	c := u.doq(t, k1+"."+name)
	_, langsam := anfrage(t, "langsam.example.")
	_, schnell := anfrage(t, "schnell.example.")
	fertig := make(chan string, 2)
	for n, b := range map[string][]byte{"langsam": langsam, "schnell": schnell} {
		go func() {
			if m, err := frageDoQ(c, b); err != nil || len(m.Answer) != 1 {
				fertig <- "Fehler bei " + n
				return
			}
			fertig <- n
		}()
	}
	if a, b := <-fertig, <-fertig; a != "schnell" || b != "langsam" {
		t.Errorf("Reihenfolge %s, %s", a, b)
	}
	if u.kennung.Load() != "127.0.0.1 "+k1 {
		t.Errorf("Rückruf bekam %q", u.kennung.Load())
	}

	// Eine unbrauchbare Länge bricht nur diese eine Frage ab.
	s, err := c.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	_ = s.SetDeadline(time.Now().Add(ende))
	_, _ = s.Write([]byte{0, 1, 0})
	var abbruch *quic.StreamError
	if _, err := io.ReadAll(s); !errors.As(err, &abbruch) || abbruch.ErrorCode != doqVerstoss {
		t.Errorf("Kurze Frage: %v", err)
	}
	if _, err := frageDoQ(c, schnell); err != nil {
		t.Errorf("Danach geht nichts mehr: %v", err)
	}

	for _, sni := range []string{name, k2 + "." + name, "falsch." + name} {
		if m, err := frageDoQ(u.doq(t, sni), schnell); err == nil {
			t.Errorf("SNI %q bekam eine Antwort: %v", sni, m)
		}
	}
	e := u.e
	e.Zugaenge = nil
	if err := u.Setze(e); err != nil {
		t.Fatal(err)
	}
	if _, err := frageDoQ(c, schnell); err == nil {
		t.Error("Entzogener Zugang bekam eine Antwort")
	}
}

func TestDoQGrenze(t *testing.T) {
	t.Parallel()
	u := starte(t, func(e *Einstellungen) { e.Erlaubt, e.Limit = []string{"127.0.0.0/8"}, 3 })
	c := u.doq(t, name)
	_, b := anfrage(t, "seite.example.")
	rcodes := []int{}
	for range 4 {
		m, err := frageDoQ(c, b)
		if err != nil {
			t.Fatal(err)
		}
		rcodes = append(rcodes, m.Rcode)
	}
	if rcodes[0] != 0 || rcodes[3] != dns.RcodeRefused && time.Now().Second() > 5 {
		t.Errorf("%v", rcodes)
	}
}

// Ein Absender bekommt höchstens maxJeIP Verbindungen, und geschlossene geben
// ihren Platz wieder frei.
func TestDoQVerbindungen(t *testing.T) {
	t.Parallel()
	u := starte(t, nil)
	_, b := anfrage(t, "seite.example.")
	var l []*quic.Conn
	for range maxJeIP {
		l = append(l, u.doq(t, k1+"."+name))
	}
	waehle := func() error {
		ctx, stopp := context.WithTimeout(t.Context(), time.Second)
		defer stopp()
		c, err := quic.DialAddr(ctx, u.e.DoT, &tls.Config{RootCAs: u.pool, ServerName: k1 + "." + name, NextProtos: []string{"doq"}}, nil)
		if err == nil {
			_, err = frageDoQ(c, b)
			_ = c.CloseWithError(0, "")
		}
		return err
	}
	if waehle() == nil {
		t.Error("Eine Verbindung zu viel")
	}
	if _, err := frageDoQ(l[0], b); err != nil {
		t.Errorf("Bestehende Verbindung gestört: %v", err)
	}
	for _, c := range l {
		_ = c.CloseWithError(0, "")
	}
	for bis := time.Now().Add(ende); waehle() != nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(bis) {
			t.Fatal("Freie Plätze werden nicht vergeben")
		}
	}
}

func TestHTTP3(t *testing.T) {
	t.Parallel()
	u := starte(t, func(e *Einstellungen) { e.DoHPort = 8443 })
	tr := &http3.Transport{TLSClientConfig: &tls.Config{RootCAs: u.pool, ServerName: name}}
	t.Cleanup(func() { _ = tr.Close() })
	c, basis := &http.Client{Timeout: ende, Transport: tr}, "https://"+u.e.DoH+"/dns-query/"
	_, b := anfrage(t, "seite.example.")
	a, x := hole(t, c, "POST", basis+k1, dnsTyp, b)
	r := new(dns.Msg)
	if err := r.Unpack(x); a.StatusCode != 200 || a.ProtoMajor != 3 || err != nil || len(r.Answer) != 1 {
		t.Fatalf("%s %s %v", a.Proto, a.Status, err)
	}
	if u.kennung.Load() != "127.0.0.1 "+k1 {
		t.Errorf("Rückruf bekam %q", u.kennung.Load())
	}
	for _, f := range []struct {
		pfad   string
		b      []byte
		status int
	}{{k2, b, 404}, {"", b, 404}, {k1, make([]byte, maxAnfrage+1), 413}, {k1, []byte("Unsinn"), 400}} {
		if a, _ := hole(t, c, "POST", basis+f.pfad, dnsTyp, f.b); a.StatusCode != f.status {
			t.Errorf("%q: %s statt %d", f.pfad, a.Status, f.status)
		}
	}
	// Über TCP erfährt der Browser, dass es auch HTTP/3 gibt.
	if a, _ := hole(t, u.client(t), "POST", basis+k1, dnsTyp, b); a.Header.Get("Alt-Svc") != `h3=":8443"; ma=3600` {
		t.Errorf("Alt-Svc %q", a.Header.Get("Alt-Svc"))
	}
}

func TestQUICAus(t *testing.T) {
	t.Parallel()
	u := starte(t, nil)
	e := u.e
	e.QUIC = false
	if err := u.Setze(e); err != nil {
		t.Fatal(err)
	}
	u.warte(t, func(z Zustand) bool { return z.DoH && z.DoT && !z.HTTP3 && !z.DoQ && z.Fehler == "" })
	for _, a := range []string{e.DoH, e.DoT} { // Die Ports sind wieder frei.
		pc, err := net.ListenPacket("udp", a)
		if err != nil {
			t.Fatal(err)
		}
		_ = pc.Close()
	}
	_, b := anfrage(t, "seite.example.")
	if a, _ := hole(t, u.client(t), "POST", "https://"+e.DoH+"/dns-query/"+k1, dnsTyp, b); a.StatusCode != 200 || a.Header.Get("Alt-Svc") != "" {
		t.Errorf("%s, Alt-Svc %q", a.Status, a.Header.Get("Alt-Svc"))
	}
	belegt, err := net.ListenPacket("udp", e.DoT)
	if err != nil {
		t.Fatal(err)
	}
	defer belegt.Close()
	e.QUIC = true
	if err := u.Setze(e); err != nil {
		t.Fatal(err)
	}
	u.warte(t, func(z Zustand) bool {
		return z.DoH && z.DoT && z.HTTP3 && !z.DoQ && strings.Contains(z.Fehler, "nicht öffnen")
	})
}
