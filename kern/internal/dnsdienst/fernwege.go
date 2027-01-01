package dnsdienst

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/miekg/dns"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"

	"dnsblocker/internal/einstellungen"
)

const (
	fernRuhe = 30 * time.Second
	// Eine stehende Verbindung kann unbemerkt tot sein, etwa nach einem neuen
	// Netz. Dann bleibt noch Zeit für eine frische.
	fernAlt = 800 * time.Millisecond
	// Manche Netze verwerfen UDP. So lange wartet eine frische Verbindung
	// höchstens darauf, und so lange danach gilt gleich der Weg über TCP.
	udpWarten = 1200 * time.Millisecond
	udpPause  = time.Minute
	maxFern   = 64
	dohTyp    = "application/dns-message"
)

// fernweg ist eine offene Verbindung zu einem Anbieter über HTTPS, HTTP/3 oder
// QUIC. Mehrere Fragen dürfen gleichzeitig laufen.
type fernweg interface {
	frage(ctx context.Context, roh []byte) ([]byte, error)
	schliesse()
}

type fernwege struct {
	mu    sync.Mutex
	offen map[string]fernweg
	// ohneUDP merkt sich, bis wann QUIC und HTTP/3 zu einem Anbieter ruhen.
	ohneUDP map[string]time.Time
}

func fernName(x einstellungen.Anbieter) string {
	return x.Protokoll + "|" + x.Adresse + "|" + x.TLSName + "|" + x.Pfad
}

// ueberTCP ist derselbe Anbieter an derselben Adresse ohne UDP. Der Port ist
// bei beiden gleich: 853 für QUIC und TLS, 443 für HTTP/3 und HTTPS.
func ueberTCP(x einstellungen.Anbieter) einstellungen.Anbieter {
	switch x.Protokoll {
	case einstellungen.ProtQUIC:
		x.Protokoll = einstellungen.ProtTLS
	case einstellungen.ProtHTTP3:
		x.Protokoll = einstellungen.ProtHTTPS
	}
	return x
}

func (w *fernwege) udpRuht(name string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return time.Now().Before(w.ohneUDP[name])
}

func (w *fernwege) merkeUDP(name string, geht bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if geht {
		delete(w.ohneUDP, name)
		return
	}
	if w.ohneUDP == nil || len(w.ohneUDP) > maxFern {
		w.ohneUDP = map[string]time.Time{}
	}
	w.ohneUDP[name] = time.Now().Add(udpPause)
}

// hole liefert die offene Verbindung oder legt eine an.
func (w *fernwege) hole(name string, neu func() fernweg) (v fernweg, frisch bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if v, da := w.offen[name]; da {
		return v, false
	}
	if len(w.offen) >= maxFern { // Reste alter Einstellungen
		for n, v := range w.offen {
			delete(w.offen, n)
			spaeterZu(v)
		}
	}
	if w.offen == nil {
		w.offen = map[string]fernweg{}
	}
	v = neu()
	w.offen[name] = v
	return v, true
}

func (w *fernwege) vergiss(name string, v fernweg) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.offen[name] == v {
		delete(w.offen, name)
		spaeterZu(v)
	}
}

// spaeterZu lässt andere Fragen auf derselben Verbindung noch zu Ende laufen.
func spaeterZu(v fernweg) { time.AfterFunc(anbieterWarten, v.schliesse) }

func (w *fernwege) frage(ctx context.Context, x einstellungen.Anbieter, cfg *tls.Config, f *dns.Msg) (*dns.Msg, error) {
	// Die Nummer ist hier überflüssig und wäre nur ein Merkmal zum
	// Wiedererkennen (RFC 8484 Abschnitt 4.1, RFC 9250 Abschnitt 4.2.1).
	f.Id = 0
	roh, err := f.Pack()
	if err != nil {
		return nil, err
	}
	name := fernName(x)
	for {
		v, frisch := w.hole(name, func() fernweg { return neuerFernweg(x, cfg) })
		versuch, stopp := ctx, context.CancelFunc(func() {})
		if !frisch {
			versuch, stopp = context.WithTimeout(ctx, fernAlt)
		} else if x.Protokoll != einstellungen.ProtHTTPS {
			versuch, stopp = context.WithTimeout(ctx, udpWarten)
		}
		b, err := v.frage(versuch, roh)
		stopp()
		if err == nil {
			m := new(dns.Msg)
			if err := m.Unpack(b); err != nil {
				return nil, err
			}
			return m, nil
		}
		if errors.Is(err, errAnbieter) || errors.Is(ctx.Err(), context.Canceled) {
			return nil, err // Die Verbindung selbst ist in Ordnung.
		}
		w.vergiss(name, v)
		if frisch || ctx.Err() != nil {
			return nil, err
		}
	}
}

