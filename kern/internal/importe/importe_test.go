package importe

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"

	"dnsblocker/internal/einstellungen"
)

const adguardYAML = `
http:
  address: 0.0.0.0:80
users:
  - name: robin
    password: $2a$10$GEHEIM
dns:
  upstream_dns:
    - '# Kommentar'
    - 9.9.9.9
    - https://dns.google/dns-query
    - tls://unbekannt.example
    - 192.168.1.1
    - 127.0.0.1:5335
    - '[/fritz.box/178.168.192.in-addr.arpa/]192.168.178.1 192.168.178.2'
    - '[/gross.fritz.box/]192.168.178.9:5353'
    - '[/lokal.example/]#'
    - '[//]192.168.178.1'
  blocked_hosts: [version.bind, id.server, hostname.bind, extra.example]
  local_ptr_upstreams: [192.168.178.1]
tls:
  enabled: true
  private_key: GEHEIM
filters:
  - {enabled: true, url: https://adguardteam.github.io/HostlistsRegistry/assets/filter_1.txt, name: AdGuard DNS filter, id: 1}
  - {enabled: false, url: https://listen.example/aus.txt, name: Aus, id: 2}
  - {enabled: true, url: http://listen.example/http.txt, name: Unsicher, id: 3}
  - {enabled: true, url: https://nutzer:GEHEIM@listen.example/x.txt, name: Zugang, id: 4}
  - {enabled: true, url: /opt/liste.txt, name: Datei, id: 5}
whitelist_filters:
  - {enabled: true, url: https://listen.example/gut.txt, name: Gute Seiten, id: 6}
user_rules:
  - '! Kommentar'
  - '||Boese.example^'
  - '@@||gut.example^'
  - '||wichtig.example^$important'
  - '||nur-tablet.example^$client=tablet'
  - '/^ads[0-9]+/'
  - '||*.stern.example^'
  - genau.example
  - 0.0.0.0 hosts.example
  - 192.168.1.5 nas.lan
dhcp:
  enabled: false
filtering:
  blocked_services:
    schedule: {time_zone: Local}
    ids: [tiktok]
  rewrites:
    - {domain: cloud.example, answer: 192.168.1.6, enabled: true}
    - {domain: '*.cloud.example', answer: cloud.example, enabled: true}
    - {domain: aus.example, answer: 192.168.1.7, enabled: false}
    - {domain: ausnahme.example, answer: A, enabled: true}
clients:
  persistent:
    - name: Tablet
      ids: [192.168.1.20, 'AA:BB:CC:00:11:22', 'aa:bb:cc:00:11:33', tablet-id]
      tags: [device_tablet]
      use_global_settings: true
    - name: Gastnetz
      ids: [192.168.2.0/24]
schema_version: 35
`

