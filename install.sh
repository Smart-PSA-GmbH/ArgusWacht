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

service=yes
case ${1:-} in
    -h|--help)
        cat <<'HELP'
./install.sh [--no-service] [Optionen für monitor install]
  Ohne Optionen richtet der Assistent eine Zentrale oder einen Client ein.
  -pair ADRESSE    Client mit der Kopplungsadresse aus der Zentrale einrichten
                   und die angezeigte Nummer dort vergleichen und bestätigen.
  -sources native  Für Linux-Clients nur Systemanmeldungen und Diensteliste wählen.
  --no-service     Im Benutzerkonto ohne Dienst und ohne sudo installieren.
  Bei Vorgabe von -role für einen Dienst auch -account new oder -account existing angeben.
HELP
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
if [[ $service == yes ]]; then
    as_admin "$work/monitor" install "$@"
else
    "$work/monitor" install "$@" -account none
fi
