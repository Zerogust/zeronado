#!/usr/bin/env bash
# Installiert Zeronado in einem neuen LXC-Container auf Proxmox VE oder
# aktualisiert vorhandene.
#
# In der Shell des Proxmox-Servers als root:
#   bash -c "$(curl -fsSL https://github.com/Zerogust/zeronado/releases/latest/download/installieren.sh)"
#
# Es erscheint ein Menü. Ohne Terminal oder mit OHNE_FRAGEN=1 gelten die
# Vorgaben. Alles lässt sich auch vorher festlegen, zum Beispiel:
#   IP=192.168.1.5/24 GW=192.168.1.1 bash -c "$(curl …)"
# Möglich sind CTID, NAME, KERNE, RAM (MB), PLATTE (GB), SPEICHER, BRIDGE, VLAN,
# IP (dhcp oder Adresse/Maske), GW, DNS und QUELLE.
#
# Aktualisieren ohne Menü: AKTUALISIEREN=alle oder AKTUALISIEREN=<Nummer>.
#
# Andere Container und die Einstellungen des Servers bleiben unberührt.

# Alles steckt in Funktionen, damit eine halb geladene Datei nichts tut.
set -Eeuo pipefail
export LC_ALL=C.UTF-8

titel="Zeronado"
programm="zeronado"
QUELLE=${QUELLE:-https://github.com/Zerogust/zeronado/releases/latest/download}

angelegt=""
ordner=""
bericht=""

if [ -t 1 ]; then
  gruen=$'\e[32m' rot=$'\e[31m' gelb=$'\e[33m' fett=$'\e[1m' normal=$'\e[0m' zeile=$'\r\e[K'
else
  gruen="" rot="" gelb="" fett="" normal="" zeile=""
fi

laeuft() { if [ -t 1 ]; then printf '%s … %s' "$zeile" "$1"; fi; }
gut() { printf '%s %s✔%s %s\n' "$zeile" "$gruen" "$normal" "$1"; }
hinweis() { printf '%s %s!%s %s\n' "$zeile" "$gelb" "$normal" "$1"; }
stirb() {
  printf '%s %s✘ %s%s\n' "$zeile" "$rot" "$1" "$normal" >&2
  exit 1
}

raeume_auf() {
  local code=$?
  trap - EXIT ERR INT TERM
  if [ "$code" -ne 0 ]; then
    if [ -n "$bericht" ] && [ -s "$bericht" ]; then
      echo "   Letzte Meldungen:" >&2
      tail -n 12 "$bericht" | sed 's/^/   /' >&2
    fi
    # Nur der Container, den dieser Lauf selbst angelegt hat.
    if [ -n "$angelegt" ]; then
      pct stop "$angelegt" >/dev/null 2>&1 || true
      if pct destroy "$angelegt" --purge 1 >/dev/null 2>&1; then
        echo "   Der angefangene Container $angelegt ist wieder entfernt." >&2
      else
        echo "   Der angefangene Container $angelegt ließ sich nicht entfernen: pct destroy $angelegt" >&2
      fi
    fi
  fi
  if [ -n "$ordner" ]; then rm -rf "$ordner"; fi
  exit "$code"
}

fragbar() { [ -z "${OHNE_FRAGEN:-}" ] && [ -t 0 ] && [ -t 1 ] && command -v whiptail >/dev/null; }

# Abbrechen im Menü beendet das Skript, bevor etwas angelegt ist.
dialog() {
  local aus
  if aus=$(whiptail --backtitle "$titel" --title "$1" --ok-button Weiter --cancel-button Abbrechen "${@:2}" 3>&1 1>&2 2>&3); then
    printf '%s' "$aus"
  else
    return 1
  fi
}
frage() { dialog "$1" --inputbox "$2" 10 64 "$3"; }

pruefe_umgebung() {
  command -v pveversion >/dev/null ||
    stirb "Das ist kein Proxmox VE. Starte den Befehl in der Shell deines Proxmox-Servers."
  [ "$(id -u)" -eq 0 ] || stirb "Dafür sind root-Rechte nötig. Öffne in Proxmox den Server und dort „Shell“."
  [ "$(dpkg --print-architecture)" = amd64 ] || stirb "Bisher gibt es das Programm nur für 64-Bit-PCs (amd64)."
  local v
  v=$(pveversion | sed -E 's|^pve-manager/([0-9]+).*|\1|')
  [ "$v" -ge 7 ] || stirb "Nötig ist Proxmox VE 7 oder neuer, hier läuft Version $v."
  [ -n "$QUELLE" ] || stirb "Es fehlt die Adresse, von der das Programm geladen wird (QUELLE)."
}

hole() {
  if command -v curl >/dev/null; then
    curl -fsSL --retry 3 --connect-timeout 15 -o "$2" "$1"
  else
    wget -q --tries=3 --timeout=15 -O "$2" "$1"
  fi
}

# Speicher, die gerade erreichbar sind: Name und freier Platz in GB.
speicher_fuer() {
  { timeout 90 pvesm status --content "$1" --enabled 1 2>>"$bericht" || true; } |
    awk '$3 == "active" {print $1, int($6 / 1048576)}' | sort -k2,2nr
}

# Die Bridge, über die der Server selbst ins Netz geht, samt VLAN.
finde_netz() {
  local dev unten
  dev=$(ip -4 route show default | awk '!d {for (i = 1; i < NF; i++) if ($i == "dev") d = $(i + 1)} END {print d}')
  [ -n "$dev" ] || dev=$(ip -6 route show default | awk '!d {for (i = 1; i < NF; i++) if ($i == "dev") d = $(i + 1)} END {print d}')
  netz_bridge="" netz_vlan=""
  if [ -n "$dev" ] && [ -r "/proc/net/vlan/$dev" ]; then
    netz_vlan=$(awk '/VID:/ {for (i = 1; i < NF; i++) if ($i == "VID:") print $(i + 1)}' "/proc/net/vlan/$dev")
    unten=$(awk '/^Device:/ {print $2}' "/proc/net/vlan/$dev")
    dev=$unten
  fi
  if ist_bridge "$dev"; then
    netz_bridge=$dev
  elif [ -n "$dev" ] && command -v ovs-vsctl >/dev/null; then
    netz_bridge=$(ovs-vsctl iface-to-br "$dev" 2>/dev/null || true)
  fi
  if [ -z "$netz_bridge" ]; then
    netz_vlan=""
    netz_bridge=$(head -n 1 <<<"$(bridges)")
  fi
}
ist_bridge() { [ -n "${1:-}" ] && grep -qxF -- "$1" <<<"$(bridges)"; }
bridges() {
  local d
  for d in /sys/class/net/*/bridge; do
    [ -d "$d" ] || continue
    d=${d%/bridge} d=${d##*/}
    # Hilfsbridges der Proxmox-Firewall gehören einzelnen Gästen.
    case $d in fwbr* | docker* | br-* | virbr* | lxcbr*) continue ;; esac
    if [ "$(cat "/sys/class/net/$d/operstate")" != down ]; then echo "$d"; fi
  done
  if command -v ovs-vsctl >/dev/null; then ovs-vsctl list-br 2>/dev/null || true; fi
}