func lies(t *testing.T, name string, b []byte) *Ergebnis {
	t.Helper()
	x, err := Lies(name, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func erwarte(t *testing.T, x *Ergebnis, hinweise ...string) {
	t.Helper()
	alle := strings.Join(x.Hinweise, "\n")
	for _, h := range hinweise {
		if !strings.Contains(alle, h) {
			t.Errorf("Hinweis zu %q fehlt in:\n%s", h, alle)
		}
	}
}

func hat[T comparable](t *testing.T, l []T, w ...T) {
	t.Helper()
	for _, x := range w {
		if !slices.Contains(l, x) {
			t.Errorf("%v fehlt in %v", x, l)
		}
	}
}

func domains(l []Regel) (d []string) {
	for _, r := range l {
		d = append(d, r.Domain)
	}
	return d
}

func TestAdGuard(t *testing.T) {
	t.Parallel()
	x := lies(t, "AdGuardHome.yaml", []byte(adguardYAML))
	if x.Quelle != QuelleAdGuard || len(x.Listen) != 2 || !x.Listen[0].An || x.Listen[1].An {
		t.Fatalf("Listen: %+v", x.Listen)
	}
	if d := domains(x.Blockiert); !slices.Equal(d, []string{"boese.example", "wichtig.example", "genau.example", "hosts.example"}) {
		t.Errorf("blockiert: %v", d)
	}
	if d := domains(x.Erlaubt); !slices.Equal(d, []string{"gut.example"}) {
		t.Errorf("erlaubt: %v", d)
	}
	hat(t, x.Namen, einstellungen.Name{Name: "nas.lan", Ziel: "192.168.1.5"}, einstellungen.Name{Name: "cloud.example", Ziel: "192.168.1.6"}, einstellungen.Name{Name: "*.cloud.example", Ziel: "cloud.example"})
	if len(x.Namen) != 3 {
		t.Errorf("Namen: %v", x.Namen)
	}
	hat(t, x.Weiter, einstellungen.Weiter{Domain: "fritz.box", Adresse: "192.168.178.1:53"}, einstellungen.Weiter{Domain: "178.168.192.in-addr.arpa", Adresse: "192.168.178.1:53"}, einstellungen.Weiter{Domain: "gross.fritz.box", Adresse: "192.168.178.9:5353"})
	hat(t, x.Anbieter, einstellungen.Anbieter{Name: "Quad9", Adresse: "9.9.9.9:853", TLSName: "dns.quad9.net", An: true}, einstellungen.Anbieter{Name: "Google", Adresse: "8.8.8.8:443", TLSName: "dns.google", An: true, Protokoll: einstellungen.ProtHTTPS}, einstellungen.Anbieter{Name: "192.168.1.1", Adresse: "192.168.1.1:53", Klartext: true, An: true})
	if len(x.Anbieter) != 3 {
		t.Errorf("Anbieter: %v", x.Anbieter)
	}
	if len(x.Geraete) != 2 || x.Geraete[0].MAC != "aa:bb:cc:00:11:22" || x.Geraete[0].IPs[0] != "192.168.1.20" || x.Geraete[1].Name != "Tablet 2" {
		t.Errorf("Geräte: %+v", x.Geraete)
	}
	erwarte(t, x, "http://listen.example/http.txt", "Zugangsdaten", "/opt/liste.txt", "Gute Seiten", "/^ads", "$client=tablet", "||*.stern.example^", "genau.example, hosts.example",
		"$important", "tls://unbekannt.example", "127.0.0.1:5335", "192.168.178.2", "[/lokal.example/]#", "[//]192.168.178.1", "extra.example", "Namensserver", "Zertifikat", "Passwörter",
		"tiktok", "aus.example", "ausnahme.example → A", "tablet-id", "Tags", "192.168.2.0/24")
	roh, _ := json.Marshal(x)
	if bytes.Contains(roh, []byte("GEHEIM")) || bytes.Contains(roh, []byte("version.bind")) {
		t.Errorf("Geheimes oder Überflüssiges im Ergebnis: %s", roh)
	}
}

func TestAdGuardAlt(t *testing.T) {
	t.Parallel()
	x := lies(t, "", []byte("schema_version: 12\nclients:\n- {name: PC, ids: [192.168.1.9]}\ndns:\n  filtering_enabled: false\n  blocked_services: [youtube]\n  rewrites:\n  - {domain: a.lan, answer: 10.0.0.1}\n"))
	if len(x.Geraete) != 1 || len(x.Namen) != 1 {
		t.Errorf("%+v", x)
	}
	erwarte(t, x, "youtube", "ausgeschaltet")
}

func gezippt(t *testing.T, dateien map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, i := range dateien {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(w, i)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func geteert(t *testing.T, dateien map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	w := tar.NewWriter(g)
	for n, i := range dateien {
		if err := w.WriteHeader(&tar.Header{Name: n, Size: int64(len(i)), Mode: 0o600, Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(w, i)
	}
	_ = w.Close()
	_ = g.Close()
	return b.Bytes()
}

func datenbank(t testing.TB, name string) []byte {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	g, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(g)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const piholeTOML = `
[dns]
  upstreams = ["8.8.8.8", "127.0.0.1#5335", "192.168.1.1#5353"]
  hosts = ["192.168.1.5 nas nas.lan", "fe80::5 nas.lan"]
  cnameRecords = ["cloud.lan,nas.lan,300", "a.lan,b.lan,nas.lan"]
  revServers = ["true,192.168.0.0/16,192.168.1.1#53,fritz.box", "false,10.0.0.0/8,10.0.0.1,x.lan", "true,10.1.0.0/22,10.1.0.1"]
[dns.blocking]
  active = true
[dhcp]
  active = true
  hosts = ["AA:BB:CC:00:11:22,192.168.1.40,tv,24h", "aa:bb:cc:00:11:44,drucker"]
[webserver.api]
  pwhash = "$BALLOON-SHA256$GEHEIM"
[misc]
  dnsmasq_lines = ["address=/box.lan/192.168.1.8", "server=/firma.example/10.9.9.9", "log-queries"]
`

func TestPihole6(t *testing.T) {
	t.Parallel()
	x := lies(t, "pi-hole.zip", gezippt(t, map[string]string{
		"etc/pihole/pihole.toml": piholeTOML, "etc/pihole/gravity.db": string(datenbank(t, "gravity.db.gz")), "etc/hosts": "127.0.0.1 localhost", "../../boese": "x",
	}))
	if x.Quelle != QuellePihole6 || !slices.Equal(x.Gruppen, []string{"Kinder", "Alt", "Büro"}) {
		t.Errorf("Gruppen: %v", x.Gruppen)
	}
	an := map[string]bool{}
	for _, l := range x.Listen {
		an[l.Adresse] = l.An
		if strings.HasSuffix(l.Adresse, "kinder.txt") && !slices.Equal(l.Gruppen, []string{"Kinder"}) {
			t.Errorf("%+v", l)
		}
	}
	if len(an) != 4 || !an["https://raw.githubusercontent.com/StevenBlack/hosts/master/hosts"] || !an["https://listen.example/kinder.txt"] || an["https://listen.example/alt.txt"] || an["https://listen.example/ohne.txt"] {
		t.Errorf("Listen: %v", an)
	}
	b := domains(x.Blockiert)
	hat(t, b, "boese.example", "werbung.example", "viele1.example", "viele400.example")
	if len(b) != 403 {
		t.Errorf("%d blockierte Domains", len(b))
	}
	i := slices.Index(b, "spiele.example")
	if !slices.Equal(x.Blockiert[i].Gruppen, []string{"Kinder", "Büro"}) {
		t.Errorf("%+v", x.Blockiert[i])
	}
	if len(x.Erlaubt) != 2 || !x.Erlaubt[0].An || x.Erlaubt[1].Domain != "darf.example" || x.Erlaubt[1].An {
		t.Errorf("erlaubt: %+v", x.Erlaubt)
	}
	g := map[string]Geraet{}
	for _, y := range x.Geraete {
		g[y.Name] = y
	}
	if f := g["Fernseher"]; len(g) != 4 || f.MAC != "aa:bb:cc:00:11:22" || !slices.Equal(f.IPs, []string{"192.168.1.40"}) || g["Tablet"].Gruppe != "Kinder" || g["drucker"].MAC == "" {
		t.Errorf("Geräte: %+v", g)
	}
	n := func(a, b string) einstellungen.Name { return einstellungen.Name{Name: a, Ziel: b} }
	hat(t, x.Namen, n("nas", "192.168.1.5"), n("nas.lan", "fe80::5"), n("cloud.lan", "nas.lan"), n("a.lan", "nas.lan"), n("b.lan", "nas.lan"), n("box.lan", "192.168.1.8"), n("*.box.lan", "192.168.1.8"))
	w := func(a, b string) einstellungen.Weiter { return einstellungen.Weiter{Domain: a, Adresse: b} }
	hat(t, x.Weiter, w("fritz.box", "192.168.1.1:53"), w("168.192.in-addr.arpa", "192.168.1.1:53"), w("firma.example", "10.9.9.9:53"))
	if len(x.Weiter) != 3 || len(x.Anbieter) != 2 {
		t.Errorf("%v %v", x.Weiter, x.Anbieter)
	}
	erwarte(t, x, "http://listen.example/a.txt", "erlaubt.txt", "ohne.txt", "Alt", "^ads?[0-9]+", "Gastnetz", ":eth1", "laptop.lan", "Zwei Gruppen) in Büro", "Default. Hier gilt für es trotzdem, was für alle gilt: 192.168.1.20 (Tablet)",
		"false,10.0.0.0/8", "10.1.0.0/22", "DHCP", "log-queries", "Passwörter", "unzulässigem Pfad", "127.0.0.1:5335")
	if roh, _ := json.Marshal(x); bytes.Contains(roh, []byte("GEHEIM")) {
		t.Error("Hash im Ergebnis")
	}
}

func TestPihole5(t *testing.T) {
	t.Parallel()
	x := lies(t, "pi-hole.tar.gz", geteert(t, map[string]string{
		"adlist.json":                           `[{"id":1,"address":"https:\/\/listen.example\/a.txt","enabled":1,"comment":null},{"id":2,"address":"https:\/\/listen.example\/b.txt","enabled":0,"comment":"B"}]`,
		"adlist_by_group.json":                  `[{"adlist_id":1,"group_id":0},{"adlist_id":2,"group_id":0}]`,
		"group.json":                            `[{"id":0,"enabled":1,"name":"Default"},{"id":4,"enabled":1,"name":"Gäste"}]`,
		"whitelist.exact.json":                  `[{"id":1,"type":0,"domain":"gut.example","enabled":1}]`,
		"blacklist.exact.json":                  `[{"id":2,"type":1,"domain":"boese.example","enabled":1}]`,
		"blacklist.regex.json":                  `[{"id":3,"type":3,"domain":"(\\.|^)alles\\.example$","enabled":1}]`,
		"domainlist_by_group.json":              `[{"domainlist_id":1,"group_id":0},{"domainlist_id":2,"group_id":4},{"domainlist_id":3,"group_id":0}]`,
		"client.json":                           `[{"id":1,"ip":"192.168.1.7","comment":"Besuch"}]`,
		"client_by_group.json":                  `[{"client_id":1,"group_id":0},{"client_id":1,"group_id":4}]`,
		"custom.list":                           "192.168.1.5 nas.lan\n",
		"setupVars.conf":                        "WEBPASSWORD=GEHEIM\nPIHOLE_DNS_1=9.9.9.9#53\nPIHOLE_DNS_2=127.0.0.1#5335\nREV_SERVER=true\nREV_SERVER_CIDR=192.168.1.0/24\nREV_SERVER_TARGET=192.168.1.1\nREV_SERVER_DOMAIN=fritz.box\n",
		"dnsmasq.d/01-pihole.conf":              "server=9.9.9.9\n",
		"dnsmasq.d/04-pihole-static-dhcp.conf":  "dhcp-host=AA:BB:CC:00:11:55,192.168.1.60,kamera\n",
		"dnsmasq.d/05-pihole-custom-cname.conf": "cname=wolke.lan,nas.lan\n",
		"dnsmasq.d/99-eigen.conf":               "# Kommentar\nserver=/firma.example/10.0.0.1#5300 # Büro\nbogus-priv\n",
	}))
	if x.Quelle != QuellePihole5 || len(x.Listen) != 2 || x.Listen[0].Name != "listen.example" || !x.Listen[0].An || x.Listen[1].An {
		t.Errorf("%+v", x.Listen)
	}
	if !slices.Equal(domains(x.Blockiert), []string{"boese.example", "alles.example"}) || !slices.Equal(x.Blockiert[0].Gruppen, []string{"Gäste"}) || len(x.Erlaubt) != 1 {
		t.Errorf("%+v %+v", x.Blockiert, x.Erlaubt)
	}
	if len(x.Geraete) != 2 || x.Geraete[0].Gruppe != "Gäste" || x.Geraete[1].Name != "kamera" {
		t.Errorf("%+v", x.Geraete)
	}
	hat(t, x.Weiter, einstellungen.Weiter{Domain: "fritz.box", Adresse: "192.168.1.1:53"}, einstellungen.Weiter{Domain: "1.168.192.in-addr.arpa", Adresse: "192.168.1.1:53"}, einstellungen.Weiter{Domain: "firma.example", Adresse: "10.0.0.1:5300"})
	hat(t, x.Namen, einstellungen.Name{Name: "nas.lan", Ziel: "192.168.1.5"}, einstellungen.Name{Name: "wolke.lan", Ziel: "nas.lan"})
	erwarte(t, x, "99-eigen.conf: bogus-priv", "127.0.0.1:5335", "Passwörter")
	if roh, _ := json.Marshal(x); bytes.Contains(roh, []byte("GEHEIM")) {
		t.Error("Passwort im Ergebnis")
	}
}

func TestMische(t *testing.T) {
	t.Parallel()
	alt := einstellungen.Vorgabe()
	alt.Geraete = []einstellungen.Geraet{{ID: "tv", Name: "Wohnzimmer", IPs: []string{"192.168.1.40"}}}
	alt.DNS.Namen = []einstellungen.Name{{Name: "nas.lan", Ziel: "10.0.0.5"}}
	alt.DNS.Weiter = []einstellungen.Weiter{{Domain: "box", Adresse: "192.168.1.1:53"}}
	vorher, _ := json.Marshal(alt)
	x := lies(t, "", gezippt(t, map[string]string{"etc/pihole/pihole.toml": piholeTOML, "etc/pihole/gravity.db": string(datenbank(t, "gravity.db.gz"))}))
	neu, hinweise, err := Mische(alt, x)
	if err != nil {
		t.Fatal(err)
	}
	if nachher, _ := json.Marshal(alt); !bytes.Equal(vorher, nachher) {
		t.Error("Die Vorlage wurde verändert")
	}
	if len(neu.Gruppen) != len(alt.Gruppen)+2 { // Kinder gibt es schon
		t.Errorf("Gruppen: %v", neu.Gruppen)
	}
	i := slices.IndexFunc(neu.Listen, func(l einstellungen.Liste) bool { return l.ID == "stevenblack" })
	if i < 0 || neu.Listen[i].Lizenz != "MIT" {
		t.Errorf("Liste aus dem Katalog nicht erkannt: %+v", neu.Listen)
	}
	if g := neu.Geraete[0]; g.Name != "Wohnzimmer" || g.MAC != "aa:bb:cc:00:11:22" || len(neu.Geraete) != 4 {
		t.Errorf("Geräte: %+v", neu.Geraete)
	}
	if neu.DNS.Weiter[len(neu.DNS.Weiter)-1].Domain != "box" {
		t.Errorf("Reihenfolge: %v", neu.DNS.Weiter)
	}
	if len(hinweise) != 2 {
		t.Errorf("Hinweise: %q", hinweise)
	}
	// Ein zweiter Import ändert nichts mehr.
	noch, _, err := Mische(neu, x)
	a, _ := json.Marshal(neu)
	b, _ := json.Marshal(noch)
	if err != nil || !bytes.Equal(a, b) {
		t.Errorf("Der zweite Import ändert etwas: %v", err)
	}
}

func TestMischeGrenzen(t *testing.T) {
	t.Parallel()
	x := &Ergebnis{Geraete: []Geraet{{Name: "leer"}, {Name: "a", IPs: []string{"10.0.0.1", "10.0.0.1"}}, {Name: "b", IPs: []string{"::ffff:10.0.0.1"}, MAC: "falsch"}}}
	for i := range 60 {
		x.Listen = append(x.Listen, Liste{Name: "L", Adresse: "https://l.example/" + strings.Repeat("a", i), An: i%2 == 0})
	}
	for i := range maxRegeln + 5 {
		x.Blockiert = append(x.Blockiert, Regel{Domain: "d" + strings.Repeat("a", i%50) + "." + strings.Repeat("b", i/50+1)[:min(i/50+1, 60)] + ".example", An: true})
	}
	neu, hinweise, err := Mische(einstellungen.Vorgabe(), x)
	if err != nil {
		t.Fatal(err)
	}
	if len(neu.Listen) != maxListen || !neu.Listen[31].An || len(neu.Regeln) > maxRegeln || len(neu.Geraete) != 1 || len(hinweise) < 2 {
		t.Errorf("%d Listen, %d Regeln, %d Geräte, %q", len(neu.Listen), len(neu.Regeln), len(neu.Geraete), hinweise)
	}
}

func TestAbgewiesen(t *testing.T) {
	t.Parallel()
	gross := strings.Repeat("\x00", maxTeil+1)
	verweise := "schema_version: 1\ndns: &a {upstream_dns: []}\nx: *a\n"
	for name, b := range map[string][]byte{
		"leer": nil, "Text": []byte("hallo"), "fremdes YAML": []byte("a: 1"), "Verweise": []byte(verweise),
		"tiefes YAML": []byte(strings.Repeat("[", 1<<20)), "zu groß": make([]byte, maxDatei+1),
		"kaputtes gzip": []byte("\x1f\x8bxx"), "kaputtes Zip": []byte("PK\x03\x04xx"),
		"leeres Zip":     gezippt(t, map[string]string{"etc/x": ""}),
		"Zip-Bombe":      gezippt(t, map[string]string{"etc/pihole/gravity.db": gross}),
		"doppelt":        gezippt(t, map[string]string{"a/gravity.db": "x", "b/gravity.db": "y"}),
		"tiefes TOML":    gezippt(t, map[string]string{"pihole.toml": "a = " + strings.Repeat("[", 1<<19)}),
		"kaputte Daten":  gezippt(t, map[string]string{"gravity.db": "SQLite format 3\x00" + gross[:4096]}),
		"leeres Tar":     geteert(t, map[string]string{"x": ""}),
		"Tar-Bombe":      geteert(t, map[string]string{"adlist.json": gross}),
		"Tar-Bombe fern": geteert(t, map[string]string{"egal": strings.Repeat("\x00", maxGesamt+1)}),
		"kein JSON":      geteert(t, map[string]string{"adlist.json": "{}"}),
	} {
		if _, err := Lies(name, bytes.NewReader(b)); err == nil {
			t.Errorf("%s wurde angenommen", name)
		}
	}
	x := lies(t, "", geteert(t, map[string]string{"../../etc/custom.list": "1.2.3.4 x.lan", "/adlist.json": "[]", `..\client.json`: "[]", "group.json": "[]"}))
	if len(x.Namen) != 0 || len(x.Hinweise) == 0 || !strings.Contains(x.Hinweise[0], "unzulässigem Pfad") {
		t.Errorf("%+v", x)
	}
}

func TestSQLiteOriginal(t *testing.T) {
	t.Parallel()
	db, err := oeffneSQLite(datenbank(t, "original.db.gz"))
	if err != nil {
		t.Fatal(err)
	}
	tab, err := db.tabellen()
	if err != nil {
		t.Fatal(err)
	}
	var l []zeile
	if err := db.zeilen(tab["domainlist"].wurzel, func(nr int64, w []any) bool { l = append(l, ausSQLite(tab["domainlist"].spalten, nr, w)); return true }); err != nil {
		t.Fatal(err)
	}
	if len(l) != 6 || l[1].ID != 2 || l[1].Kommentar != strings.Repeat("x", 3000) || l[5].Domain != "spiele.example" {
		t.Errorf("%d Zeilen", len(l))
	}
	if db.zeilen(tab["client_by_group"].wurzel, func(int64, []any) bool { return true }) == nil {
		t.Error("Eine Tabelle ohne Zeilennummern muss einen Fehler ergeben")
	}
}

// Beschädigte Dateien dürfen Fehler ergeben, aber nie einen Absturz.
func TestSQLiteKaputt(t *testing.T) {
	t.Parallel()
	gut := datenbank(t, "gravity.db.gz")
	z := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		b := slices.Clone(gut)
		for range 1 + z.IntN(20) {
			b[z.IntN(len(b))] = byte(z.Uint32())
		}
		if z.IntN(4) == 0 {
			b = b[:z.IntN(len(b))]
		}
		s := &sammler{Ergebnis: &Ergebnis{}}
		if tab, err := s.sqliteZeilen(b); err == nil {
			s.tabellen(tab)
		}
	}
}

func FuzzLies(f *testing.F) {
	f.Add([]byte(adguardYAML))
	f.Fuzz(func(t *testing.T, b []byte) {
		x, err := Lies("x", bytes.NewReader(b))
		if err != nil {
			return
		}
		if _, _, err := Mische(einstellungen.Vorgabe(), x); err != nil {
			t.Errorf("Das Ergebnis passt nicht zu den Einstellungen: %v", err)
		}
	})
}
