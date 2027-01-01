<p align="center"><img src="kern/internal/web/ui/symbol-512.png" width="96" alt=""></p>

# Zeronado

Ein DNS-Werbeblocker für dein Heimnetz. Er löst Namen selbst auf, blockiert Werbung und Tracker auf allen Geräten und gibt Eltern einfache Regeln an die Hand. Deine Daten bleiben auf deinem Server.

[English](README.md)

![Übersicht](bilder/uebersicht-de.jpg)

> **Frühe Fassung.** Zeronado läuft bisher nur auf wenigen Testservern. Halte beim Ausprobieren deinen alten DNS-Server bereit.

## Was es kann

- **Werbung und Tracker blockieren**, im ganzen Netz, mit bekannten Listen und eigenen Regeln.
- **Namen selbst auflösen.** Klappt das nicht, fragt Zeronado einen verschlüsselten Anbieter über TLS, HTTPS, QUIC oder HTTP/3. Die Anbieter werden täglich gemessen, der schnellste kommt zuerst dran. Auf Wunsch fragt Zeronado beides gleichzeitig und nimmt die schnellere Antwort.
- **Regeln je Gerät, Gruppe oder Netz.** Einzelne Dienste wie TikTok oder YouTube sperren oder freigeben, nicht nur ganze Kategorien.
- **Kinderschutz.** Zeitkonten, Schlafenszeit, Hausaufgabenzeit und eine Seite, auf der Kinder um Freigabe bitten.
- **Ein Protokoll zum Anfassen.** Jede Zeile nennt den Grund, sperren und freigeben geht direkt dort.
- **Hilfe beim Router.** Zeronado erkennt ihn und zeigt jeden Schritt, zum Beispiel für FRITZ!Box, Speedport, Omada, UniFi und ASUS. Manche Router können auch Geräte umleiten, die einen eigenen DNS-Server benutzen.
- **Zwei Server, eine Adresse.** Fällt der erste aus, übernimmt der zweite.
- **Konten mit Rollen** für Admins, Eltern, Mitglieder und Gäste.
- **Home Assistant, REST-API und MCP.** Der KI-Assistent ist freiwillig und bleibt aus, bis du einen eigenen Schlüssel einträgst.
- **Oberfläche auf Deutsch und Englisch.**

![Protokoll](bilder/protokoll-de.jpg)

## Vergleich mit Pi-hole und AdGuard Home

Beide sind ausgereift und haben eine große Gemeinschaft. Zeronado ist neu. Es soll für einen Haushalt alles in einem Programm bieten, ohne Zusatzsoftware.

| | Zeronado | Pi-hole | AdGuard Home |
|---|---|---|---|
| Werbung blockieren mit Listen und eigenen Regeln | Ja | Ja | Ja |
| Namen selbst auflösen, ohne Anbieter | Ja | Mit Unbound | – |
| Verschlüsselte Anbieter (DoT, DoH) | Ja | Mit Zusatzsoftware | Ja |
| Verschlüsseltes DNS für eigene Geräte | Ja | Mit Zusatzsoftware | Ja |
| Regeln je Gerät | Ja | Ja | Ja |
| Gerätegruppen mit Namen | Ja | Ja | Schlagwörter |
| Einzelne Dienste wie TikTok sperren | Ja | Eigene Regeln | Ja |
| Zeitpläne | Ja | – | Für gesperrte Dienste |
| Tägliche Zeitkonten für Kinder | Ja | – | – |
| Kinder können um Freigabe bitten | Ja | – | – |
| Konten mit Rollen | Ja | – | Konten ohne Rollen |
| Anmeldung mit zweitem Faktor | Ja | Ja | – |
| Zweiter Server mit Abgleich und gemeinsamer Adresse | Ja | – | Mit Zusatzsoftware |
| DHCP-Server | Ja | Ja | Ja |
| REST-API | Ja | Ja | Ja |
| MCP für KI-Assistenten | Ja | – | – |
| Lizenz | AGPL-3.0 | EUPL-1.2 | GPL-3.0 |

„–“ heißt: In der offiziellen Dokumentation haben wir dazu nichts gefunden. Stand Januar 2027: Pi-hole Core 6.7 mit FTL 6.9.1, AdGuard Home 1.0.3. Stimmt etwas nicht mehr? Dann eröffne bitte ein Issue.

### Ist es schneller?