gueltige_ip() {
  [[ $1 =~ ^([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})$ ]] || return 1
  local i
  for i in 1 2 3 4; do [ "$((10#${BASH_REMATCH[i]}))" -le 255 ] || return 1; done
}
zahl() { [[ $1 =~ ^[0-9]{1,9}$ ]] && [ "$((10#$1))" -ge "$2" ] && [ "$((10#$1))" -le "$3" ]; }

pruefe_angaben() {
  zahl "$CTID" 100 999999999 || stirb "Die Nummer des Containers muss mindestens 100 sein: $CTID"
  if [ -e "/etc/pve/.vmlist" ] && grep -q "\"$CTID\":" /etc/pve/.vmlist; then stirb "Die Nummer $CTID ist schon vergeben."; fi
  [[ $NAME =~ ^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$ ]] || stirb "Der Name darf nur Buchstaben, Ziffern und Bindestriche enthalten: $NAME"
  zahl "$KERNE" 1 "$(nproc)" || stirb "Prozessorkerne: Erlaubt sind 1 bis $(nproc)."
  zahl "$RAM" 256 1048576 || stirb "Arbeitsspeicher: Nötig sind mindestens 256 MB."
  zahl "$PLATTE" 2 10000 || stirb "Festplatte: Nötig sind mindestens 2 GB."
  ist_bridge "$BRIDGE" || stirb "Die Netzwerk-Bridge „$BRIDGE“ gibt es nicht oder sie ist nicht verbunden."
  [ -z "$VLAN" ] || zahl "$VLAN" 1 4094 || stirb "Das VLAN muss zwischen 1 und 4094 liegen: $VLAN"
  if [ "$IP" != dhcp ]; then
    gueltige_ip "${IP%/*}" && [[ $IP == */* ]] && zahl "${IP#*/}" 8 30 || stirb "Die Adresse braucht die Form 192.168.1.5/24: $IP"
    gueltige_ip "$GW" || stirb "Zur festen Adresse gehört die Adresse des Routers (GW), zum Beispiel 192.168.1.1."
    if ping -c 2 -W 1 "${IP%/*}" >/dev/null 2>&1; then stirb "Die Adresse ${IP%/*} benutzt schon ein anderes Gerät."; fi
  fi
}

waehle_speicher() {
  local liste frei name auswahl=()
  liste=$(speicher_fuer rootdir)
  [ -n "$liste" ] || stirb "Kein erreichbarer Speicher nimmt Container auf. In Proxmox unter Rechenzentrum, Storage „Container“ erlauben."
  if [ -z "${SPEICHER:-}" ]; then
    SPEICHER=$(awk 'NR == 1 {print $1}' <<<"$liste")
    if fragbar && [ "$(wc -l <<<"$liste")" -gt 1 ]; then
      while read -r name frei; do auswahl+=("$name" "$frei GB frei"); done <<<"$liste"
      SPEICHER=$(dialog "Speicher" --menu "Wohin soll der Container?" 16 64 7 "${auswahl[@]}") || stirb "Abgebrochen."
    fi
  fi
  frei=$(awk -v s="$SPEICHER" '$1 == s {print $2}' <<<"$liste")
  [ -n "$frei" ] || stirb "Der Speicher „$SPEICHER“ ist nicht erreichbar oder nimmt keine Container auf."
  [ "$frei" -ge "$PLATTE" ] || stirb "Auf „$SPEICHER“ sind nur $frei GB frei, nötig sind $PLATTE GB."
}

# Container, die dieses Skript angelegt hat, erkennbar an der Beschreibung.
vorhandene() {
  local f
  for f in /etc/pve/lxc/*.conf; do
    [ -r "$f" ] || continue
    if grep -qx "#$titel" <<<"$(sed '/^\[/q' "$f")"; then f=${f##*/}; echo "${f%.conf}"; fi
  done
}

