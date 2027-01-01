# Webfilter (Paket `proxy`)

Ein HTTP-Proxy, den man im Gerät einträgt. Er prüft HTTP und, nur für
ausdrücklich gewählte Geräte und Domains, auch HTTPS. Er ist ohne Zutun aus.
Es wird kein Verkehr heimlich umgeleitet.

## Einbau

```go
p, err := proxy.Oeffne(datenordner, e.Webfilter) // Fehler nur bei ungültigen Einstellungen
p.Erlaubt = func(ip netip.Addr) bool { … }       // dieselben Netze wie beim DNS
p.Geraet = func(ip netip.Addr) string { return kern.Zustand().GeraetZu(ip) }
p.Ausnahme = func(domain string) bool { … }      // Kategorien Banken, Gesundheit, Behörden
p.Pruefe = func(ip netip.Addr, u *url.URL) (bool, string, string) { … }
p.Sperrseite = func(s proxy.Sperre) []byte { … } // Host und Grund maskieren!
p.Protokoll = func(e proxy.Eintrag) { … }
go p.Laufe(ctx)
```

Alle Rückrufe dürfen fehlen, müssen vor `Laufe` gesetzt sein und laufen
gleichzeitig aus vielen Anfragen. `Erlaubt` ohne Angabe heißt: private Netze.
`Geraet` ohne Angabe liefert die IP-Adresse als Kennung.

Das Paket importiert nichts aus dem Projekt, `einstellungen` kann
`proxy.Einstellungen` also als Feld aufnehmen. Neu direkt benutzt wird
`golang.org/x/net/publicsuffix`. Das Modul steht schon in `go.mod`, dort aber
als `// indirect`. `go mod tidy` räumt das auf, bauen lässt es sich auch so.

| Funktion | Zweck |
| --- | --- |
| `Vorgabe()`, `(*Einstellungen).Pruefe()` | Vorgabe, Prüfung samt einheitlicher Domains |
| `Oeffne(ordner, e)`, `Laufe(ctx)` | vorbereiten, betreiben |
| `Setze(e)` | Änderung im laufenden Betrieb |
| `Zustand()` | läuft, Fehler, Port, Fingerabdruck, Ablauf, Zähler |
| `NeuesRegelwerk()`, `(*Regelwerk).Lies(r)`, `SetzeRegeln(w)` | URL-Regeln, mehrere Listen in ein Regelwerk |
| `ZertifikatPEM()`, `ZertifikatDER()`, `ErneuereStelle()` | eigenes Zertifikat |
| `PAC(aufruf)` | Text der PAC-Datei |

Am Proxy-Port selbst gibt es `/proxy.pac` (auch `/wpad.dat`),
`/zertifikat.pem` und `/zertifikat.crt`.

## JSON-Felder

| Feld | Vorgabe | Bedeutung |
| --- | --- | --- |
| `an` | `false` | Proxy läuft |
| `adresse` | `:8118` | Adresse und Port |
| `server` | leer | Name oder IP für die PAC-Datei. In Docker die Adresse des Wirts eintragen, sie gilt dann auch als gesperrtes eigenes Ziel |
| `https` | `false` | HTTPS öffnen. Beim ersten Mal entsteht die Zertifizierungsstelle |
| `geraete` | `[]` | Kennungen aus `Geraet`. Ein „alle“ gibt es absichtlich nicht |
| `auswahl` | `liste` | `liste`: nur `domains`, `alle`: alles außer Ausnahmen |
| `domains`, `ausnahmen` | `[]` | gelten samt Unterdomains |
| `ports` | `[]` | für CONNECT zusätzlich zu 443 |
| `interne_ziele` | `false` | Ziele im Heimnetz erlauben. Aus, damit ein Gast nicht über den Proxy in andere Netze kommt |
| `max_verbindungen` | `1000` | insgesamt, ein Gerät bekommt höchstens ein Viertel |

## Wann HTTPS geöffnet wird

Nur wenn alles zutrifft: `an` und `https`, Gerät gewählt, Domain gewählt, keine
feste, eigene oder von `Ausnahme` gemeldete Ausnahme, eigenes Zertifikat
gültig. Sonst geht die Verbindung unverändert durch. Bekannt ist dann nur der
Name, `Pruefe` bekommt `https://name/`.

