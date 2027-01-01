package ausfall

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

var vip = netip.MustParseAddr("192.168.1.5")

// welt ist ein kleines Netz mit künstlicher Uhr.
type welt struct {
	mu       sync.Mutex
	server   []*rechner
	getrennt bool   // Kabel zwischen beiden
	ohneHerz bool   // eine Firewall schluckt den Herzschlag
	fremd    string // MAC eines fremden Geräts mit der Adresse
	verlust  float64
	mit      [][]byte // mitgeschnitten
}

type rechner struct {
	*Dienst
	w       *welt
	ip      netip.Addr
	mac     string
	e       Einstellungen
	s       [][]byte
	haupt   bool
	guete   Guete
	defekt  error
	bis     time.Time // so lange trägt der Kernel die Adresse
	gemeldt int
	post    chan []byte
	weg     *bool // Programm hart beendet
	stopp   func()
	pfad    string // des Verlaufs, darf fehlen
	fertig  chan struct{}
}

func neueWelt() *welt {
	w := &welt{}
	for i, haupt := range []bool{true, false} {
		w.server = append(w.server, &rechner{w: w, ip: netip.AddrFrom4([4]byte{192, 168, 1, byte(2 + i)}), mac: string(rune('A' + i)),
			haupt: haupt, guete: Gesund, s: [][]byte{[]byte("0123456789abcdef0123456789abcdef")},
			e: Einstellungen{An: true, Partner: "k", Adresse: vip}})
	}
	return w
}

func (r *rechner) anderer() *rechner {
	if r == r.w.server[0] {
		return r.w.server[1]
	}
	return r.w.server[0]
}

func sperre[T any](r *rechner, f func() T) T {
	r.w.mu.Lock()
	defer r.w.mu.Unlock()
	return f()
}

func (r *rechner) starte() { r.starteMit(nil) }

func (r *rechner) starteMit(nachpruefen func()) {
	r.weg, r.post, r.fertig = new(bool), make(chan []byte, 100), make(chan struct{})
	r.Dienst = Neu(func() Einstellungen { return sperre(r, func() Einstellungen { return r.e }) },
		func(string) (netip.Addr, [][]byte, bool, bool) {
			return r.anderer().ip, sperre(r, func() [][]byte { return r.s }), r.haupt, true
		},
		func(context.Context) Guete { return sperre(r, func() Guete { return r.guete }) })
	r.Name, r.Programm, r.Nachpruefen = r.mac, "1."+r.mac, nachpruefen
	if r.pfad != "" {
		if err := r.Lade(r.pfad); err != nil {
			panic(err)
		}
	}
	weg, post := r.weg, r.post
	r.netzwerk = func(string, []netip.Addr) (netz, error) {
		return &simnetz{r, weg}, sperre(r, func() error { r.bis = time.Time{}; return nil })
	}
	r.leitung = func(int) (leitung, error) { return &simleitung{r, weg, post, make(chan struct{})}, nil }
	r.fern = func(context.Context, netip.Addr) bool { return true }
	ctx, stopp := context.WithCancel(context.Background())
	r.stopp = stopp
	fertig := r.fertig
	go func() { r.Laufe(ctx); close(fertig) }()
}

// beende hält das Programm an, hart wie bei SIGKILL oder sauber.
func (r *rechner) beende(hart bool) {
	sperre(r, func() any { *r.weg = hart; return nil })
	r.stopp()
	<-r.fertig
}

func (w *welt) halter() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	aus := ""
	for _, r := range w.server {
		if time.Now().Before(r.bis) {
			aus += r.mac
		}
	}
	return aus
}

func (w *welt) setze(f func()) { w.mu.Lock(); defer w.mu.Unlock(); f() }

type simnetz struct {
	r   *rechner
	weg *bool
}

func (n *simnetz) setze(_ netip.Addr, d time.Duration) error {
	return sperre(n.r, func() error {
		if n.r.defekt == nil && !*n.weg {
			n.r.bis = time.Now().Add(d)
		}
		return n.r.defekt
	})
}