# Fragt, was zu tun ist, und setzt dafür AKTUALISIEREN.
frage_vorhaben() {
  local id auswahl=() da
  da=$(vorhandene)
  [ -n "$da" ] || return 0
  for id in $da; do auswahl+=("$id" "Container $id aktualisieren"); done
  if [ "$(wc -l <<<"$da")" -gt 1 ]; then auswahl+=(alle "Alle aktualisieren"); fi
  id=$(dialog "Zeronado ist schon da" --menu "Was möchtest du tun?" 16 64 7 "${auswahl[@]}" neu "Noch einen Container anlegen") || stirb "Abgebrochen."
  if [ "$id" != neu ]; then AKTUALISIEREN=$id; fi
}

aktualisiere() {
  local id liste=$1 fehler=0 fertig=0
  if [ "$liste" = alle ]; then
    liste=$(vorhandene)
    [ -n "$liste" ] || stirb "Auf diesem Server gibt es noch keinen Container mit Zeronado."
  else
    zahl "$liste" 100 999999999 && [ -e "/etc/pve/lxc/$liste.conf" ] || stirb "Den Container $liste gibt es auf diesem Server nicht."
  fi
  lade_programm
  for id in $liste; do
    if [ "$(pct status "$id")" != "status: running" ]; then
      hinweis "Container $id läuft nicht und wird ausgelassen"
      continue
    fi
    pct exec "$id" -- test -x "/usr/local/bin/$programm" || stirb "Im Container $id gibt es kein Zeronado."
    laeuft "Container $id aktualisieren"
    CTID=$id
    pct push "$id" "$ordner/$programm" "/usr/local/bin/$programm.neu" --perms 755 >>"$bericht" 2>&1
    schreibe_dienste
    # Den Wechsel samt Sicherung und Rückweg macht das neue Programm selbst.
    if pct exec "$id" -- "/usr/local/bin/$programm.neu" -daten "/var/lib/$programm" -aktualisieren "/usr/local/bin/$programm.neu" >>"$bericht" 2>&1; then
      pct exec "$id" -- systemctl enable --now "$programm-update.path" >>"$bericht" 2>&1
      gut "Container $id: $(tail -n 1 <<<"$(pct exec "$id" -- "/usr/local/bin/$programm" -version)") läuft"
      fertig=$((fertig + 1))
    else
      fehler=1
      hinweis "Container $id: Das Update hat nicht geklappt"
      tail -n 4 "$bericht" | sed 's/^/   /'
    fi
  done
  [ "$fehler" = 0 ] || exit 1
  [ "$fertig" -gt 0 ] || stirb "Es wurde nichts aktualisiert."
  printf '\n %sFertig.%s Deine Einstellungen sind unverändert.\n\n' "$fett" "$normal"
}

