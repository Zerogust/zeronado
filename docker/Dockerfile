# syntax=docker/dockerfile:1
# Bauen aus dem Projektordner:
#   docker build -f docker/Dockerfile -t zeronado kern
# Mit DHCP-Server zusätzlich --target dhcp, für beide Architekturen
#   docker buildx build --platform linux/amd64,linux/arm64 …

ARG GO=1.27.5
ARG ALPINE=3.25

# Übersetzt wird immer auf der eigenen Architektur, Go kann das für andere mit.
FROM --platform=$BUILDPLATFORM golang:${GO}-alpine${ALPINE} AS bau
WORKDIR /quelle
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETOS TARGETARCH FASSUNG=entwicklung
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -buildvcs=false -ldflags="-s -w -X main.fassung=$FASSUNG" -o /zeronado .

FROM alpine:${ALPINE} AS basis
RUN apk add --no-cache ca-certificates tzdata libcap-setcap \
 && adduser -D -H -u 10001 -s /sbin/nologin zeronado \
 && install -d -o zeronado -g zeronado -m 700 /daten
COPY --from=bau /zeronado /usr/local/bin/zeronado
COPY lizenzen /usr/share/licenses/zeronado
ENV TZ=Europe/Berlin
VOLUME /daten
EXPOSE 53/udp 53/tcp 8080/tcp
# Der DNS-Teil startet vor der Oberfläche. Antwortet sie, laufen beide.
ENV WEB_PORT=8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s \
  CMD wget -q -T 4 -O /dev/null "http://127.0.0.1:${WEB_PORT}/api/ich" || exit 1
ENTRYPOINT ["/usr/local/bin/zeronado", "-daten", "/daten"]

# Die Rechte hängen am Programm, weil es nicht als root läuft. Fehlt dem
# Container eines davon, startet es gar nicht. Deshalb gibt es zwei Fassungen.
FROM basis AS dhcp
RUN setcap cap_net_bind_service,cap_net_raw=+ep /usr/local/bin/zeronado && apk del libcap-setcap
ENV ZERONADO_ABBILD=ghcr.io/zerogust/zeronado:dhcp
USER 10001:10001
EXPOSE 67/udp

FROM basis AS standard
RUN setcap cap_net_bind_service=+ep /usr/local/bin/zeronado && apk del libcap-setcap
ENV ZERONADO_ABBILD=ghcr.io/zerogust/zeronado:latest
USER 10001:10001