Die festen Ausnahmen stehen in `ausnahmen.go`: bekannte Namen und Wortteile wie
„bank“ oder „klinik“. Die Liste ist von Hand zusammengestellt, nicht einzeln
gegen die Anbieter geprüft und nie vollständig. Deshalb ist `liste` die Vorgabe.
Für `alle` sollte `Ausnahme` angeschlossen sein.

Blockierte Seiten bekommen die Sperrseite (403), alles andere eine leere
Antwort (204). Ungeöffnetes HTTPS lässt sich nur abweisen, der Browser zeigt
dann seine eigene Fehlerseite.

## URL-Regeln

Unterstützt: `||domain^`, `|`, `*`, `^`, `@@`, `$script`, `image`, `stylesheet`,
`font`, `media`, `object`, `subdocument`, `document`, `xmlhttprequest`,
`websocket`, `ping`, `other` (jeweils auch mit `~`), `third-party`,
`first-party`, `domain=` (auch `name.*`), `match-case`, `important`, `all`.
`redirect=` blockiert mit leerer Antwort.

Übergangen und in `Uebergangen()` gezählt: Ausblenden von Seitenteilen (`##`),
reguläre Ausdrücke, `csp`, `removeparam`, `badfilter`, `denyallow` und
Ähnliches.

- Eine Seite selbst blockieren nur `||domain^` ohne Dateiarten und `$document`.
- Sagt `Pruefe` „blockiert“, hebt keine `@@`-Regel das auf.
- 100.000 Regeln kosten auf dem Entwicklungsrechner rund 2 µs je Anfrage.

## Grenzen

- **Apps mit Pinning** nehmen nur ihr eigenes Zertifikat an und scheitern, wenn
  sie geöffnet werden. Abhilfe: Domain unter `ausnahmen` eintragen.
- **Android-Apps** vertrauen selbst installierten Zertifikaten meist nicht,
  Browser schon. Firefox führt eine eigene Zertifikatsliste.
- **QUIC/HTTP3** läuft nicht über den Proxy. Browser verzichten mit
  eingetragenem Proxy darauf, Apps ohne Proxy-Unterstützung gehen daran vorbei.
  Wer das verhindern will, sperrt UDP 443 im Router.
- Der Proxy ist freiwillig: Wer ihn im Gerät austrägt, umgeht ihn. Ist er nicht
  erreichbar, geht das Gerät laut PAC-Datei direkt ins Internet. Der DNS-Filter
  gilt weiter.
- Unverschlüsseltes WebSocket (`ws://`) braucht Port 80 in `ports`.
- NTLM- und Negotiate-Anmeldungen werden entfernt, weil sie eine Verbindung
  anmelden, die sich mehrere Geräte teilen.
- Schon offene Tunnel laufen weiter, wenn eine Sperrzeit beginnt.
- Ob ein Zertifikat zurückgezogen wurde (OCSP, CRL), prüft Go nicht.
- Im Container müssen die Stammzertifikate vorhanden sein (`ca-certificates`).

## Sicherheit

- Wer das eigene Zertifikat installiert, vertraut diesem Server für **alle**
  Webseiten. `proxy-stelle.pem` im Datenordner enthält den privaten Schlüssel
  (Rechte 0600). Unter Windows gelten nur die Rechte des Ordners. Die Datei
  gehört nicht in eine unverschlüsselte Sicherung. Ist sie abhandengekommen:
  `ErneuereStelle()` und das alte Zertifikat auf allen Geräten entfernen.
- Vor dem Installieren den Fingerabdruck auf dem Gerät mit dem in der Oberfläche
  vergleichen, der Download am Proxy-Port ist unverschlüsselt.
- Nur eigene Geräte, und nur mit Wissen der Menschen, die sie benutzen.
- Das Zertifikat des echten Servers wird immer geprüft. Stimmt es nicht, gibt es
  eine Fehlerseite ohne „trotzdem öffnen“.
- Der Proxy merkt sich nur Zähler. `Protokoll` bekommt Zeit, Gerät, Methode,
  Host, Pfad ohne Abfrageteil und Entscheidung. `Pruefe` sieht die ganze Adresse
  und darf sie nicht festhalten.
- Gesperrt sind Loopback, Link-Local und die eigenen Adressen des Servers,
  geprüft wird die Adresse, mit der wirklich verbunden wird.
- Den Port nie ins Internet freigeben.