menue() {
  local weg auswahl=() b
  weg=$(dialog "Installation" --menu "Zeronado kommt in einen eigenen, neuen Container." 12 64 2 \
    standard "Empfohlen, ohne weitere Fragen" \
    erweitert "Alles selbst festlegen") || stirb "Abgebrochen."
  [ "$weg" = erweitert ] || return 0
  CTID=$(frage "Nummer" "Nummer des Containers" "$CTID") || stirb "Abgebrochen."
  NAME=$(frage "Name" "Name des Containers" "$NAME") || stirb "Abgebrochen."
  KERNE=$(frage "Prozessor" "Anzahl der Kerne" "$KERNE") || stirb "Abgebrochen."
  RAM=$(frage "Arbeitsspeicher" "Arbeitsspeicher in MB" "$RAM") || stirb "Abgebrochen."
  PLATTE=$(frage "Festplatte" "Größe in GB" "$PLATTE") || stirb "Abgebrochen."
  while read -r b; do auswahl+=("$b" "$([ "$b" = "$BRIDGE" ] && echo "benutzt auch der Server" || echo " ")"); done < <(bridges | sort -u)
  BRIDGE=$(dialog "Netzwerk" --default-item "$BRIDGE" --menu "Über welche Bridge?" 16 64 7 "${auswahl[@]}") || stirb "Abgebrochen."
  VLAN=$(frage "VLAN" "VLAN-Nummer, leer für keins" "$VLAN") || stirb "Abgebrochen."
  frage_adresse
}

frage_adresse() {
  IP=$(frage "Adresse" "Feste Adresse wie 192.168.1.5/24, oder „dhcp“ für eine vom Router" "$IP") || stirb "Abgebrochen."
  if [ "$IP" != dhcp ]; then GW=$(frage "Router" "Adresse des Routers" "${GW:-$(ip -4 route show default | awk 'NR == 1 {print $3}')}") || stirb "Abgebrochen."; fi
}

