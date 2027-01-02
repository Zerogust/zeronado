# Betrieb mit Docker

[English](README.md)

Gebraucht werden Linux und Docker mit Compose. Aus diesem Ordner:

```sh
docker compose up -d
```

Danach `http://<IP des Rechners>:8080` öffnen und ein Konto anlegen. Wenn alles läuft, im Router die IP des Rechners als DNS-Server eintragen.

Einstellungen, Listen und Statistik liegen im Volume `zeronado_daten`. Sie bleiben bei einer Aktualisierung erhalten, `docker compose down -v` löscht sie.

## Aktualisieren

```sh
docker compose pull && docker compose up -d
```

Ohne Compose:

```sh
docker pull ghcr.io/zerogust/zeronado:latest
docker stop zeronado && docker rm zeronado
docker run -d --name zeronado --network host --restart unless-stopped \
  -v zeronado:/daten ghcr.io/zerogust/zeronado:latest
```

Uhrzeiten in Regeln und Zeitkonten richten sich nach `TZ` in `compose.yaml`, ab Werk `Europe/Berlin`.

Ob es eine neue Version gibt, steht in der Oberfläche unter „Server“.

## Port 53 ist schon belegt

Auf Ubuntu und einigen anderen Systemen lauscht dort `systemd-resolved`. Im Protokoll steht dann `address already in use`. Prüfen:

```sh
sudo ss -lunp 'sport = :53'
```

Den lokalen Lauscher abschalten. `9.9.9.9` ist hier der DNS-Server, den der Rechner selbst benutzt:

```sh
sudo mkdir -p /etc/systemd/resolved.conf.d
printf '[Resolve]\nDNS=9.9.9.9\nDNSStubListener=no\n' | sudo tee /etc/systemd/resolved.conf.d/zeronado.conf
sudo ln -sf /run/systemd/resolve/resolv.conf /etc/resolv.conf
sudo systemctl restart systemd-resolved
```

Zurück geht es, indem du die Datei löschst, `/etc/resolv.conf` wieder auf `/run/systemd/resolve/stub-resolv.conf` zeigen lässt und den Dienst neu startest.

## Host-Netz oder Ports

`compose.yaml` nutzt das Netz des Rechners, damit jedes Gerät einzeln erkannt wird. Die Variante mit Ports steht dort als Kommentar. Mit ihr fehlt die MAC-Adresse der Geräte, und je nach System erscheinen alle Geräte als eines. Unter Docker Desktop (Windows, Mac) eignet sich der Container nur zum Ausprobieren.

Die Ports 53 und 8080 gehören nie ins Internet.

## DHCP-Server

In `compose.yaml` das Abbild `ghcr.io/zerogust/zeronado:dhcp` eintragen, `NET_RAW` einschalten und das Host-Netz behalten. Vorher den DHCP-Server im Router ausschalten.

## Eigener Ordner statt Volume

Das Programm läuft als Nutzer 10001 und braucht dort Schreibrechte:

```sh
sudo install -d -o 10001 -g 10001 -m 700 /srv/zeronado
```

In `compose.yaml` dann `- /srv/zeronado:/daten` eintragen.
