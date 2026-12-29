#!/bin/bash
# Copyright (c) 2026 Smart PSA GmbH
# SPDX-License-Identifier: MIT

# Configure the service sandbox locally. No commands or paths from the
# service account, its state directory or the web interface are used.
set -euo pipefail
PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH LC_ALL=C
umask 077
fail() { printf '%s\n' "$*" >&2; exit 1; }
absent() { [[ ! -e $1 && ! -L $1 ]]; }
trusted() {
    local mode
    [[ ! -L $1 ]] || fail "Symbolischer Link unerlaubt ($1)."
    mode=$(stat -c '%u:%a' -- "$1")
    [[ $mode == 0:* && $mode != *[2367]? && $mode != *[2367] ]] ||
        fail "Eigentümer oder Schreibrechte prüfen ($1)."
}
regular() { [[ -f $1 ]] || fail "Datei fehlt ($1)."; trusted "$1"; }
directory() { [[ -d $1 ]] || fail "Verzeichnis fehlt ($1)."; trusted "$1"; }

[[ $(id -u) == 0 && $# == 1 && ( $1 == --prepare || $1 == --enable-meshstick ) ]] ||
    fail 'Bitte ./install.sh --enable-meshstick auf der Linux-Zentrale verwenden.'
src=$(CDPATH='' cd -P -- "$(dirname -- "$0")" && pwd)
cd /
rule=$src/70-arguswacht-meshstick.rules
# Apply after the Raspberry Pi OS plugdev rule, only to the matching bridge.
target=/etc/udev/rules.d/99-zz-arguswacht-meshstick.rules
units=/etc/systemd/system
[[ -s $rule && ! -L $rule ]] || fail 'USB-Regel fehlt. Vollständiges Quellverzeichnis verwenden.'
# Keep a single checked snapshot even when installing from a writable checkout.
contents=$(<"$rule")
[[ $(sed '/^#/d; /^$/d' <<<"$contents") == 'SUBSYSTEM=="usb", ENV{DEVTYPE}=="usb_device", ATTR{idVendor}=="1a86", ATTR{idProduct}=="5512", GROUP="meshstick-usb", MODE="0660"' ]] ||
    fail 'Die USB-Regel weicht von der vorgesehenen Gerätefreigabe ab.'
for path in /etc /etc/udev /etc/udev/rules.d; do directory "$path"; done
command -v udevadm >/dev/null || fail 'Für die automatische USB-Freigabe wird udev benötigt.'
exec 9<"${target%/*}"
flock -n 9 || fail 'Eine weitere USB-Einrichtung läuft oder flock fehlt.'
if ! absent "$target"; then
    regular "$target"
    [[ $(<"$target") == "$contents" ]] || fail "Eigene USB-Regel prüfen ($target)."
fi

if [[ $1 == --enable-meshstick ]]; then
    for path in /opt /etc/systemd "$units"; do directory "$path"; done
    exec 8</opt
    flock -n 8 || fail 'Eine weitere Änderung der Installation läuft.'
    prefix=arguswacht
    label=ArgusWacht
    if ! absent "$units/smart-psa-server.service"; then
        absent "$units/arguswacht-server.service" || fail 'Zwei Zentralendienste vorhanden. Installation prüfen.'
        prefix=smart-psa
        label='Smart PSA'
    fi
    name=$prefix-server.service
    app=/opt/$prefix-server
    unit=$units/$name
    template=$app/$prefix.service
    directory "$app"
    for path in "$unit" "$template" "$app/monitor"; do regular "$path"; done
    overrides=$(systemctl show -p DropInPaths --value "$name")
    [[ -z $overrides && $(systemctl show -p FragmentPath --value "$name") == "$unit" ]] ||
        fail 'Abweichende systemd-Konfiguration der Zentrale prüfen.'
    account=$(sed -n 's/^User=//p' "$unit")
    [[ $account =~ ^[a-z_][a-z0-9_-]{0,30}$ && $(id -u "$account") -gt 0 ]] ||
        fail 'Dienstkonto prüfen.'
    sed "s/^User=svc_monitor$/User=$account/" "$template" | cmp -s - "$unit" ||
        fail 'Der installierte Dienst weicht von der Vorlage ab.'
    # Accept both the original sandbox and the old opt-in USB configuration.
    strip='/^BindPaths=-\/dev\/bus\/usb$/d; /^DeviceAllow=char-usb_device rw$/d; /^SupplementaryGroups=meshstick-usb$/d'
    sed "$strip" "$template" | cmp -s - <(sed "s@/opt/arguswacht/@$app/@g;s/^Description=ArgusWacht /Description=$label /" "$src/arguswacht.service") ||
        fail 'Keine bekannte ArgusWacht-Standardinstallation. Dienstvorlage prüfen.'
    state=$(systemctl show -p ActiveState --value "$name")
    [[ $state == active || $state == inactive ]] || fail "Dienststatus von $name zuerst klären."
else
    regular "$rule"
fi

has_libusb() { ldconfig -p | grep -F 'libusb-1.0.so.0 ' >/dev/null; }
refresh=no
if ! has_libusb; then
    refresh=yes
    printf '%s\n' 'Installiere die USB-Laufzeitbibliothek für den Funkempfang.'
    (
        umask 022
        if command -v apt-get >/dev/null; then
            export DEBIAN_FRONTEND=noninteractive
            apt-get update
            apt-get install -y --no-install-recommends --no-remove libusb-1.0-0
        elif command -v dnf >/dev/null; then
            dnf install -y libusb1
        else
            fail 'Bitte libusb 1.0 installieren.'
        fi
    )
    has_libusb || fail 'libusb 1.0 wurde nicht gefunden.'
fi
if ! getent group meshstick-usb >/dev/null; then
    groupadd --system meshstick-usb
    refresh=yes
fi
group=$(getent group meshstick-usb)
[[ $group =~ ^meshstick-usb:[^:]*:[1-9][0-9]*: ]] || fail 'Gruppe meshstick-usb prüfen.'
if absent "$target"; then
    (set -C; umask 022; printf '%s\n' "$contents" > "$target")
fi
udevadm control --reload-rules
udevadm trigger --action=change --subsystem-match=usb --attr-match=idVendor=1a86 --attr-match=idProduct=5512 --settle
printf '%s\n' 'USB-Regel für den Funkempfänger (1a86:5512) aktiv.'
if [[ $1 == --prepare ]]; then exit 0; fi

# Preserve both files for the normal update and migration checks. Drop-ins
# would make these installations indistinguishable from customized services.
render() {
    sed "$strip" "$template" | awk '{print} /^PrivateDevices=yes$/ {
        print "BindPaths=-/dev/bus/usb"
        print "DeviceAllow=char-usb_device rw"
        print "SupplementaryGroups=meshstick-usb"
    }'
}
if render | cmp -s - "$template"; then
    if [[ $state == active ]]; then
        # A previously missing library or optional bind mount is not
        # picked up by an already running process.
        if [[ -d /dev/bus/usb ]]; then
            pid=$(systemctl show -p MainPID --value "$name")
            [[ $pid =~ ^[1-9][0-9]*$ ]] || fail 'Hauptprozess der Zentrale prüfen.'
            if [[ ! -d /proc/$pid/root/dev/bus/usb ]]; then refresh=yes; fi
        fi
        if [[ $refresh == yes ]]; then
            printf 'Starte %s einmal neu, um die USB-Freigabe zu übernehmen.\n' "$name"
            systemctl restart "$name"
            systemctl is-active --quiet "$name"
            exit 0
        fi
    fi
    printf '%s ist bereits für USB-Funkempfang eingerichtet.\n' "$name"
    exit 0
fi
backup=$(mktemp -d "$app/.previous-usb.XXXXXXXX")
printf 'Sicherung unter %s\n' "$backup"
cp -p -- "$template" "$unit" "$backup/"
render > "$backup/template.new"
next=$(mktemp "$units/.arguswacht-usb.XXXXXXXX")
sed "s/^User=svc_monitor$/User=$account/" "$backup/template.new" > "$next"
chmod 0644 "$next"
rollback() {
    trap - EXIT INT TERM
    printf 'USB-Einrichtung fehlgeschlagen. Stelle Dienstdateien aus %s wieder her.\n' "$backup" >&2
    cp -p -- "$backup/${template##*/}" "$template"
    cp -p -- "$backup/$name" "$unit"
    systemctl daemon-reload
    if [[ $state == active ]]; then systemctl restart "$name"; fi
    exit 1
}
trap rollback EXIT
trap 'exit 1' INT TERM
mv -f -- "$backup/template.new" "$template"
mv -f -- "$next" "$unit"
systemctl daemon-reload
if [[ $state == active ]]; then
    printf 'Starte %s einmal neu.\n' "$name"
    systemctl restart "$name"
    systemctl is-active --quiet "$name"
fi
trap - EXIT INT TERM
printf 'USB-Funkempfang für %s eingerichtet.\n' "$name"