# Legt den Container an. Ältere Proxmox-Fassungen kennen das neueste Debian
# noch nicht, dann kommt das davor.
lege_an() {
  local ablagen ablage v datei da netz weiter=()
  ablagen=$(speicher_fuer vztmpl | awk '{print $1}')
  [ -n "$ablagen" ] || stirb "Kein erreichbarer Speicher nimmt Vorlagen auf. In Proxmox unter Rechenzentrum, Storage „Container-Template“ erlauben."
  ablage=$(head -n 1 <<<"$ablagen")
  if grep -qx local <<<"$ablagen"; then ablage=local; fi
  netz="name=eth0,bridge=$BRIDGE,ip=$IP"
  if [ "$IP" != dhcp ]; then netz+=",gw=$GW"; fi
  if [ -n "$VLAN" ]; then netz+=",tag=$VLAN"; fi
  if [ -n "$DNS" ]; then weiter+=(--nameserver "$DNS"); fi

  laeuft "Liste der Vorlagen holen"
  pveam update >>"$bericht" 2>&1 || true
  for v in 13 12 11; do
    da=$(pveam list "$ablage" 2>>"$bericht" | awk -v m="debian-$v-standard_.*_amd64" '$1 ~ m {print $1}' | sort -V | tail -n 1 || true)
    if [ -z "$da" ]; then
      datei=$(pveam available --section system 2>>"$bericht" | awk -v m="^debian-$v-standard_.*_amd64" '$2 ~ m {print $2}' | sort -V | tail -n 1 || true)
      [ -n "$datei" ] || continue
      laeuft "Vorlage Debian $v laden"
      pveam download "$ablage" "$datei" >>"$bericht" 2>&1 || continue
      da="$ablage:vztmpl/$datei"
    fi
    laeuft "Container $CTID mit Debian $v anlegen"
    if pct create "$CTID" "$da" --hostname "$NAME" --unprivileged 1 --features nesting=1 \
      --cores "$KERNE" --memory "$RAM" --swap 512 --rootfs "$SPEICHER:$PLATTE" --net0 "$netz" \
      --onboot 1 --timezone host --tags dns --description "$titel" ${weiter[@]+"${weiter[@]}"} >>"$bericht" 2>&1; then
      angelegt=$CTID
      gut "Container $CTID ($NAME) mit Debian $v auf „$SPEICHER“ angelegt"
      return
    fi
    if ! grep -qi 'unsupported debian version' <<<"$(tail -n 5 "$bericht")"; then stirb "Der Container ließ sich nicht anlegen."; fi
  done
  stirb "Es gibt keine passende Debian-Vorlage. Hat der Server Internet?"
}

adresse_von() { pct exec "$CTID" -- ip -4 -o addr show dev eth0 scope global 2>/dev/null | awk 'NR == 1 {sub(/\/.*/, "", $4); print $4}'; }

warte_auf_netz() {
  local i
  adresse=""
  laeuft "Auf das Netzwerk warten"
  for ((i = 0; i < 40; i++)); do
    adresse=$(adresse_von || true)
    if [ -n "$adresse" ]; then return 0; fi
    sleep 1
  done
  return 1
}

