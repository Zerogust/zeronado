<p align="center"><img src="kern/internal/web/ui/symbol-512.png" width="96" alt=""></p>

# Zeronado

Ein DNS-Werbeblocker für dein Heimnetz. Er löst Namen selbst auf, blockiert Werbung und Tracker auf allen Geräten und gibt Eltern einfache Regeln an die Hand. Deine Daten bleiben auf deinem Server.

[English](README.md)

![Übersicht](bilder/uebersicht-de.jpg)

> **Frühe Fassung.** Zeronado läuft bisher nur auf wenigen Testservern. Halte beim Ausprobieren deinen alten DNS-Server bereit.

## Was es kann

- **Werbung und Tracker blockieren**, im ganzen Netz, mit bekannten Listen und eigenen Regeln.
- **Namen selbst auflösen.** Klappt das nicht, fragt Zeronado einen verschlüsselten Anbieter über TLS, HTTPS, QUIC oder HTTP/3. Die Anbieter werden täglich gemessen, der schnellste kommt zuerst dran.
- **Regeln je Gerät, Gruppe oder Netz.** Einzelne Dienste wie TikTok oder YouTube sperren oder freigeben, nicht nur ganze Kategorien.
- **Kinderschutz.** Zeitkonten, Schlafenszeit, Hausaufgabenzeit und eine Seite, auf der Kinder um Freigabe bitten.
- **Ein Protokoll zum Anfassen.** Jede Zeile nennt den Grund, sperren und freigeben geht direkt dort.
- **Zwei Server, eine Adresse.** Fällt der erste aus, übernimmt der zweite.
- **Konten mit Rollen** für Admins, Eltern, Mitglieder und Gäste.
- **Home Assistant, REST-API und MCP.** Der KI-Assistent ist freiwillig und bleibt aus, bis du einen eigenen Schlüssel einträgst.
- **Oberfläche auf Deutsch und Englisch.**

![Protokoll](bilder/protokoll-de.jpg)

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

### Danach

1. `http://<Adresse des Servers>:8080` öffnen und dein Konto anlegen.
2. Die Adresse des Servers im Router als DNS-Server eintragen.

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
