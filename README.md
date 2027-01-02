<p align="center"><img src="kern/internal/web/ui/symbol-512.png" width="96" alt=""></p>

# Zeronado

A DNS ad blocker for your home network. It resolves names itself, blocks ads and trackers on every device, and gives parents simple controls. Your data stays on your own server.

[Deutsch](README.de.md)

![Short tour: overview, log and parental controls](bilder/demo-en.gif)

<sub>All pictures show an invented family.</sub>

> **Testers wanted.** Zeronado is new and has only run on a few test servers so far. Try it next to your current DNS server, start with a single device and [tell us what breaks or confuses you](https://github.com/Zerogust/zeronado/issues/new/choose). If you like it, a star helps others find it.

## What it does

- **Blocks ads and trackers** for the whole network, with well-known lists and your own rules.
- **Resolves names itself.** If that fails, it asks an encrypted provider over TLS, HTTPS, QUIC or HTTP/3. Providers are measured daily and the fastest goes first. If you like, it asks both at once and uses the faster answer.
- **Rules per device, group or network.** Block or allow single services such as TikTok or YouTube, not just whole categories.
- **Parental controls.** Time budgets, bedtimes, homework time, and a page where children can ask for access.
- **A log you can act on.** Every line says why something was blocked, and you can block or allow it right there.
- **Help with your router.** Zeronado recognises it and shows each step, for example for FRITZ!Box, Speedport, Omada, UniFi and ASUS. Some routers can also redirect devices that use their own DNS server.
- **Optional web filter.** A proxy that also removes ads coming from the same address as the page itself. It is off by default, and encrypted pages are only opened on the devices and sites you choose.
- **Two servers, one address.** The second server takes over if the first one fails.
- **Accounts with roles** for admins, parents, members and guests.
- **Home Assistant, REST API and MCP.** The optional AI assistant is off until you add your own key.
- **English and German** interface.

| Overview | Log | Parental controls |
|---|---|---|
| [![Overview](bilder/overview-en.jpg)](bilder/overview-en.jpg) | [![Log](bilder/log-en.jpg)](bilder/log-en.jpg) | [![Parental controls](bilder/kids-en.jpg)](bilder/kids-en.jpg) |

## Compared with Pi-hole and AdGuard Home

Both are mature projects with large communities. Zeronado is new. It aims to be one tool for a household, without add-ons.

| | Zeronado | Pi-hole | AdGuard Home |
|---|---|---|---|
| Blocks ads with lists and your own rules | Yes | Yes | Yes |
| Resolves names itself, without a provider | Yes | With Unbound | – |
| Encrypted providers (DoT, DoH) | Yes | With extra software | Yes |
| Encrypted DNS for your own devices | Yes | With extra software | Yes |
| Rules per device | Yes | Yes | Yes |
| Named device groups | Yes | Yes | Tags |
| Block single services such as TikTok | Yes | Own rules | Yes |
| Schedules | Yes | – | For blocked services |
| Daily time budgets for children | Yes | – | – |
| Children can ask for access | Yes | – | – |
| Accounts with roles | Yes | – | Accounts, no roles |
| Two-factor login | Yes | Yes | – |
| Second server with sync and a shared address | Yes | – | With extra software |
| Web filter for full addresses, not just names (proxy) | Yes, optional | – | Planned |
| DHCP server | Yes | Yes | Yes |
| REST API | Yes | Yes | Yes |
| MCP for AI assistants | Yes | – | – |
| License | AGPL-3.0 | EUPL-1.2 | GPL-3.0 |

“–” means we found nothing about it in the official documentation. As of January 2027: Pi-hole Core 6.7 with FTL 6.9.1, AdGuard Home 1.0.3. Something wrong or outdated? Please open an issue.

### Is it faster?

Under heavy load, yes. In a normal home you won't notice, because all three answer known and blocked names in under a millisecond. The first visit to a rarely used name takes longer when Zeronado resolves it itself, because the responsible servers are often far away. Turn on **Fast first visit** and it also asks an encrypted provider at the same time. That makes it as fast as the others, but the provider then sees every newly visited name. It is off by default.

| Median | Zeronado | Pi-hole | AdGuard Home |
|---|---|---|---|
| Blocked names, answers per second | **31,700** | 11,400 | 12,900 |
| Cached names, answers per second | **24,300** | 10,200 | 11,400 |
| Blocked name at 1,000 queries per second | 0.31 ms | 0.31 ms | 0.45 ms |
| First lookup of a less common name | 96 ms, or **27 ms** with Fast first visit | **27 ms** | 32 ms |
| Memory | 244 MB | **114 MB** | 495 MB |

We measured this ourselves with `dnsperf`: official Docker images, one after the other in the same container (2 cores of a Core i9-13900H, 1 GB of memory), with the same seven lists (1.2 million entries). Rate limits were off, everything else was left at its defaults. The test client ran on the same machine. First lookups were measured separately with 150 names each and Cloudflare as the provider, using Zeronado 0.4.0. All other rows are the median of three runs with Zeronado 0.3.0. Your numbers will differ.

## Install

### Proxmox VE

Run this as root in the shell of your Proxmox server. It creates a new container and leaves existing ones alone. The installer first asks for your language.

```sh
bash -c "$(curl -fsSL https://github.com/Zerogust/zeronado/releases/latest/download/install.sh)"
```

### Docker

```sh
docker run -d --name zeronado --network host --restart unless-stopped \
  -e TZ=Europe/Berlin -v zeronado:/daten ghcr.io/zerogust/zeronado:latest
```

Replace `Europe/Berlin` with your time zone, because time budgets and bedtimes depend on it. Compose, the DHCP server and help when port 53 is in use: [docker/README.md](docker/README.md).

### Updates

Zeronado checks GitHub once a day and tells you about new versions. It never installs them on its own.

- **Proxmox:** press **Update** on the Server page. Or run the install command again and choose “Update”. If a new version doesn't start properly, the old one comes back with its settings.
- **Docker:** pull the new image and recreate the container. The Server page shows the exact command.

### Afterwards

1. Open `http://<address of the server>:8080` and create your account.
2. Follow the router guide at the end of the setup. You can also find it later on the Network page.

Never make ports 53 and 8080 reachable from the internet.

## What it can't do

DNS blocking works by name. Ads that come from the same address as the content, as on YouTube, can't be removed this way. The optional web filter helps on some sites, but not with ads inside YouTube videos. Devices that use their own encrypted DNS or a VPN can get around it. Zeronado shows you when it notices that.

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