starte() {
  local netz
  pct start "$CTID" >>"$bericht" 2>&1 || stirb "Der Container startet nicht."
  if ! warte_auf_netz; then
    [ "$IP" = dhcp ] || stirb "Der Container bekommt die Adresse $IP nicht."
    fragbar || stirb "Der Router vergibt keine Adresse. Lege sie fest: IP=192.168.1.5/24 GW=192.168.1.1 vor den Befehl schreiben."
    hinweis "Der Router vergibt keine Adresse."
    IP=192.168.1.5/24
    frage_adresse
    [ "$IP" != dhcp ] || stirb "Ohne Adresse geht es nicht."
    gueltige_ip "${IP%/*}" && gueltige_ip "$GW" || stirb "Die Adresse braucht die Form 192.168.1.5/24."
    netz="name=eth0,bridge=$BRIDGE,ip=$IP,gw=$GW${VLAN:+,tag=$VLAN}"
    pct stop "$CTID" >>"$bericht" 2>&1
    pct set "$CTID" --net0 "$netz" >>"$bericht" 2>&1 || stirb "Die Adresse $IP nimmt Proxmox nicht an."
    pct start "$CTID" >>"$bericht" 2>&1
    warte_auf_netz || stirb "Auch mit $IP kommt keine Verbindung zustande."
  fi
  gut "Netzwerk steht, Adresse $adresse"
}

lade_programm() {
  local soll ist
  laeuft "Programm laden"
  hole "$QUELLE/$programm-linux-amd64" "$ordner/$programm" 2>>"$bericht" || stirb "Das Programm ließ sich nicht laden: $QUELLE"
  hole "$QUELLE/SHA256SUMS" "$ordner/summen" 2>>"$bericht" || stirb "Die Prüfsumme ließ sich nicht laden: $QUELLE"
  soll=$(awk -v n="$programm-linux-amd64" '$2 == n || $2 == "*" n {print $1}' "$ordner/summen")
  ist=$(sha256sum "$ordner/$programm" | awk '{print $1}')
  [ -n "$soll" ] && [ "$soll" = "$ist" ] || stirb "Die Prüfsumme stimmt nicht. Die Datei ist beschädigt oder verändert."
  gut "Programm geladen und geprüft"
}

schreibe_dienste() {
  cat >"$ordner/dienst" <<ENDE
[Unit]
Description=$titel
Wants=network-online.target
After=network-online.target

[Service]
User=$programm
StateDirectory=$programm
StateDirectoryMode=0700
ExecStart=/usr/local/bin/$programm -daten /var/lib/$programm
AmbientCapabilities=CAP_NET_BIND_SERVICE CAP_NET_RAW CAP_NET_ADMIN
CapabilityBoundingSet=CAP_NET_BIND_SERVICE CAP_NET_RAW CAP_NET_ADMIN
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
LimitNOFILE=65536
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
ENDE
  # Der Dienst läuft ohne root und kann sich nicht selbst ersetzen. Für den
  # Knopf in der Oberfläche legt er eine leere Datei ab, darauf startet das hier.
  cat >"$ordner/update" <<ENDE
[Unit]
Description=$titel aktualisieren

[Service]
Type=oneshot
ExecStart=/usr/local/bin/$programm -daten /var/lib/$programm -aktualisieren netz
TimeoutStartSec=20min
NoNewPrivileges=yes
PrivateTmp=yes
ENDE
  cat >"$ordner/ausloeser" <<ENDE
[Unit]
Description=Wartet auf den Update-Knopf von $titel

[Path]
PathExists=/var/lib/$programm/update-anfordern

[Install]
WantedBy=multi-user.target
ENDE
  pct push "$CTID" "$ordner/dienst" "/etc/systemd/system/$programm.service" --perms 644 >>"$bericht" 2>&1
  pct push "$CTID" "$ordner/update" "/etc/systemd/system/$programm-update.service" --perms 644 >>"$bericht" 2>&1
  pct push "$CTID" "$ordner/ausloeser" "/etc/systemd/system/$programm-update.path" --perms 644 >>"$bericht" 2>&1
  pct exec "$CTID" -- systemctl daemon-reload >>"$bericht" 2>&1
}

