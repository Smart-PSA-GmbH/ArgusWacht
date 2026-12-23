#!/usr/bin/env bash
# Copyright (c) 2026 Smart PSA GmbH
# SPDX-License-Identifier: MIT

set -euo pipefail
umask 077

fail() { printf 'ArgusWacht · %s\n' "$*" >&2; exit 1; }
has() { command -v "$1" >/dev/null 2>&1; }
as_admin() {
    if (( EUID == 0 )); then "$@"; else sudo -- "$@"; fi
}

uninstall_client() {
    local service_name=smart-psa-client.service unit=/etc/systemd/system/smart-psa-client.service
    local dir=/opt/smart-psa-client account fragment overrides answer backup file
    [[ $(uname -s) == Linux ]] || fail 'Die Deinstallation unterstützt den Linux-Client mit systemd.'
    [[ ! -L "$unit" && ! -L "$dir" ]] || fail 'Symbolischer Link am Dienst oder Installationsordner. Bitte manuell prüfen.'
    if [[ ! -e "$unit" ]]; then
        printf 'Kein Clientdienst unter %s. Nichts zu entfernen.\n' "$unit"
        if [[ -e "$dir" ]]; then printf '%s bleibt unverändert.\n' "$dir"; fi
        return 0
    fi

    # Never derive a privileged filesystem operation from a unit's contents.
    if [[ ! -f "$unit" ]] || ! grep -Fxq 'Description=Smart PSA Systemüberwachung' "$unit" ||
        ! grep -Fxq "ExecStart=\"$dir/monitor\" start" "$unit"; then
        fail 'Abweichender Dienst oder Installationspfad. Bitte manuell prüfen.'
    fi
    account=$(awk '/^User=/ {print substr($0, 6)}' "$unit")
    [[ $account =~ ^[a-z_][a-z0-9_-]{0,30}$ && $account != root ]] || fail 'Dienstkonto prüfen.'
    if [[ -e "$dir" ]]; then
        for file in monitor installation.json smart-psa.service; do
            [[ -f "$dir/$file" && ! -L "$dir/$file" ]] || fail "Unerwarteter Inhalt in $dir. Bitte manuell prüfen."
        done
    fi
    fragment=$(systemctl show -p FragmentPath --value "$service_name")
    overrides=$(systemctl show -p DropInPaths --value "$service_name")
    [[ $fragment == "$unit" && -z $overrides ]] || fail 'Abweichende systemd-Konfiguration. Bitte manuell prüfen.'

    printf '%s\n' 'Vorher die Überwachung dieses Rechners in der Zentrale ausschalten, damit kein Ausfall gemeldet wird.' \
        "Der Dienst $service_name wird gestoppt und entfernt. Die Dienstdatei und $dir werden gesichert." \
        "Das Konto $account und seine Dateirechte bleiben erhalten."
    if ! read -r -p 'Clientdienst entfernen? [j/N] ' answer; then answer=''; fi
    case $answer in
        j|J|ja|Ja|y|Y) ;;
        *) printf 'Abgebrochen. Keine Änderung.\n'; return 0 ;;
    esac

    as_admin systemctl disable --now "$service_name" || fail 'Dienst konnte nicht deaktiviert werden. Dateien unverändert.'
    backup=$(as_admin mktemp -d /opt/smart-psa-client-backup.XXXXXXXX)
    printf 'Geschützte Sicherung unter %s\n' "$backup"
    as_admin mv -- "$unit" "$backup/"
    as_admin systemctl daemon-reload
    if [[ -d "$dir" ]]; then as_admin mv -- "$dir" "$backup/"; fi
    printf 'Clientdienst entfernt. Bei Neuinstallation „2 Bestehendes Dienstkonto“ wählen und %s angeben.\n' "$account"
}

service=yes
update=
case ${1:-} in
    -h|--help)
        cat <<'HELP'
