package verbund

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

type server struct {
	*Verbund
	t     *testing.T
	adr   string
	daten string
	jetzt *time.Time
	// leitung darf Umschläge mitlesen, austauschen oder Antworten verlieren.
	leitung func(u Umschlag, weiter func(Umschlag) (Umschlag, error)) (Umschlag, error)
}

func neu(t *testing.T, name string, jetzt *time.Time) *server {
	v, err := Oeffne(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &server{Verbund: v, t: t, daten: `"` + name + `"`, jetzt: jetzt}
	v.MitPruefung = true
	v.Jetzt = func() time.Time { return *jetzt }
	v.Daten = func() ([]byte, error) { return []byte(s.daten), nil }
	v.Uebernimm = func(b []byte) error { s.daten = string(b); return nil }
	v.Melde = func() Meldung { return Meldung{Name: name} }
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var u Umschlag
		_ = json.NewDecoder(r.Body).Decode(&u)
		weiter := func(u Umschlag) (Umschlag, error) { return v.Beantworte(u, netip.MustParseAddr("192.168.1.3")) }
		var a Umschlag
		var err error
		if s.leitung != nil {
			a, err = s.leitung(u, weiter)
		} else {
			a, err = weiter(u)
		}
		if err != nil {
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]string{"fehler": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(a)
	}))
	t.Cleanup(h.Close)
	s.adr = strings.TrimPrefix(h.URL, "http://")
	return s
}

func paar(t *testing.T) (h, n *server) {
	jetzt := time.Now()
	return neu(t, "haupt", &jetzt), neu(t, "neben", &jetzt)
}

func (s *server) code() string {
	s.t.Helper()
	c, err := s.NeuerCode(s.adr)
	if err != nil {
		s.t.Fatal(err)
	}
	return c
}

func (s *server) tritt(code string) {
	s.t.Helper()
	if err := s.Tritt(context.Background(), code); err != nil {
		s.t.Fatal(err)
	}
}

func (s *server) eine() Pruefung {
	s.t.Helper()
	l := s.Pruefungen()
	if len(l) != 1 {
		s.t.Fatalf("Prüfungen: %+v", l)
	}
	return l[0]
}

func (s *server) ja(p Pruefung) {
	s.t.Helper()
	if err := s.Bestaetige(context.Background(), p.ID, p.Fingerabdruck); err != nil {
		s.t.Fatal(err)
	}
}

func koppel(t *testing.T, h, n *server) string {
	n.tritt(h.code())
	p := h.eine()
	h.ja(p)
	n.ja(p)
	if n.Folgt() == nil {
		t.Fatalf("nicht gekoppelt: %+v", n.Pruefungen())
	}
	return p.ID
}

func TestFingerabdruck(t *testing.T) {
	t.Parallel()
	for _, hauptZuerst := range []bool{true, false} {
		h, n := paar(t)
		n.tritt(h.code())
		a, b := h.eine(), n.eine()
		if a.Fingerabdruck != b.Fingerabdruck || len(a.Fingerabdruck) != 15 || !a.Haupt || b.Haupt || a.Name != "neben" {
			t.Fatalf("%+v %+v", a, b)
		}
		n.Gleiche(context.Background())
		if n.daten != `"neben"` || n.Folgt() != nil || len(h.Nebenserver()) != 0 {
			t.Fatal("Stand vor der Bestätigung herausgegeben")
		}
		if hauptZuerst {
			h.ja(b)
			if len(h.Nebenserver()) != 0 {
				t.Fatal("eine Bestätigung reicht dem Hauptserver")
			}
			n.ja(a)
		} else {
			n.ja(a)
			if n.Folgt() != nil || n.daten != `"neben"` || n.eine().Hinweis == "" || !h.eine().Gegenseite {
				t.Fatalf("eine Bestätigung reicht dem Nebenserver: %+v", n.Pruefungen())
			}
			h.ja(b)
			n.Gleiche(context.Background())
		}
		if n.Folgt() == nil || n.Folgt().Meldung.Name != "haupt" || n.daten != `"haupt"` || len(h.Nebenserver()) != 1 || len(h.Pruefungen())+len(n.Pruefungen()) != 0 {
			t.Fatalf("nicht gekoppelt: %+v %+v", n.Pruefungen(), h.Pruefungen())
		}
		roh, _ := json.Marshal([]any{h.Nebenserver(), n.Folgt(), h.Pruefungen()})
		if strings.Contains(string(roh), `"schluessel"`) || strings.Contains(string(roh), `"neu"`) || strings.Contains(string(roh), `"alt"`) {
			t.Errorf("Schlüssel sichtbar: %s", roh)
		}
		// Nach einem Neustart gilt die Kopplung weiter.
		v, err := Oeffne(strings.TrimSuffix(h.pfad, "verbund.json"))
		if err != nil || len(v.Nebenserver()) != 1 {
			t.Fatalf("%v %+v", err, v.Nebenserver())
		}
	}
}