func (n *simnetz) nimm(netip.Addr) error {
	return sperre(n.r, func() error {
		if !*n.weg {
			n.r.bis = time.Time{}
		}
		return nil
	})
}

func (n *simnetz) melde(netip.Addr) error {
	return sperre(n.r, func() error { n.r.gemeldt++; return nil })
}

func (n *simnetz) vergeben(ctx context.Context, _ netip.Addr) (string, error) {
	time.Sleep(600 * time.Millisecond)
	return sperre(n.r, func() string {
		if a := n.r.anderer(); !n.r.w.getrennt && time.Now().Before(a.bis) {
			return a.mac
		}
		return n.r.w.fremd
	}), nil
}

func (n *simnetz) schliesse() {}

type simleitung struct {
	r    *rechner
	weg  *bool
	post chan []byte
	zu   chan struct{}
}

func (l *simleitung) sende(b []byte, an netip.AddrPort) error {
	l.r.w.mu.Lock()
	defer l.r.w.mu.Unlock()
	w, a := l.r.w, l.r.anderer()
	if *l.weg || w.getrennt || w.ohneHerz || a.ip != an.Addr() || a.post == nil || rand.Float64() < w.verlust {
		return nil
	}
	w.mit = append(w.mit, b)
	select {
	case a.post <- b:
	default:
	}
	return nil
}

func (l *simleitung) empfange() ([]byte, error) {
	select {
	case b := <-l.post:
		return b, nil
	case <-l.zu:
		return nil, errors.New("zu")
	}
}

func (l *simleitung) schliesse() { close(l.zu) }

func spiele(t *testing.T, f func(t *testing.T, w *welt, a, b *rechner)) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := neueWelt()
		a, b := w.server[0], w.server[1]
		a.starte()
		b.starte()
		defer func() { a.beende(false); b.beende(false) }()
		time.Sleep(8 * time.Second)
		if w.halter() != "A" || !a.Haelt() || b.Haelt() || b.Zustand().Stufe != "bereit" {
			t.Fatalf("Start: %q %+v %+v", w.halter(), a.Zustand(), b.Zustand())
		}
		f(t, w, a, b)
	})
}

