<p align="center"><img src="kern/internal/web/ui/symbol-512.png" width="96" alt=""></p>

# Zeronado

A DNS ad blocker for your home network. It resolves names itself, blocks ads and trackers on every device, and gives parents simple controls. Your data stays on your own server.

[Deutsch](README.de.md)

![Overview](bilder/overview-en.jpg)

> **Early version.** Zeronado has run on a few test servers so far. Keep your old DNS server at hand when you try it.

## What it does

- **Blocks ads and trackers** for the whole network, with well-known lists and your own rules.
- **Resolves names itself.** If that fails, it asks an encrypted provider over TLS, HTTPS, QUIC or HTTP/3. Providers are measured daily and the fastest goes first.
- **Rules per device, group or network.** Block or allow single services such as TikTok or YouTube, not just whole categories.
- **Parental controls.** Time budgets, bedtimes, homework time, and a page where children can ask for access.
- **A log you can act on.** Every line says why something was blocked, and you can block or allow it right there.
- **Two servers, one address.** The second server takes over if the first one fails.
- **Accounts with roles** for admins, parents, members and guests.
- **Home Assistant, REST API and MCP.** The optional AI assistant is off until you add your own key.
- **English and German** interface.

![Log](bilder/log-en.jpg)

## Install

### Proxmox VE

Run this as root in the shell of your Proxmox server. It creates a new container and leaves existing ones alone. The installer speaks German for now.

```sh
bash -c "$(curl -fsSL https://github.com/Zerogust/zeronado/releases/latest/download/installieren.sh)"
```

### Docker

```sh
docker run -d --name zeronado --network host --restart unless-stopped \
  -v zeronado:/daten ghcr.io/zerogust/zeronado:latest
```

More options, such as the DHCP server, are described in [docker/LIESMICH.md](docker/LIESMICH.md) (German).

### Afterwards

1. Open `http://<address of the server>:8080` and create your account.
2. Enter the server's address as the DNS server in your router.

Never make ports 53 and 8080 reachable from the internet.

## What it can't do

DNS blocking works by name. Ads that come from the same address as the content, as on YouTube, can't be removed this way. Devices that use their own encrypted DNS or a VPN can get around it. Zeronado shows you when it notices that.

## Build it yourself

You need the Go version named in `kern/go.mod`.

```sh
cd kern
go test ./...
go build -trimpath -o zeronado .
```

The code and its comments are in German. Issues and pull requests in English are welcome, see [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[AGPL-3.0](LICENSE). Zeronado builds on [sdns](https://github.com/semihalev/sdns) and other open source components, listed in [drittanbieter.txt](kern/lizenzen/drittanbieter.txt). Block lists are downloaded from their publishers and keep their own licenses.