Unter hoher Last ja. Zu Hause merkst du davon nichts, denn bekannte und blockierte Namen beantworten alle drei in weniger als einer Millisekunde. Der erste Aufruf eines selten genutzten Namens dauert länger, wenn Zeronado ihn selbst auflöst, denn die zuständigen Server stehen oft weit weg. Mit **Schneller erster Aufruf** fragt es gleichzeitig einen verschlüsselten Anbieter. Dann ist es so schnell wie die anderen, aber der Anbieter sieht jeden neu aufgerufenen Namen. Ab Werk ist das ausgeschaltet.

| Mittlerer Wert | Zeronado | Pi-hole | AdGuard Home |
|---|---|---|---|
| Blockierte Namen, Antworten pro Sekunde | **31.700** | 11.400 | 12.900 |
| Gemerkte Namen, Antworten pro Sekunde | **24.300** | 10.200 | 11.400 |
| Blockierter Name bei 1.000 Anfragen pro Sekunde | 0,31 ms | 0,31 ms | 0,45 ms |
| Erste Anfrage nach einem selteneren Namen | 96 ms, mit „Schneller erster Aufruf“ **27 ms** | **27 ms** | 32 ms |
| Arbeitsspeicher | 244 MB | **114 MB** | 495 MB |

Selbst gemessen mit `dnsperf`: offizielle Docker-Abbilder, nacheinander im selben Container (2 Kerne eines Core i9-13900H, 1 GB Arbeitsspeicher), mit denselben sieben Listen (1,2 Millionen Einträge). Die Abfragebremsen waren aus, alles andere blieb auf den Vorgaben. Das Messprogramm lief auf demselben Rechner. Die ersten Anfragen sind einzeln gemessen, mit je 150 Namen, Cloudflare als Anbieter und Zeronado 0.4.0. Alle anderen Zeilen stammen aus drei Durchgängen mit Zeronado 0.3.0. Bei dir kommen andere Zahlen heraus.

### Was passt zu dir?

- **Zeronado**, wenn du Kinderschutz, mehrere Konten, eigene Namensauflösung und einen zweiten Server in einem Programm willst.
- **Pi-hole**, wenn du wenig Arbeitsspeicher und ein bewährtes System mit großer Gemeinschaft willst.
- **AdGuard Home**, wenn du ein bewährtes Komplettprogramm willst und dir ein DNS-Anbieter recht ist.

## Installieren

### Proxmox VE

Als root in der Shell deines Proxmox-Servers. Es entsteht ein neuer Container, bestehende bleiben unberührt.

```sh
bash -c "$(curl -fsSL https://github.com/Zerogust/zeronado/releases/latest/download/installieren.sh)"
```

### Docker

```sh
docker run -d --name zeronado --network host --restart unless-stopped \
  -v zeronado:/daten ghcr.io/zerogust/zeronado:latest
```

Mehr dazu, auch zum DHCP-Server, steht in [docker/LIESMICH.md](docker/LIESMICH.md).

### Aktualisieren

Zeronado sieht einmal am Tag bei GitHub nach und meldet neue Versionen. Installiert wird nie von selbst.

- **Proxmox:** auf der Seite „Server“ auf **Aktualisieren** klicken. Oder den Installationsbefehl noch einmal ausführen und „aktualisieren“ wählen. Startet eine neue Version nicht richtig, kommt die alte samt Einstellungen zurück.
- **Docker:** das neue Abbild holen und den Container neu anlegen. Den genauen Befehl zeigt die Seite „Server“.

### Danach

1. `http://<Adresse des Servers>:8080` öffnen und dein Konto anlegen.
2. Der Router-Anleitung am Ende der Einrichtung folgen. Später findest du sie auf der Seite „Netzwerk“.

Die Ports 53 und 8080 gehören nie ins Internet.

## Was es nicht kann

Ein DNS-Blocker entscheidet nach Namen. Werbung, die von derselben Adresse kommt wie der Inhalt, etwa bei YouTube, lässt sich so nicht entfernen. Geräte mit eigenem verschlüsseltem DNS oder VPN können ihn umgehen. Fällt Zeronado das auf, zeigt es dir das an.

## Selbst bauen

Nötig ist die Go-Version aus `kern/go.mod`.

```sh
cd kern
go test ./...
go build -trimpath -o zeronado .
```

Wie du mithelfen kannst, steht in [CONTRIBUTING.md](CONTRIBUTING.md).

## Lizenz

[AGPL-3.0](LICENSE). Zeronado baut auf [sdns](https://github.com/semihalev/sdns) und weiteren freien Bausteinen auf, aufgeführt in [drittanbieter.txt](kern/lizenzen/drittanbieter.txt). Blocklisten lädt dein Server direkt bei den Herausgebern, sie behalten ihre eigenen Lizenzen.
