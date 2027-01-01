# Contributing

Thanks for helping. English and German are both fine.

- **Bugs:** open an issue with your version (`zeronado -version`), how you run it (Proxmox, Docker, VM) and what you expected. Remove private domains, addresses and keys from logs first.
- **Security problems:** don't open an issue, see [SECURITY.md](SECURITY.md).
- **Larger changes:** open an issue before you start, so we can agree on the direction.

Before a pull request, run this in `kern`:

```sh
gofmt -l internal main.go
go vet ./...
go test ./...
```

New text in the interface is written in German and needs its English version in `kern/internal/web/ui/en.json`.

Add a sign-off line to your commits (`git commit -s`). With it you confirm the [Developer Certificate of Origin](https://developercertificate.org/), which means you have the right to contribute the code under AGPL-3.0.