func TestFalscherFingerabdruck(t *testing.T) {
	t.Parallel()
	h, n := paar(t)
	n.tritt(h.code())
	p := h.eine()
	for range maxVersuche {
		if h.Bestaetige(context.Background(), p.ID, "000 000 000 000") == nil {
			t.Fatal("falscher Fingerabdruck angenommen")
		}
	}
	if h.Bestaetige(context.Background(), p.ID, p.Fingerabdruck) == nil || !h.eine().Gescheitert {
		t.Error("Kopplung nicht verworfen")
	}
	n.ja(n.eine())
	if n.Folgt() != nil || n.daten != `"neben"` {
		t.Error("trotzdem gekoppelt")
	}
	n.Verwirf(p.ID)
	if len(n.Pruefungen()) != 0 {
		t.Error("nicht verworfen")
	}

	n.tritt(h.code())
	*h.jetzt = h.jetzt.Add(pruefGilt + time.Second)
	if len(h.Pruefungen())+len(n.Pruefungen()) != 0 {
		t.Error("Zeit nicht begrenzt")
	}
}

func TestZweiMitDemselbenCode(t *testing.T) {
	t.Parallel()
	h, n := paar(t)
	fremd := neu(t, "fremd", h.jetzt)
	c := h.code()
	fremd.tritt(c)
	if n.Tritt(context.Background(), c) == nil {
		t.Fatal("zweiter Beitritt angenommen")
	}
	if p := h.eine(); !p.Gescheitert || p.Fingerabdruck != "" {
		t.Errorf("%+v", p)
	}
	fremd.ja(fremd.eine())
	if fremd.Folgt() != nil || fremd.daten != `"fremd"` {
		t.Error("fremder Server hat den Stand")
	}
}

// Wer den Code abgefangen hat, kann sich weder für den Hauptserver noch
// unbemerkt für den Nebenserver ausgeben.
func TestDazwischen(t *testing.T) {
	t.Parallel()
	h, n := paar(t)
	boese := neu(t, "boese", h.jetzt)
	c := h.code()
	x, _ := liesCode(c)
	p, _ := ecdh.X25519().GenerateKey(rand.Reader)
	boese.offen[x.ID] = &kopplung{id: x.ID, code: x.Schluessel, privat: p, bis: h.jetzt.Add(time.Hour)}
	h.leitung = func(u Umschlag, weiter func(Umschlag) (Umschlag, error)) (Umschlag, error) {
		return boese.Beantworte(u, netip.MustParseAddr("192.168.1.66"))
	}
	if n.Tritt(context.Background(), c) == nil {
		t.Error("falscher Hauptserver angenommen")
	}
	n.Gleiche(context.Background())
	if n.Folgt() != nil || n.daten != `"neben"` || len(n.Pruefungen()) != 0 {
		t.Errorf("%+v", n.Pruefungen())
	}
	h.leitung = nil
	boese2 := neu(t, "neben", h.jetzt)
	boese2.tritt(c)
	boese2.Gleiche(context.Background())
	if boese2.Folgt() != nil || boese2.daten != `"neben"` || len(h.Nebenserver()) != 0 {
		t.Error("ohne Bestätigung gekoppelt")
	}
}

// Am Nebenserver genügt es, den Code einzufügen.
func TestEinmalBestaetigen(t *testing.T) {
	t.Parallel()
	h, n := paar(t)
	n.tritt(h.code())
	n.Gleiche(context.Background())
	if n.Folgt() != nil || !n.eine().Bestaetigt || h.eine().Bestaetigt {
		t.Fatalf("%+v %+v", n.eine(), h.eine())
	}
	h.ja(h.eine())
	n.Gleiche(context.Background())
	if n.Folgt() == nil || n.daten != `"haupt"` {
		t.Fatalf("nicht gekoppelt: %+v", n.Pruefungen())
	}
}

// Der Code eines älteren Hauptservers nennt keinen Schlüssel. Dann müssen
// weiter beide Seiten bestätigen.
func TestAlterCode(t *testing.T) {
	t.Parallel()
	h, n := paar(t)
	c, _ := liesCode(h.code())
	c.Punkt = nil
	roh, _ := json.Marshal(c)
	n.tritt(vorsatz + base64.RawURLEncoding.EncodeToString(roh))
	h.ja(h.eine())
	n.Gleiche(context.Background())
	if n.Folgt() != nil {
		t.Fatal("ohne eigene Bestätigung gekoppelt")
	}
	n.ja(n.eine())
	if n.Folgt() == nil {
		t.Fatalf("nicht gekoppelt: %+v", n.Pruefungen())
	}
}
func TestWiederholung(t *testing.T) {
	t.Parallel()
	h, n := paar(t)
	koppel(t, h, n)
	var alt Umschlag
	h.leitung = func(u Umschlag, weiter func(Umschlag) (Umschlag, error)) (Umschlag, error) {
		alt = u
		return weiter(u)
	}
	n.Gleiche(context.Background())
	if n.Folgt().Fehler != "" || alt.ID == "" {
		t.Fatalf("%+v", n.Folgt())
	}
	if _, err := h.Beantworte(alt, netip.MustParseAddr("192.168.1.66")); err == nil || h.Adressen()[0].String() != "192.168.1.3" {
		t.Errorf("Wiederholung angenommen: %v", h.Adressen())
	}
}