func neuerFernweg(x einstellungen.Anbieter, cfg *tls.Config) fernweg {
	qc := &quic.Config{HandshakeIdleTimeout: anbieterWarten, MaxIdleTimeout: fernRuhe, MaxIncomingStreams: -1}
	switch x.Protokoll {
	case einstellungen.ProtQUIC:
		cfg.NextProtos = []string{"doq"}
		qc.MaxIncomingUniStreams = -1
		return &quicweg{adresse: x.Adresse, tls: cfg, quic: qc, sperre: make(chan struct{}, 1)}
	case einstellungen.ProtHTTP3:
		return neuerWebweg(x, &http3.Transport{TLSClientConfig: cfg, QUICConfig: qc, DisableCompression: true, MaxResponseHeaderBytes: 16 << 10,
			Dial: func(ctx context.Context, _ string, t *tls.Config, q *quic.Config) (*quic.Conn, error) {
				return quic.DialAddr(ctx, x.Adresse, t, q)
			}})
	}
	return neuerWebweg(x, &http.Transport{TLSClientConfig: cfg, ForceAttemptHTTP2: true, DisableCompression: true, MaxResponseHeaderBytes: 16 << 10, MaxIdleConnsPerHost: maxRuhende, IdleConnTimeout: fernRuhe,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "tcp", x.Adresse)
		}})
}

// webweg fragt über HTTPS (RFC 8484), je nach Transport mit HTTP/2 oder HTTP/3.
// Die Adresse steht fest, der Name dient nur zur Prüfung des Zertifikats.
type webweg struct {
	url string
	t   http.RoundTripper
}

func neuerWebweg(x einstellungen.Anbieter, t http.RoundTripper) *webweg {
	host, pfad := x.TLSName, x.Pfad
	if _, port, err := net.SplitHostPort(x.Adresse); err == nil && port != "443" {
		host = net.JoinHostPort(host, port)
	}
	if pfad == "" {
		pfad = einstellungen.PfadVorgabe
	}
	return &webweg{"https://" + host + pfad, t}
}

func (w *webweg) frage(ctx context.Context, roh []byte) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, bytes.NewReader(roh))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", dohTyp)
	r.Header.Set("Accept", dohTyp)
	r.Header.Set("User-Agent", "") // verriete sonst das Programm
	// Ohne http.Client gibt es weder Umleitungen noch Cookies.
	a, err := w.t.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	defer a.Body.Close()
	b, err := io.ReadAll(io.LimitReader(a.Body, dns.MaxMsgSize+1))
	if err != nil {
		return nil, err
	}
	if typ, _, _ := mime.ParseMediaType(a.Header.Get("Content-Type")); a.StatusCode != http.StatusOK || typ != dohTyp || len(b) > dns.MaxMsgSize {
		return nil, fmt.Errorf("%w: %s", errAnbieter, a.Status)
	}
	return b, nil
}

func (w *webweg) schliesse() {
	if c, ok := w.t.(io.Closer); ok {
		_ = c.Close()
	} else if c, ok := w.t.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

// quicweg fragt über DNS over QUIC (RFC 9250), jede Frage in einem eigenen Strom.
type quicweg struct {
	adresse string
	tls     *tls.Config
	quic    *quic.Config
	sperre  chan struct{} // hält, wer c liest oder neu wählt
	c       *quic.Conn
	zu      bool
}

// Fehlernummern nach RFC 9250, Abschnitt 4.3.
const (
	doqOhneFehler  = 0
	doqAbgebrochen = 3
)

func (q *quicweg) verbinde(ctx context.Context) (*quic.Conn, error) {
	select {
	case q.sperre <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-q.sperre }()
	if q.c != nil && q.c.Context().Err() == nil {
		return q.c, nil
	}
	if q.zu {
		return nil, net.ErrClosed
	}
	c, err := quic.DialAddr(ctx, q.adresse, q.tls, q.quic)
	if err != nil {
		return nil, err
	}
	q.c = c
	return c, nil
}

func (q *quicweg) frage(ctx context.Context, roh []byte) ([]byte, error) {
	c, err := q.verbinde(ctx)
	if err != nil {
		return nil, err
	}
	s, err := c.OpenStreamSync(ctx)
	if err != nil {
		return nil, err
	}
	brich := func() { s.CancelRead(doqAbgebrochen); s.CancelWrite(doqAbgebrochen) }
	stopp := context.AfterFunc(ctx, brich)
	defer stopp()
	gescheitert := func(err error) ([]byte, error) {
		brich()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if _, err := s.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(roh))), roh...)); err != nil {
		return gescheitert(err)
	}
	if err := s.Close(); err != nil { // Erst das Ende macht die Frage vollständig.
		return gescheitert(err)
	}
	var kopf [2]byte
	if _, err := io.ReadFull(s, kopf[:]); err != nil {
		return gescheitert(err)
	}
	b := make([]byte, binary.BigEndian.Uint16(kopf[:]))
	if _, err := io.ReadFull(s, b); err != nil {
		return gescheitert(err)
	}
	s.CancelRead(doqOhneFehler) // Mehr als eine Antwort gibt es nicht.
	return b, nil
}

func (q *quicweg) schliesse() {
	q.sperre <- struct{}{}
	defer func() { <-q.sperre }()
	if q.zu = true; q.c != nil {
		_ = q.c.CloseWithError(doqOhneFehler, "")
	}
}