richte_ein() {
  laeuft "Programm einrichten"
  pct push "$CTID" "$ordner/$programm" "/usr/local/bin/$programm" --perms 755 >>"$bericht" 2>&1
  schreibe_dienste
  # Die Zertifikate braucht das Programm, um Listen über https zu laden.
  if ! pct exec "$CTID" -- test -s /etc/ssl/certs/ca-certificates.crt; then
    laeuft "Zertifikate einrichten"
    pct exec "$CTID" -- sh -ec 'apt-get -q update; DEBIAN_FRONTEND=noninteractive apt-get -qy install --no-install-recommends ca-certificates' >>"$bericht" 2>&1 ||
      stirb "Der Container erreicht das Internet nicht."
  fi
  pct exec "$CTID" -- sh -ec "
    id $programm >/dev/null 2>&1 || useradd --system --home-dir /var/lib/$programm --shell /usr/sbin/nologin $programm
    systemctl enable --now $programm $programm-update.path" >>"$bericht" 2>&1 || stirb "Das Programm startet nicht."

  laeuft "Auf den ersten Start warten"
  local i
  for ((i = 0; i < 60; i++)); do
    if pct exec "$CTID" -- bash -c '</dev/tcp/127.0.0.1/53 && </dev/tcp/127.0.0.1/8080' >/dev/null 2>&1; then
      gut "$titel läuft"
      return
    fi
    sleep 1
  done
  pct exec "$CTID" -- journalctl -u "$programm" -n 12 --no-pager -o cat >>"$bericht" 2>&1 || true
  stirb "Das Programm antwortet nicht."
}

hauptteil() {
  trap raeume_auf EXIT
  trap 'stirb "Abgebrochen."' INT TERM
  trap 'printf "%s %s✘ Unerwarteter Fehler in Zeile %s%s\n" "$zeile" "$rot" "$LINENO" "$normal" >&2' ERR

  printf '\n %s%s für Proxmox VE%s\n\n' "$fett" "$titel" "$normal"
  pruefe_umgebung
  ordner=$(mktemp -d)
  bericht="$ordner/bericht"
  : >"$bericht"

  AKTUALISIEREN=${AKTUALISIEREN:-}
  if [ -z "$AKTUALISIEREN" ] && fragbar; then frage_vorhaben; fi
  if [ -n "$AKTUALISIEREN" ]; then
    aktualisiere "$AKTUALISIEREN"
    return
  fi

  finde_netz
  CTID=${CTID:-$(pvesh get /cluster/nextid)}
  NAME=${NAME:-$programm}
  KERNE=${KERNE:-$(($(nproc) > 1 ? 2 : 1))}
  RAM=${RAM:-1024}
  PLATTE=${PLATTE:-4}
  if [ -z "${BRIDGE:-}" ]; then
    BRIDGE=$netz_bridge
    VLAN=${VLAN:-$netz_vlan}
  fi
  VLAN=${VLAN:-}
  IP=${IP:-dhcp}
  GW=${GW:-}
  DNS=${DNS:-}
  [ -n "$BRIDGE" ] || stirb "Es gibt keine Netzwerk-Bridge. Lege in Proxmox unter Netzwerk eine an."

  if fragbar; then menue; fi
  laeuft "Angaben prüfen"
  pruefe_angaben
  waehle_speicher
  gut "Angaben geprüft: Bridge $BRIDGE${VLAN:+, VLAN $VLAN}, $KERNE Kerne, $RAM MB, $PLATTE GB"

  # Erst laden, dann anlegen. Schlägt es fehl, ist noch nichts passiert.
  lade_programm
  lege_an
  starte
  richte_ein
  angelegt="" # ab hier bleibt der Container

  printf '\n %sFertig.%s Öffne jetzt im Browser:\n\n   %shttp://%s:8080%s\n\n' "$fett" "$normal" "$gruen" "$adresse" "$normal"
  echo " Lege dort dein Konto an. Danach trägst du $adresse in deinem Router als DNS-Server ein."
  if [ "$IP" = dhcp ]; then echo " Stelle im Router ein, dass der Container diese Adresse immer behält."; fi
  echo
}

hauptteil