./install.sh [--no-service] [Optionen für monitor install]
./install.sh --repair
./install.sh --update-client
./install.sh --update-central PROGRAMMORDNER
./install.sh --uninstall
  Ohne Optionen richtet der Assistent eine Zentrale oder einen Client ein.
  Linux-Dienste werden aktiviert, gestartet und geprüft. Bei Bedarf werden
  Hilfspakete für den Protokollzugriff über APT oder DNF installiert.
  -request -server ADRESSE
                   Neue Clientanfrage an die Zentrale senden. Nummer dort
                   vergleichen und annehmen, danach hier bestätigen.
  -name ALIAS      Bei einer Clientanfrage einen eigenen Namen verwenden.
  -pair ADRESSE    Client mit der Kopplungsadresse aus der Zentrale einrichten
                   und die angezeigte Nummer dort vergleichen und bestätigen.
  -sources native  Für Linux-Clients nur Systemanmeldungen und Diensteliste wählen.
  --no-service     Im Benutzerkonto ohne Dienst und ohne sudo installieren.
  --repair         Registrierten Linux-Client unter /opt/smart-psa-client
                   samt gewähltem Docker-Export ohne neue Kopplung aktivieren.
  --update-client  Bestehenden systemd-Client einmalig für zentrale Updates
                   nachrüsten. Der Dienst wird kurz neu gestartet.
  --update-central PROGRAMMORDNER
                   Zentrale im Benutzerkonto aktualisieren und signierte
                   Client-Pakete aus diesem Quellstand bereitstellen.
  --uninstall      Linux-Clientdienst nach Rückfrage entfernen und Installation sichern.
  Bei Vorgabe von -role für einen Dienst auch -account new oder -account existing angeben.
HELP
        exit 0 ;;
    --update-central)
        (( $# == 2 )) || fail 'Programmordner der bestehenden Zentrale angeben.'
        (( EUID != 0 )) || fail 'Zentrale im eigenen Benutzerkonto aktualisieren.'
        update=central
        service=no
        central=$(CDPATH='' cd -- "$2" && pwd -P)
        [[ -f "$central/monitor" && ! -L "$central/monitor" && -O "$central/monitor" ]] ||
            fail 'Im Programmordner muss dein installiertes Programm monitor liegen.' ;;
    --update-client)
        (( $# == 1 )) && [[ $(uname -s) == Linux ]] || fail '--update-client allein auf Linux verwenden.'
        update=client ;;
    --repair)
        (( $# == 1 )) || fail '--repair allein aufrufen.'
        [[ $(uname -s) == Linux ]] || fail 'Die Reparatur unterstützt Linux mit systemd.'
        source_dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd -P)
        as_admin /bin/sh "$source_dir/examples/register-service.sh" --repair
        exit 0 ;;
    --uninstall)
        (( $# == 1 )) || fail '--uninstall allein aufrufen.'
        if [[ -e /etc/systemd/system/smart-psa-docker-events.service ]]; then
            printf 'Der separate Dienst smart-psa-docker-events.service bleibt unverändert.\n'
        fi
        uninstall_client
        exit 0 ;;
    --no-service) service=no; shift ;;
esac

if (( EUID == 0 )) && [[ ${SUDO_UID:-0} != 0 ]]; then
    fail 'Bitte ./install.sh ohne vorangestelltes sudo starten. Das Skript fordert Administratorrechte bei Bedarf selbst an.'
fi

source_dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd -P)
[[ -f "$source_dir/go.mod" && -f "$source_dir/main.go" ]] ||
    fail 'Das Skript im vollständigen ArgusWacht-Quellverzeichnis verwenden.'
minimum=$(awk '$1 == "go" {print $2; exit}' "$source_dir/go.mod")
[[ $minimum =~ ^[0-9]+\.[0-9]+(\.[0-9]+)?$ ]] || fail 'Go-Version in go.mod prüfen.'
IFS=. read -r min_major min_minor min_patch <<<"$minimum"

case $(uname -s) in
    Linux)  GOOS=linux ;;
    Darwin) GOOS=darwin ;;
    *) fail 'Das Skript unterstützt Linux und macOS.' ;;
esac
case $(uname -m) in
    x86_64|amd64)  GOARCH=amd64 ;;
    aarch64|arm64) GOARCH=arm64 ;;
    *) fail 'Ein 64-Bit-System mit AMD64 oder ARM64 wird benötigt.' ;;
esac
if [[ $service == yes ]]; then
    if [[ $GOOS == linux ]]; then
        if ! has systemctl || ! systemctl --system show --property=Version --value >/dev/null 2>&1; then
            fail 'systemd ist nicht erreichbar. Für eine Installation ohne Dienst ./install.sh --no-service verwenden.'
        fi
    fi
    (( EUID == 0 )) || has sudo || fail 'Für den Systemdienst wird sudo benötigt. Ohne Dienst ./install.sh --no-service verwenden.'
fi

# Test the installed compiler itself, without triggering Go's automatic toolchain download.
unset GOROOT
export GOOS GOARCH CGO_ENABLED=0 GOWORK=off GOFLAGS='' GOTOOLCHAIN=local
go_suitable() {
    local version major minor patch
    version=$("$1" version 2>/dev/null) || return 1
    [[ $version =~ ^go\ version\ go([0-9]+\.[0-9]+(\.[0-9]+)?)[[:space:]] ]] || return 1
    IFS=. read -r major minor patch <<<"${BASH_REMATCH[1]}"
    (( major > min_major || (major == min_major && (minor > min_minor ||
       (minor == min_minor && ${patch:-0} >= ${min_patch:-0}))) ))
}