func TestSchluesselwechsel(t *testing.T) {
	t.Parallel()
	h, n := paar(t)
	id := koppel(t, h, n)
	gleiche := func(soll bool) {
		t.Helper()
		n.Gleiche(context.Background())
		if ok := n.Folgt().Fehler == ""; ok != soll {
			t.Fatalf("Abgleich: %+v", n.Folgt())
		}
	}
	gemeinsam := func() {
		t.Helper()
		_, a, haupt, ok1 := h.Gegenueber(id)
		_, b, neben, ok2 := n.Gegenueber(id)
		passt := func(x []byte, l [][]byte) bool {
			for _, y := range l {
				if string(x) == string(y) {
					return true
				}
			}
			return false
		}
		if !ok1 || !ok2 || !haupt || neben || !passt(a[0], b) || !passt(b[0], a) {
			t.Fatal("Herzschlag würde beim Wechsel abreißen")
		}
	}
	erster := string(h.d.Neben[0].Schluessel)
	gemeinsam()
	*h.jetzt = h.jetzt.Add(wechselAlle + time.Hour)
	gleiche(true)
	gemeinsam()
	gleiche(true)
	gemeinsam()
	if s := string(h.d.Neben[0].Schluessel); s == erster || s != string(n.d.Haupt.Schluessel) || h.d.Neben[0].Neu != nil || n.d.Haupt.Alt != nil {
		t.Fatal("nicht gewechselt")
	}

	// Die Antwort geht verloren.
	*h.jetzt = h.jetzt.Add(wechselAlle + time.Hour)
	h.leitung = func(u Umschlag, weiter func(Umschlag) (Umschlag, error)) (Umschlag, error) {
		_, _ = weiter(u)
		return u, Fehler("weg")
	}
	gleiche(false)
	h.leitung = nil
	gemeinsam()
	gleiche(true)
	gemeinsam()

	// Der Hauptserver kennt den neuen Schlüssel nicht mehr.
	h.d.Neben[0].Neu = nil
	gleiche(true)
	gleiche(true)
	gemeinsam()
	if string(h.d.Neben[0].Schluessel) != string(n.d.Haupt.Schluessel) {
		t.Error("Schlüssel verschieden")
	}
}

// Kopplungen aus der Zeit vor dem Fingerabdruck laufen weiter, offene Codes nicht.
func TestAlteKopplung(t *testing.T) {
	t.Parallel()
	h, n := paar(t)
	h.MitPruefung, n.MitPruefung = false, false
	n.tritt(h.code())
	offen := h.code()
	h.MitPruefung, n.MitPruefung = true, true
	h.daten = `"neuer"`
	n.Gleiche(context.Background())
	n.Gleiche(context.Background())
	if n.daten != `"neuer"` || n.Folgt().Fehler != "" {
		t.Errorf("%s %+v", n.daten, n.Folgt())
	}
	spaet := neu(t, "spaet", h.jetzt)
	spaet.MitPruefung = false
	if spaet.Tritt(context.Background(), offen) == nil || spaet.Tritt(context.Background(), h.code()) == nil {
		t.Error("Beitritt ohne Fingerabdruck")
	}
}

func TestAndereIPv6(t *testing.T) {
	t.Parallel()
	h, n := paar(t)
	adr := func(l ...string) func() []netip.Addr {
		var aus []netip.Addr
		for _, s := range l {
			aus = append(aus, netip.MustParseAddr(s))
		}
		return func() []netip.Addr { return aus }
	}
	h.adressen = adr("127.0.0.1", "::1", "192.168.1.2", "::ffff:192.168.1.2", "2001:db8::2", "fd00::2", "fe80::2%eth0")
	n.adressen = adr("2001:db8::3", "fd00::3", "fe80::3")
	if l := append(h.AndereIPv6(), n.AndereIPv6()...); len(l) != 0 {
		t.Errorf("ungekoppelt: %v", l)
	}
	koppel(t, h, n)
	n.Gleiche(context.Background())
	if l := h.AndereIPv6(); !slices.Equal(l, adr("fd00::3", "fe80::3")()) {
		t.Errorf("Hauptserver kennt %v", l)
	}
	if l := n.AndereIPv6(); !slices.Equal(l, adr("fd00::2", "fe80::2")()) {
		t.Errorf("Nebenserver kennt %v", l)
	}
	// Auch was der andere schickt, wird gesiebt.
	h.mu.Lock()
	h.d.Neben[0].Meldung.IPv6 = adr("2001:db8::9", "fd00::9")()
	h.mu.Unlock()
	if l := h.AndereIPv6(); !slices.Equal(l, adr("fd00::9")()) {
		t.Errorf("ungesiebt: %v", l)
	}
}