// binnen wartet, bis genau soll die Adresse hält, und prüft, dass es so bleibt.
func (w *welt) binnen(t *testing.T, soll string, frist time.Duration) {
	t.Helper()
	start := time.Now()
	for w.halter() != soll {
		if time.Since(start) > frist {
			t.Fatalf("nach %s hält %q statt %q\n%+v\n%+v", frist, w.halter(), soll, w.server[0].Zustand(), w.server[1].Zustand())
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Logf("%q nach %s", soll, time.Since(start))
	w.bleibt(t, soll, 2*time.Minute)
}

// binnenNur wartet wie binnen, ohne danach zu prüfen, ob es so bleibt.
func (w *welt) binnenNur(t *testing.T, soll string, frist time.Duration) {
	t.Helper()
	for start := time.Now(); w.halter() != soll; time.Sleep(50 * time.Millisecond) {
		if time.Since(start) > frist {
			t.Fatalf("nach %s hält %q statt %q", frist, w.halter(), soll)
		}
	}
}

func (w *welt) bleibt(t *testing.T, soll string, dauer time.Duration) {
	t.Helper()
	for range dauer / (100 * time.Millisecond) {
		if h := w.halter(); h != soll {
			t.Fatalf("springt zu %q", h)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestAusfallUndRueckkehr(t *testing.T) {
	spiele(t, func(t *testing.T, w *welt, a, b *rechner) {
		// Strom weg: Auch der Kernel antwortet nicht mehr.
		a.beende(true)
		w.setze(func() { a.bis = time.Time{} })
		w.binnen(t, "B", 4*time.Second)
		if b.gemeldt < 3 || b.Zustand().PartnerDa {
			t.Errorf("%d %+v", b.gemeldt, b.Zustand())
		}
		// Der Hauptserver bekommt sie zurück, aber erst wenn er stabil läuft.
		a.starte()
		w.bleibt(t, "B", rueckFrist-5*time.Second)
		if a.Zustand().Stufe != "bereit" || a.DarfDHCP() || !b.DarfDHCP() || !strings.Contains(b.Zustand().Text, "nach 30 Sekunden") {
			t.Errorf("%+v\n%+v", a.Zustand(), b.Zustand())
		}
		w.binnen(t, "A", 15*time.Second)
		if g := a.Verlauf()[0].Grund; !strings.Contains(g, "ist wieder da") {
			t.Error(g)
		}
		// Fällt er gleich wieder aus, muss er sich länger beweisen.
		a.beende(false)
		w.binnenNur(t, "B", time.Second)
		a.starte()
		w.bleibt(t, "B", rueckWackelt-5*time.Second)
		w.binnen(t, "A", 20*time.Second)
	})
}

func TestAbsturz(t *testing.T) {
	spiele(t, func(t *testing.T, w *welt, a, _ *rechner) {
		a.beende(true) // Der Kernel trägt die Adresse noch, bis sie abläuft.
		w.binnen(t, "B", gilt+3*time.Second)
		a.starte()
		w.bleibt(t, "B", rueckFrist-5*time.Second)
		w.binnen(t, "A", 15*time.Second)
	})
}

func TestSauberesEnde(t *testing.T) {
	spiele(t, func(t *testing.T, w *welt, a, _ *rechner) {
		a.beende(false)
		w.binnen(t, "B", 100*time.Millisecond)
		a.starte()
		w.bleibt(t, "B", rueckFrist-5*time.Second)
		w.binnen(t, "A", 15*time.Second)
	})
}

func TestGeplanterWechsel(t *testing.T) {
	spiele(t, func(t *testing.T, w *welt, a, b *rechner) {
		if b.Uebergib(t.Context()) == nil {
			t.Error("B hat nichts abzugeben")
		}
		if err := a.Uebergib(t.Context()); err != nil {
			t.Fatal(err)
		}
		w.binnen(t, "B", 100*time.Millisecond)
		if err := b.Uebergib(t.Context()); err != nil {
			t.Fatal(err)
		}
		w.binnen(t, "A", 100*time.Millisecond)
		w.setze(func() { b.guete = Stumm })
		time.Sleep(3 * time.Second)
		if a.Uebergib(t.Context()) == nil {
			t.Error("Übergabe an einen kranken Server")
		}
		w.bleibt(t, "A", time.Minute)
		w.setze(func() { b.guete = Gesund })
		time.Sleep(rueckRuhig)
		// Für die Wartung bleibt sie beim Nebenserver, aber nicht für immer.
		if err := a.Uebergib(t.Context()); err != nil {
			t.Fatal(err)
		}
		w.bleibt(t, "B", rueckGeplant-5*time.Second)
		w.binnen(t, "A", 10*time.Second)
		// Startet der Hauptserver neu, ist die Wartung vorbei.
		time.Sleep(rueckRuhig)
		if err := a.Uebergib(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		a.beende(false)
		a.starte()
		w.bleibt(t, "B", rueckFrist-5*time.Second)
		w.binnen(t, "A", 15*time.Second)
	})
}

func TestTrennung(t *testing.T) {
	spiele(t, func(t *testing.T, w *welt, a, b *rechner) {
		w.setze(func() { w.getrennt = true })
		w.binnen(t, "AB", 5*time.Second)
		w.setze(func() { w.getrennt = false; a.gemeldt = 0 })
		w.binnen(t, "A", 2*time.Second)
		if a.gemeldt < 2 {
			t.Error("Adresse nach dem Streit nicht neu bekannt gemacht")
		}
	})
}

func TestNurHerzschlagWeg(t *testing.T) {
	spiele(t, func(t *testing.T, w *welt, a, b *rechner) {
		w.setze(func() { w.ohneHerz = true })
		w.bleibt(t, "A", 2*time.Minute)
		if z := b.Zustand(); z.Stufe != "wartet" || len(z.Hinweise) == 0 || !strings.Contains(z.Hinweise[0], "5380") {
			t.Errorf("%+v", z)
		}
		// Halten schon beide, gibt der ohne Vorrang von selbst nach.
		w.setze(func() { w.getrennt = true })
		w.binnen(t, "AB", 5*time.Second)
		w.setze(func() { w.getrennt = false })
		w.binnen(t, "A", gegenprobe+2*time.Second)
	})
}

func TestKrankerDNS(t *testing.T) {
	spiele(t, func(t *testing.T, w *welt, a, b *rechner) {
		w.setze(func() { a.guete = Stumm })
		w.binnen(t, "B", 3*time.Second)
		// Kann er nur schlechter auflösen, bekommt er sie noch nicht.
		w.setze(func() { a.guete = Begrenzt })
		w.bleibt(t, "B", 2*time.Minute)
		w.setze(func() { a.guete = Gesund })
		w.binnen(t, "A", rueckFrist+3*time.Second)
		// Ohne Internet auf beiden Seiten gibt es nichts zu gewinnen.
		w.setze(func() { a.guete, b.guete = Begrenzt, Begrenzt })
		w.bleibt(t, "A", 2*time.Minute)
		w.setze(func() { a.guete = Gesund })
		// Ist der andere ganz weg, bleibt die Adresse auch beim kranken.
		b.beende(true)
		w.setze(func() { b.bis = time.Time{} })
		time.Sleep(tot + takt)
		w.setze(func() { a.guete = Stumm })
		w.bleibt(t, "A", time.Minute)
		b.starte()
		w.setze(func() { b.guete = Gesund })
		w.binnen(t, "B", 5*time.Second)
	})
}

// Das Internet fällt für beide aus. Der Halter bemerkt es zuerst, der andere
// erst auf Nachfrage. Zurück kommt es ebenso versetzt.
func TestInternetWeg(t *testing.T) {
	spiele(t, func(t *testing.T, w *welt, a, b *rechner) {
		time.Sleep(ruhe)
		weg, gefragt := false, 0
		b.beende(false)
		b.starteMit(func() {
			w.setze(func() { gefragt++ })
			go func() {
				time.Sleep(6 * time.Second)
				w.setze(func() {
					if weg {
						b.guete = Begrenzt
					}
				})
			}()
		})
		time.Sleep(5 * time.Second)
		for range 3 {
			w.setze(func() { weg, a.guete = true, Begrenzt })
			w.bleibt(t, "A", 2*time.Minute)
			w.setze(func() { weg, b.guete = false, Gesund })
			w.bleibt(t, "A", 9*time.Second)
			w.setze(func() { a.guete = Gesund })
			w.bleibt(t, "A", time.Minute)
		}
		w.setze(func() {
			if gefragt != 3 {
				t.Errorf("%d mal nachgeprüft statt je Ausfall einmal", gefragt)
			}
		})
		// Ist es nur hier weg, wechselt die Adresse weiterhin.
		w.setze(func() { a.guete = Begrenzt })
		w.binnen(t, "B", schlechterFrist+3*time.Second)
	})
}

func TestFlattern(t *testing.T) {
	spiele(t, func(t *testing.T, w *welt, a, b *rechner) {
		// Eine wacklige Leitung und ein DNS-Dienst mit Aussetzern.
		w.setze(func() { w.verlust = 0.3 })
		wechsel, letzter := 0, w.halter()
		for i := range 600 {
			w.setze(func() { a.guete = []Guete{Gesund, Begrenzt}[i/3%2]; b.guete = []Guete{Begrenzt, Gesund}[i/3%2] })
			time.Sleep(time.Second)
			if h := w.halter(); h != letzter {
				wechsel, letzter = wechsel+1, h
			}
		}
		if wechsel > 2 {
			t.Errorf("%d Wechsel in zehn Minuten", wechsel)
		}
	})
}

func TestSchluessel(t *testing.T) {
	spiele(t, func(t *testing.T, w *welt, a, b *rechner) {
		// Beim Wechsel sendet jeder mit seinem ersten und versteht beide.
		neuer := []byte("ffffffffffffffffffffffffffffffff")
		w.setze(func() { b.s = [][]byte{neuer, a.s[0]}; a.s = [][]byte{a.s[0], neuer} })
		w.bleibt(t, "A", time.Minute)
		if !a.Zustand().PartnerDa || !b.Zustand().PartnerDa {
			t.Error("Herzschlag reißt beim Schlüsselwechsel ab")
		}
		w.setze(func() { b.s = [][]byte{[]byte("falschfalschfalschfalschfalschfa")} })
		w.bleibt(t, "A", time.Minute)
		if a.Zustand().PartnerDa || b.Zustand().PartnerDa {
			t.Error("falscher Schlüssel angenommen")
		}
	})
}

func TestWiederholung(t *testing.T) {
	spiele(t, func(t *testing.T, w *welt, a, b *rechner) {
		var alt [][]byte
		w.setze(func() { alt = slices.Clone(w.mit) })
		a.beende(true)
		w.setze(func() { a.bis = time.Time{} })
		// Der Angreifer spielt vor, A lebe noch.
		go func() {
			for _, x := range slices.Concat(alt, alt) {
				select {
				case b.post <- x:
				default:
				}
				time.Sleep(100 * time.Millisecond)
			}
		}()
		w.binnen(t, "B", 4*time.Second)
		// Nach dem Neustart von B passt auch nichts mehr.
		b.beende(false)
		b.starte()
		for _, x := range alt {
			b.post <- x
			time.Sleep(50 * time.Millisecond)
		}
		if b.Zustand().PartnerDa {
			t.Error("alte Nachrichten angenommen")
		}
	})
}

func TestFremdesGeraet(t *testing.T) {
	spiele(t, func(t *testing.T, w *welt, a, b *rechner) {
		w.setze(func() { w.fremd = "02:00:00:00:00:99" })
		w.bleibt(t, "A", time.Minute)
		if z := a.Zustand(); len(z.Hinweise) != 1 || !strings.Contains(z.Hinweise[0], "fremdes") {
			t.Errorf("%+v", z)
		}
		a.beende(true)
		w.setze(func() { a.bis = time.Time{} })
		w.bleibt(t, "", time.Minute)
	})
}

func TestEintragenGehtNicht(t *testing.T) {
	spiele(t, func(t *testing.T, w *welt, a, _ *rechner) {
		w.setze(func() { a.defekt = Fehler("geht nicht") })
		w.binnenNur(t, "B", 3*time.Second)
		// Der Hauptserver wirkt gesund und bekommt sie deshalb gelegentlich
		// zurück. Ohne Halter ist sie dabei nur einen Moment.
		var luecke, laengste time.Duration
		versuche := 0
		for range 30 * time.Minute / (50 * time.Millisecond) {
			if w.halter() == "B" {
				luecke = 0
			} else {
				if luecke == 0 {
					versuche++
				}
				luecke += 50 * time.Millisecond
				laengste = max(laengste, luecke)
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Logf("%d Versuche, längste Lücke %s", versuche, laengste)
		if versuche > 7 || laengste > time.Second {
			t.Errorf("%d Versuche, längste Lücke %s", versuche, laengste)
		}
		w.setze(func() { a.defekt = nil })
		time.Sleep(rueckWackelt + rueckFrist)
		w.bleibt(t, "A", time.Minute)
	})
}

func TestEinstellungen(t *testing.T) {
	spiele(t, func(t *testing.T, w *welt, a, b *rechner) {
		w.setze(func() { a.e.An, b.e.An = false, false })
		time.Sleep(time.Second)
		w.bleibt(t, "", 10*time.Second)
		if !a.DarfDHCP() || a.Zustand().Stufe != "aus" {
			t.Errorf("%+v", a.Zustand())
		}
		w.setze(func() { a.e.An, b.e.An = true, true })
		time.Sleep(8 * time.Second) // Beim gemeinsamen Einschalten darf jeder der Erste sein.
		if h := w.halter(); len(h) != 1 || len(a.Zustand().Hinweise)+len(b.Zustand().Hinweise) != 0 {
			t.Errorf("%q %+v %+v", h, a.Zustand(), b.Zustand())
		}
	})
}

// Was auch passiert: Sobald Ruhe ist, hält genau einer.
func TestZufall(t *testing.T) {
	t.Parallel()
	for range 30 {
		saat := rand.Uint64()
		synctest.Test(t, func(t *testing.T) {
			z := rand.New(rand.NewPCG(saat, 1))
			w := neueWelt()
			laeuft := []bool{true, true}
			for _, r := range w.server {
				r.starte()
			}
			for range 40 {
				i := z.IntN(2)
				r := w.server[i]
				switch z.IntN(6) {
				case 0:
					w.setze(func() { w.getrennt = !w.getrennt })
				case 1:
					w.setze(func() { w.ohneHerz = !w.ohneHerz })
				case 2:
					w.setze(func() { r.guete = Guete(z.IntN(3)) })
				case 3:
					w.setze(func() { w.verlust = z.Float64() / 2 })
				default:
					if laeuft[i] {
						r.beende(z.IntN(2) == 0)
					} else {
						r.starte()
					}
					laeuft[i] = !laeuft[i]
				}
				time.Sleep(time.Duration(z.IntN(8000)) * time.Millisecond)
			}
			w.setze(func() {
				w.getrennt, w.ohneHerz, w.verlust = false, false, 0
				w.server[0].guete, w.server[1].guete = Gesund, Gesund
			})
			for i, r := range w.server {
				if !laeuft[i] {
					r.starte()
				}
			}
			time.Sleep(20 * time.Second)
			if h := w.halter(); len(h) != 1 {
				t.Errorf("Saat %d: nach 20 s hält %q", saat, h)
			}
			time.Sleep(rueckWackelt + rueckFrist) // Am Ende hat sie immer der Hauptserver.
			if h := w.halter(); h != "A" {
				t.Errorf("Saat %d: %q hält\n%+v\n%+v", saat, h, w.server[0].Zustand(), w.server[1].Zustand())
			} else {
				w.bleibt(t, h, time.Minute)
				for _, r := range w.server {
					if v := r.Verlauf(); len(v) == 0 || v[0].Halter != h || v[0].Hier != (r.mac == h) || len(v) > maxVerlauf {
						t.Errorf("Saat %d: %s hält, Verlauf von %s: %+v", saat, h, r.mac, v)
					}
				}
			}
			for _, r := range w.server {
				r.beende(false)
			}
		})
	}
}

func TestVerlauf(t *testing.T) {
	ordner := t.TempDir()
	spiele(t, func(t *testing.T, w *welt, a, b *rechner) {
		neustart := func(r *rechner, hart bool) {
			r.beende(hart)
			r.pfad = filepath.Join(ordner, r.mac)
			w.setze(func() { r.bis = time.Time{} })
			time.Sleep(4 * time.Second)
			r.starte()
			time.Sleep(6 * time.Second)
		}
		neustart(b, false) // ab jetzt mit Datei
		neustart(a, false) // B übernimmt
		if err := b.Uebergib(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		neustart(a, true) // B übernimmt
		w.setze(func() { b.guete = Stumm })
		time.Sleep(4 * time.Second) // A übernimmt
		w.setze(func() { b.guete = Gesund })
		time.Sleep(3 * time.Second)
		neustart(b, false)
		w.setze(func() { w.getrennt = true })
		time.Sleep(6 * time.Second) // beide
		w.setze(func() { w.getrennt = false })
		time.Sleep(3 * time.Second)
		neustart(b, true)

		soll := []string{"A Beide hielten", "A B beantwortete kein DNS mehr.", "B A meldete sich nicht mehr.", "A Geplante Übergabe von B.", "B A wurde beendet"}
		for _, r := range w.server {
			var ist []string
			for _, x := range r.Verlauf() {
				if r == b && x.Hier && strings.HasPrefix(x.Grund, "A meldete") && len(ist) == 1 {
					continue // Die Übernahme während der Trennung kennt nur B.
				}
				if x.Hier != (x.Halter == r.mac) || x.Zeit.IsZero() {
					t.Errorf("%+v", x)
				}
				ist = append(ist, x.Halter+" "+x.Grund)
			}
			for i, s := range soll {
				if i >= len(ist) || !strings.HasPrefix(ist[i], s) {
					t.Fatalf("%s: statt %q\n%s", r.mac, s, strings.Join(ist, "\n"))
				}
			}
		}
		z := b.Zustand()
		if z.Dieser.Name != "B" || z.Dieser.Haelt || z.Anderer.Name != "A" || z.Anderer.Programm != "1.A" || z.Anderer.Adresse != a.ip || !z.Anderer.Da || !z.Anderer.Haelt || z.Anderer.Guete != Gesund || time.Since(z.Anderer.Zuletzt) > time.Second {
			t.Errorf("%+v", z)
		}
	})
}

func TestPakete(t *testing.T) {
	t.Parallel()
	mac := []byte{2, 0, 0, 0, 0, 9}
	b := arp(arpFrage, mac, vip, keine, vip)
	if m, ok := liesARP(b, vip); !ok || m.String() != "02:00:00:00:00:09" || len(b) != 28 {
		t.Errorf("%x", b)
	}
	if _, ok := liesARP(arp(arpFrage, mac, netip.IPv4Unspecified(), keine, vip), vip); ok {
		t.Error("eine Nachfrage ist kein Halter")
	}
	v6 := netip.MustParseAddr("fd00::1:2:3")
	n := nd(ndAntwort, mac, v6, netip.IPv6LinkLocalAllNodes(), v6)
	if m, ok := liesND(n, v6); !ok || m.String() != "02:00:00:00:00:09" {
		t.Errorf("%x", n)
	}
	// Mit eingesetzter Prüfsumme muss die Rechnung null ergeben.
	for _, p := range [][]byte{n, nd(ndFrage, mac, netip.IPv6Unspecified(), gruppe(v6), v6)} {
		if s := pruefsumme(p[8:40], []byte{0, 0, 0, p[5], 0, 0, 0, 58}, p[40:]); s != 0 {
			t.Errorf("Prüfsumme %x", s)
		}
	}
	if g := gruppe(v6); g.String() != "ff02::1:ff02:3" || gruppenMAC(g).String() != "33:33:ff:02:00:03" {
		t.Error(g)
	}
	for _, x := range [][]byte{nil, b[:20], n[:63], append(slices.Clone(n[:64]), 2, 0, 0, 0, 0, 0, 0, 0)} {
		liesARP(x, vip)
		liesND(x, v6)
	}
}

func TestAdressePasst(t *testing.T) {
	t.Parallel()
	p, partner := netip.MustParsePrefix("192.168.1.2/24"), netip.MustParseAddr("192.168.1.3")
	for a, soll := range map[string]bool{"192.168.1.5": true, "192.168.1.2": false, "192.168.1.3": false, "192.168.1.0": false, "192.168.1.255": false} {
		if err := passt(netip.MustParseAddr(a), p, partner); (err == nil) != soll {
			t.Errorf("%s: %v", a, err)
		}
	}
	if passt(vip, p, netip.MustParseAddr("10.0.0.3")) == nil {
		t.Error("Partner in einem anderen Netz")
	}
	if !lauschtUeberall([]string{":53"}) || lauschtUeberall([]string{"192.168.1.2:53", ":5353"}) || !lauschtUeberall([]string{"[::]:53"}) {
		t.Error("lauscht")
	}
}

func TestSchritte(t *testing.T) {
	t.Parallel()
	d := Neu(func() Einstellungen { return Einstellungen{} }, func(string) (netip.Addr, [][]byte, bool, bool) { return netip.Addr{}, nil, false, false }, nil)
	l := d.Pruefe(t.Context(), Einstellungen{})
	var ids []string
	for _, s := range l {
		ids = append(ids, s.ID+":"+s.Stand)
		if s.Text == "" || s.Stand == Schlimm && s.Hilfe == "" {
			t.Errorf("%+v", s)
		}
	}
	if len(l) != 6 || l[0].Stand != Schlimm || l[2].Stand != Schlimm {
		t.Error(ids)
	}
}