download_tools() {
    local packages=()
    has tar || packages+=(tar)
    has gzip || packages+=(gzip)
    has curl || has wget || packages+=(ca-certificates curl)
    (( ${#packages[@]} )) || return 0
    if [[ $GOOS == linux && $service == yes && -t 0 ]] && { has apt-get || has dnf; }; then
        local answer
        read -r -p "Fehlende Download-Werkzeuge über die Paketverwaltung installieren (${packages[*]})? [j/N] " answer
        case $answer in
            j|J|ja|Ja|y|Y)
                if has apt-get; then
                    as_admin apt-get update
                    as_admin apt-get install -y --no-install-recommends "${packages[@]}"
                else
                    as_admin dnf install -y "${packages[@]}"
                fi
                return ;;
        esac
    fi
    fail 'Für den Go-Download bitte curl oder wget sowie CA-Zertifikate, tar und gzip installieren.'
}

# Go archives and SHA-256 values from https://go.dev/dl/
package="go1.26.12.$GOOS-$GOARCH"
install_go() {
    local archive="$work/go.tar.gz" expected actual url
    case $GOOS-$GOARCH in
        linux-amd64)  expected=625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f ;;
        linux-arm64)  expected=f9d17b1a3568a74cf5ff519f43de64dd6b90460fb0fc875324b3df8aba991428 ;;
        darwin-amd64) expected=2fe7122cfcb50fd1e41e804402900c9ff142bd00aa9e4ffaa0de4f0340b0b5e6 ;;
        darwin-arm64) expected=8b4ad658d0e26c675a8ea1577dd19720e0abaa71d1b74745fb780e271889674d ;;
    esac
    has sha256sum || has shasum || fail 'Für die SHA-256-Prüfung wird sha256sum oder shasum benötigt.'
    download_tools
    url="https://go.dev/dl/$package.tar.gz"
    printf 'Lade %s für ArgusWacht.\n' "$url"
    if has curl; then
        curl --disable --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
            --connect-timeout 15 --max-time 600 --retry 2 --output "$archive" "$url"
    else
        wget --no-config --https-only --timeout=30 --tries=3 -O "$archive" "$url"
    fi
    if has sha256sum; then actual=$(sha256sum <"$archive"); else actual=$(shasum -a 256 <"$archive"); fi
    [[ ${actual%% *} == "$expected" ]] || fail 'SHA-256-Prüfung des Go-Downloads fehlgeschlagen. Abbruch vor dem Entpacken.'
    tar -xzf "$archive" -C "$work"
    go_suitable "$work/go/bin/go" || fail "Das heruntergeladene Go passt nicht zu diesem System oder zu go.mod ($minimum)."
    mkdir "$base/$package"
    mv "$work/go" "$base/$package/"
}

base="${XDG_DATA_HOME:-$HOME/.local/share}/arguswacht"
[[ $base == /* ]] || fail 'Für das Datenverzeichnis einen absoluten Pfad verwenden.'
mkdir -p "$base"
work=$(mktemp -d "$base/.install.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT

compiler=go
if ! go_suitable "$compiler"; then
    compiler="$base/$package/go/bin/go"
    if [[ ! -e "$base/$package" ]]; then
        printf 'Kein passendes Go im Suchpfad gefunden. Benötigt wird Go ab %s.\n' "$minimum"
        install_go
    fi
    go_suitable "$compiler" || fail "Go ab $minimum erforderlich. Installation unter $base/$package prüfen."
fi
"$compiler" version
printf 'Prüfe Go-Module und baue ArgusWacht für %s/%s. Der erste Build kann einige Minuten dauern.\n' "$GOOS" "$GOARCH"
(
    cd "$source_dir"
    "$compiler" mod download
    "$compiler" mod verify
    "$compiler" build -mod=readonly -trimpath -buildvcs=false -o "$work/monitor" .
)
"$work/monitor" version
if [[ $update == central ]]; then
    cd "$source_dir"
    compiler_dir=$(dirname "$(command -v "$compiler")")
    PATH="$compiler_dir:$PATH" "$compiler" run -mod=readonly ./tools/clientupdates -central "$central" -program "$work/monitor"
    printf 'Zentrale neu starten mit "%s/monitor". Client-Updates anschließend unter Server freigeben.\n' "$central"
elif [[ $update == client ]]; then
    as_admin /bin/sh "$source_dir/examples/register-service.sh" --update-client "$work/monitor"
elif [[ $service == yes ]]; then
    as_admin "$work/monitor" install "$@"
else
    "$work/monitor" install "$@" -account none
fi
