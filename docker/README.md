# Running with Docker

[Deutsch](LIESMICH.md)

You need Linux and Docker with Compose. From this folder:

```sh
docker compose up -d
```

Then open `http://<IP of the machine>:8080` and create your account. Once everything works, enter the IP of the machine as the DNS server in your router.

Settings, lists and statistics are stored in the volume `zeronado_daten`. They survive an update. `docker compose down -v` deletes them.

## Time zone

Rules and time budgets follow the time zone in `compose.yaml`. Change `TZ: Europe/Berlin` to yours, for example `America/New_York`.

## Updating

```sh
docker compose pull && docker compose up -d
```

Without Compose:

```sh
docker pull ghcr.io/zerogust/zeronado:latest
docker stop zeronado && docker rm zeronado
docker run -d --name zeronado --network host --restart unless-stopped \
  -e TZ=Europe/Berlin -v zeronado:/daten ghcr.io/zerogust/zeronado:latest
```

The **Server** page in the interface tells you when there is a new version.

## Port 53 is already in use

On Ubuntu and some other systems, `systemd-resolved` listens there. The log then says `address already in use`. To check:

```sh
sudo ss -lunp 'sport = :53'
```

Turn off the local listener. `9.9.9.9` is the DNS server the machine itself will use:

```sh
sudo mkdir -p /etc/systemd/resolved.conf.d
printf '[Resolve]\nDNS=9.9.9.9\nDNSStubListener=no\n' | sudo tee /etc/systemd/resolved.conf.d/zeronado.conf
sudo ln -sf /run/systemd/resolve/resolv.conf /etc/resolv.conf
sudo systemctl restart systemd-resolved
```

To undo this, delete the file, point `/etc/resolv.conf` back to `/run/systemd/resolve/stub-resolv.conf` and restart the service.

## Host network or ports

`compose.yaml` uses the network of the machine, so that every device is recognised on its own. The variant with ports is included there as a comment. It can't see the MAC addresses of your devices, and on some systems all devices appear as one. With Docker Desktop (Windows, Mac) the container is only good for trying things out.

Never make ports 53 and 8080 reachable from the internet.

## DHCP server

In `compose.yaml`, use the image `ghcr.io/zerogust/zeronado:dhcp`, turn on `NET_RAW` and keep the host network. Turn off the DHCP server in your router first.

## Your own folder instead of a volume

The program runs as user 10001 and needs write access there:

```sh
sudo install -d -o 10001 -g 10001 -m 700 /srv/zeronado
```

Then enter `- /srv/zeronado:/daten` in `compose.yaml`.
