package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/miekg/dns"

	"dnsblocker/internal/dnsdienst"
	"dnsblocker/internal/einstellungen"
)

func TestListenNetz(t *testing.T) {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var fragen atomic.Int32
	srv := &dns.Server{PacketConn: c, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, q *dns.Msg) {
		fragen.Add(1)
		m := new(dns.Msg).SetReply(q)
		if q.Question[0].Qtype == dns.TypeA {
			rr, _ := dns.NewRR(q.Question[0].Name + " 60 IN A 127.0.0.1")
			m.Answer = []dns.RR{rr}
		}
		_ = w.WriteMsg(m)
	})}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "liste") }))
	t.Cleanup(web.Close)
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(web.URL, "http://"))

	e := einstellungen.Vorgabe()
	e.Aufloesung.Anbieter = []einstellungen.Anbieter{{Name: "Test", Adresse: c.LocalAddr().String(), Klartext: true}}
	l := &listenNetz{einst: func() *einstellungen.Einstellungen { return e }}
	hole := func() error {
		cl := l.client("")
		r, err := cl.Get("http://liste.invalid:" + port + "/")
		if err == nil {
			_ = r.Body.Close()
		}
		return err
	}
	e.Aufloesung.ListenDNS = e.Aufloesung.Anbieter[0].Adresse
	if hole() == nil || fragen.Load() != 0 {
		t.Error("fragt den Anbieter, bevor der DNS-Dienst läuft")
	}
	l.reserve.Store(new(dnsdienst.Reserve))
	if err := hole(); err != nil || fragen.Load() == 0 {
		t.Errorf("über den Anbieter: %v, %d Fragen", err, fragen.Load())
	}
	for _, wahl := range []string{"", "192.0.2.1:53"} {
		vorher := fragen.Load()
		e.Aufloesung.ListenDNS = wahl
		if hole() == nil || fragen.Load() != vorher {
			t.Errorf("Wahl %q fragt den Anbieter", wahl)
		}
	}
}
