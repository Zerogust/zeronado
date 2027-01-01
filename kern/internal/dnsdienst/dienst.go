// Package dnsdienst verbindet Regeln und Reserve mit dem DNS-Server sdns.
package dnsdienst

import (
	"context"
	_ "embed"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/semihalev/sdns/config"
	"github.com/semihalev/sdns/middleware"
	"github.com/semihalev/sdns/middleware/accesslist"
	"github.com/semihalev/sdns/middleware/as112"
	"github.com/semihalev/sdns/middleware/edns"
	"github.com/semihalev/sdns/middleware/ratelimit"
	"github.com/semihalev/sdns/middleware/recovery"
	"github.com/semihalev/sdns/middleware/resolver"
	"github.com/semihalev/sdns/server"
	"github.com/semihalev/zlog/v2"

	"dnsblocker/internal/einstellungen"
	"dnsblocker/internal/regeln"
)

//go:embed sdns-vorgaben.toml
var vorgaben string

type Dienst struct {
	Reserve   *Reserve
	Speicher  *Speicher
	Protokoll *Protokoll
	server    *server.Server
	fertig    time.Duration
}

// Starte öffnet die DNS-Ports. Der Zustand darf danach jederzeit
// ausgetauscht werden, nur Ports und erlaubte Netze gelten bis zum Neustart.
// eigen darf fehlen. Meldet es einen Namen als eigenen, gibt es ihn nicht und
// die Anfrage steht nicht im Protokoll.
func Starte(ctx context.Context, ordner string, z *atomic.Pointer[regeln.Zustand], p *Protokoll, eigen func(name string, ip netip.Addr) bool) (*Dienst, error) {
	cfg, err := sdnsEinstellungen(ordner, z.Load().Einstellungen())
	if err != nil {
		return nil, err
	}
	log := zlog.NewStructured()
	log.SetLevel(zlog.LevelWarn)
	log.SetWriter(zlog.StdoutTerminal())
	zlog.SetDefault(log)

	d := &Dienst{Reserve: &Reserve{Zustand: z, probe: eigeneProbe{wecke: make(chan struct{}, 1)}}, Protokoll: p, fertig: cfg.QueryTimeout.Duration}
	sofort := &Sofort{Zustand: z}
	for _, b := range []struct {
		name string
		bau  middleware.Constructor
	}{
		{"recovery", func(c *config.Config) middleware.Handler { return recovery.New(c) }},
		{"accesslist", func(c *config.Config) middleware.Handler { return accesslist.New(c) }},
		{"ratelimit", func(c *config.Config) middleware.Handler { return ratelimit.New(c) }},
		{"edns", func(c *config.Config) middleware.Handler { return edns.New(c) }},
		{"wache", func(*config.Config) middleware.Handler {
			return &Wache{Zustand: z, Protokoll: p, Jetzt: time.Now, Eigen: eigen, selbst: eigeneAdresse(z.Load().Einstellungen().DNS.Adressen[0])}
		}},
		{"as112", func(c *config.Config) middleware.Handler { return as112.New(c) }},
		{"sofort", func(*config.Config) middleware.Handler { return sofort }},
		{"cache", func(c *config.Config) middleware.Handler {
			d.Speicher = neuerSpeicher(c)
			d.Speicher.sofort, sofort.lager = sofort, lager{d.Speicher}.Get
			return d.Speicher
		}},
		{"haltbar", func(*config.Config) middleware.Handler { return &haltbar{zustand: z} }},
		{"reserve", func(*config.Config) middleware.Handler { return d.Reserve }},
		{"resolver", func(c *config.Config) middleware.Handler { return resolver.New(c) }},
	} {
		middleware.Register(b.name, b.bau)
	}
	middleware.Setup(cfg)

	d.server = server.New(cfg)
	if err := d.server.Run(ctx); err != nil {
		return nil, fmt.Errorf("DNS-Server startet nicht: %w", err)
	}
	groesserePuffer(cfg.Bind)
	go d.Reserve.laufeProbe(ctx)
	go d.Reserve.halteWarm(ctx)
	return d, nil
}

// Beende wartet, bis laufende Anfragen beantwortet sind.
func (d *Dienst) Beende() {
	d.server.Stop()
	for ende := time.Now().Add(d.fertig); !d.server.Stopped() && time.Now().Before(ende); {
		time.Sleep(50 * time.Millisecond)
	}
	ctx, stopp := context.WithTimeout(context.Background(), 3*time.Second)
	defer stopp()
	middleware.Persist(ctx)
}

func sdnsEinstellungen(ordner string, e *einstellungen.Einstellungen) (*config.Config, error) {
	stand := filepath.Join(ordner, "aufloesung")
	if err := os.MkdirAll(stand, 0o700); err != nil {
		return nil, err
	}
	liste := func(s []string) string {
		q := make([]string, len(s))
		for i := range s {
			q[i] = fmt.Sprintf("%q", s[i])
		}
		return "[" + strings.Join(q, ", ") + "]"
	}
	kopf := fmt.Sprintf("directory = %q\nbind = %s\napi = \"\"\n", filepath.ToSlash(stand), liste(e.DNS.Adressen))
	pfad := filepath.Join(stand, "sdns.conf")
	if err := os.WriteFile(pfad, []byte(kopf+vorgaben), 0o600); err != nil {
		return nil, err
	}
	cfg, err := config.Load(pfad, "")
	if err != nil {
		return nil, err
	}
	// Der Server fragt sich auch selbst, etwa beim Laden der Listen.
	cfg.AccessList = append([]string{"127.0.0.0/8", "::1/128"}, e.DNS.Erlaubt...)
	cfg.CacheSize, cfg.ClientRateLimit = e.DNS.Speicher, e.DNS.Limit
	cfg.DNSSEC = map[bool]string{true: "on", false: "off"}[e.DNS.DNSSEC]
	cfg.Chaos = false
	cfg.CachePersist = true
	// Alte Antworten helfen, wenn die Server einer Domain ausfallen.
	cfg.ServeStale = e.DNS.AlteAntworten
	return cfg, nil
}
