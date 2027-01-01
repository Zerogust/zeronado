package listen

import (
	"io"
	"os"
	"strings"
	"testing"

	"dnsblocker/internal/einstellungen"
)

const agTest = `{"blocked_services":[{"name":"OnlyFans","group":"social_network","rules":["||onlyfans.com^"]},{"name":"Forum","group":"social_network","rules":["||forum.example^"]}]}`

func TestPornografie(t *testing.T) {
	t.Parallel()
	k, err := LiesKategorien(strings.NewReader(agTest))
	if err != nil {
		t.Fatal(err)
	}
	v2 := "lists:\n  - name: category-social-media-!cn\n    rules:\n      - \"domain:fansly.com\"\n" +
		"  - name: xhamster\n    rules:\n      - \"domain:xhcdn.com\"\n      - \"domain:xhamster.com\"\n" +
		"  - name: category-porn\n    rules:\n      - \"domain:xhcdn.com\"\n      - \"domain:pornhub.com\"\n      - \"domain:andere.example\"\n"
	if err := k.LiesZusatz(strings.NewReader(v2)); err != nil {
		t.Fatal(err)
	}
	if err := k.LiesListe(einstellungen.Pornografie, strings.NewReader("||xhamster46.desi^\n||tube8.es^\n||pornhubfan.example^\n||nurliste.example^\n||rule34.example^\n||forum.example^\n")); err != nil {
		t.Fatal(err)
	}
	if err := k.LiesListe("Glücksspiel", strings.NewReader("||nurliste.example^\n||pornhub7.example^\n")); err != nil {
		t.Fatal(err)
	}
	const p = einstellungen.Pornografie
	for name, soll := range map[string][2]string{
		"de.pornhub.com": {p, "Pornhub"}, "onlyfans.com": {p, "OnlyFans"}, "fansly.com": {p, "Fansly"},
		"a.xhcdn.com": {p, "xHamster"}, "xhamster46.desi": {p, "xHamster"}, "www.tube8.es": {p, "Tube8"},
		"pornhubfan.example": {p, ""}, "rule34.example": {p, ""}, "andere.example": {p, ""}, "www.nurliste.example": {p, ""},
		"forum.example": {"Social Media", "Forum"}, "pornhub7.example": {"Glücksspiel", ""},
	} {
		if kat, d := k.Von(name); kat != soll[0] || d != soll[1] {
			t.Errorf("%s: %q %q", name, kat, d)
		}
	}
	n := 0
	for _, d := range k.Dienste() {
		if d.Kategorie == p {
			n++
		}
		if d.Name == "xHamster" && (d.Beispiele[0] != "xhamster.com" || d.Bild) {
			t.Errorf("%+v", d)
		}
	}
	if n != len(pornoDienste)+1 { // dazu OnlyFans
		t.Errorf("%d Dienste", n)
	}
}

// Von Hand mit den echten Listen: KATALOG_ORDNER=ordner go test -run Echt -v
// Erwartet ag.json, v2.yml und die Listen als dating.txt, nsfw.txt, gambling.txt.
func TestEchteListen(t *testing.T) {
	o := os.Getenv("KATALOG_ORDNER")
	if o == "" {
		t.Skip("nur von Hand")
	}
	oeffne := func(name string) io.ReadCloser {
		f, err := os.Open(o + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	k, err := LiesKategorien(oeffne("ag.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := k.LiesZusatz(oeffne("v2.yml")); err != nil {
		t.Fatal(err)
	}
	datei := map[string]string{"Dating": "dating.txt", einstellungen.Pornografie: "nsfw.txt", "Glücksspiel": "gambling.txt"}
	for _, l := range einstellungen.KategorieListen {
		if err := k.LiesListe(l.Name, oeffne(datei[l.Name])); err != nil {
			t.Fatal(err)
		}
	}
	x := NeuerIndex(2)
	if err := x.Lies(0, oeffne("nsfw.txt")); err != nil {
		t.Fatal(err)
	}
	nur := leereKategorien() // nur die v2fly-Listen, um die eigenen Domains zu belegen
	if err := nur.LiesZusatz(oeffne("v2.yml")); err != nil {
		t.Fatal(err)
	}
	for _, d := range pornoDienste {
		for _, dom := range d.domains {
			if kat, _ := nur.Von(dom); kat != einstellungen.Pornografie && x.Treffer(dom) == 0 {
				t.Errorf("%s: %s steht in keiner Quelle", d.name, dom)
			}
			if kat, name := k.Von(dom); kat != einstellungen.Pornografie || name != d.name {
				t.Errorf("%s: %q %q", dom, kat, name)
			}
		}
	}
	zahl, bsp := map[string]int{}, map[string][]string{}
	roh, _ := io.ReadAll(oeffne("nsfw.txt"))
	for z := range strings.Lines(string(roh)) {
		if dom, a := zeile(strings.TrimSpace(z)); a == mitUnter || a == exakt {
			kat, name := k.Von(dom)
			zahl[kat]++
			if kat != einstellungen.Pornografie && kat != "Dating" && len(bsp[kat]) < 12 {
				bsp[kat] = append(bsp[kat], dom+" "+name)
			}
		}
	}
	t.Log(zahl)
	t.Log(bsp)
	for _, d := range k.Dienste() {
		if d.Kategorie == einstellungen.Pornografie {
			t.Log(d.Name, d.Domains, d.Beispiele)
		}
	}
}
