#!/bin/bash
# Copyright (c) 2026 Smart PSA GmbH
# SPDX-License-Identifier: MIT

# Only migrate a stock systemd installation, one role at a time.
set -euo pipefail
PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH LC_ALL=C
umask 077
fail() { printf '%s\n' "$*" >&2; exit 1; }
absent() { [[ ! -e $1 && ! -L $1 ]]; }
trusted() {
    local writable
    writable=$(find "$1" -maxdepth 0 -perm /022 -print)
    [[ ! -L $1 && $(stat -c %u -- "$1") == 0 && -z $writable ]] ||
        fail "Eigentümer oder Schreibrechte prüfen ($1)."
}
directory() {
    [[ -d $1 ]] || fail "Verzeichnis fehlt ($1)."
    trusted "$1"
}
regular() {
    [[ -f $1 && $(stat -c %h -- "$1") == 1 ]] || fail "Reguläre Datei ohne weitere Verknüpfungen erwartet ($1)."
    trusted "$1"
}
move() {
    absent "$2" || fail "Ziel existiert bereits ($2)."
    mv -Tn -- "$1" "$2"
    absent "$1" || fail "Verschieben fehlgeschlagen ($1)."
}

[[ $(id -u) == 0 && $# == 1 && ( $1 == client || $1 == server ) ]] ||
    fail 'Als Administrator über ./install.sh --migrate-arguswacht client oder server aufrufen.'
role=$1
old=smart-psa-$role
new=arguswacht-$role
src=$(cd -P -- "$(dirname -- "$0")" && pwd)
app=/opt/$old
dest=/opt/$new
units=/etc/systemd/system
logs=/var/log/smart-psa
newlogs=/var/log/arguswacht
rotate=/etc/logrotate.d/smart-psa-docker
newrotate=/etc/logrotate.d/arguswacht-docker
exporter=smart-psa-docker-events.service
watcher=smart-psa-docker-events.path

directory "${app%/*}"
# A second administrator must not race the backup or rollback.
exec 9<"${app%/*}"
flock -n 9 || fail 'Eine zweite Umstellung läuft oder flock ist nicht verfügbar.'
directory "$units"
if absent "$app" && absent "$units/$old.service" && [[ -d $dest && -f $units/$new.service ]]; then
    printf '%s ist bereits unter dem neuen Namen eingerichtet. Keine Änderungen.\n' "$new"
    exit 0
fi
directory "$app"
regular "$app/monitor"
regular "$app/smart-psa.service"
regular "$app/register-service.sh"
[[ -d $app/state && ! -L $app/state && -d $app/private && ! -L $app/private &&
    -f $app/installation.json && ! -L $app/installation.json ]] || fail 'Installation, private Schlüssel und Zustand prüfen.'
absent "$dest" || fail "Zielordner bereits vorhanden ($dest)."
for name in arguswacht.service arguswacht-docker-events.service arguswacht-docker-logrotate; do
    absent "$app/$name" || fail "Unklarer Versionsstand im Installationsordner ($name)."
done
uid=$(id -u "$old")
gid=$(id -g "$old")
[[ $uid -gt 0 && $gid -gt 0 ]] || fail 'Das Dienstkonto muss ein eigenes Systemkonto sein.'
if getent passwd "$new" >/dev/null || getent group "$new" >/dev/null; then
    fail "Konto oder Gruppe $new bereits vorhanden. Keine Zusammenführung."
fi
awk -F: -v u="$old" -v id="$uid" -v g="$gid" '
    $3 == id || $4 == g {users++}
    $1==u && $3==id && $4==g && $6=="/nonexistent" && $7 ~ /\/nologin$/ {matches++}
    END {exit !(users==1 && matches==1)}' /etc/passwd ||
    fail 'Abweichendes lokales Dienstkonto. Keine Änderungen.'
awk -F: -v u="$old" -v id="$gid" '
    $3 == id {groups++}
    $1==u && $3==id && ($4=="" || $4==u) {matches++}
    END {exit !(groups==1 && matches==1)}' /etc/group ||
    fail 'Nur das ursprüngliche lokale Dienstkonto mit eigener Gruppe kann automatisch umgestellt werden.'

before=()
after=()
running=()
enabled=()
check_unit() {
    local unit=$1 next=${1/#smart-psa/arguswacht}
    regular "$units/$unit"
    absent "$units/$next" && absent "$units/$next.d" &&
        [[ $(systemctl show -p FragmentPath --value "$unit") == "$units/$unit" &&
           -z $(systemctl show -p DropInPaths --value "$unit") &&
           $(systemctl show -p LoadState --value "$next") == not-found ]] ||
        fail "Abweichende oder doppelte systemd-Konfiguration ($unit)."
    before+=("$unit")
    after+=("$next")
    case $(systemctl show -p ActiveState --value "$unit") in
        active) running+=(yes) ;;
        inactive) running+=(no) ;;
        *) fail "Dienststatus von $unit zuerst klären. Nur aktive oder gestoppte Dienste umstellen." ;;
    esac
    case $(systemctl show -p UnitFileState --value "$unit") in
        enabled) enabled+=(yes) ;;
        disabled) enabled+=(no) ;;
        *) fail "Autostart von $unit vor der Umstellung prüfen." ;;
    esac
}
check_unit "$old.service"
sed "s/^User=svc_monitor$/User=$old/" "$app/smart-psa.service" | cmp -s - "$units/$old.service" ||
    fail 'Der installierte Dienst weicht von der Vorlage ab.'
# Compare the entire template including optional journal and USB grants.
journal=no
if grep -Fxq 'SupplementaryGroups=systemd-journal' "$app/smart-psa.service"; then journal=yes; fi
render_service() {
    while IFS= read -r line; do
        printf '%s\n' "$line"
        if [[ $line == User=svc_monitor && $journal == yes ]]; then printf '%s\n' 'SupplementaryGroups=systemd-journal'; fi
        if [[ $line == PrivateDevices=yes ]] && grep -Fxq 'BindPaths=-/dev/bus/usb' "$app/smart-psa.service"; then
            printf '%s\n' 'BindPaths=-/dev/bus/usb' 'DeviceAllow=char-usb_device rw'
            if grep -Fxq 'SupplementaryGroups=meshstick-usb' "$app/smart-psa.service"; then
                printf '%s\n' 'SupplementaryGroups=meshstick-usb'
            fi
        fi
    done < "$src/arguswacht.service"
}
render_service | sed "s@/opt/arguswacht/@$app/@g;s/^Description=ArgusWacht /Description=Smart PSA /" |
    cmp -s - "$app/smart-psa.service" || fail 'Unbekannte systemd-Vorlage. Keine Änderungen.'

# Regenerate the installer from its current source. Only carry over the
# original local source selection, never evaluate the old registration file.
selected=$(sed -n "s/^logs='\(.*\)'$/\1/p" "$app/register-service.sh")
[[ $selected != *[!a-zA-Z0-9_./' '-]* ]] || fail 'Unbekannte Lesepfade im Dienstskript.'
selected=${selected//smart-psa/arguswacht}
docker=no
if [[ $role == client && -f $app/setup-docker-export.sh ]] && ! grep -Fxq "docker='no'" "$app/register-service.sh"; then
    docker=yes
fi
has_logs=no
has_export=no
if [[ $role == client ]]; then
    for target in "$units/arguswacht-docker-events.service" "$units/arguswacht-docker-events.path" "$newrotate"; do
        absent "$target" || fail "Bestehende Docker-Konfiguration prüfen ($target)."
    done
    if ! absent "$logs"; then
        directory "${logs%/*}"
        directory "$logs"
        absent "$newlogs" || fail 'Beide Exportordner vorhanden. Keine Zusammenführung.'
        shopt -s nullglob dotglob
        for file in "$logs"/*; do
            case "${file##*/}" in
                docker.jsonl|docker.jsonl.*) regular "$file" ;;
                *) fail "Eigene Logdateien vorab gesondert umstellen ($file)." ;;
            esac
        done
        shopt -u nullglob dotglob
        has_logs=yes
    fi
    if ! absent "$units/$watcher"; then
        check_unit "$watcher"
        printf '%s\n' '[Unit]' 'Description=ArgusWacht Docker export activation' '' '[Path]' \
            "PathChanged=$app/state/docker.request" "Unit=$exporter" '' '[Install]' 'WantedBy=multi-user.target' |
            cmp -s - "$units/$watcher" || fail 'Geänderte Docker-Pfadüberwachung.'
    fi
    if ! absent "$units/$exporter"; then
        check_unit "$exporter"
        regular "$logs/docker.jsonl"
        directory "${rotate%/*}"
        regular "$rotate"
        absent "$newrotate" || fail 'Neue Docker-Logrotation bereits vorhanden.'
        grep -Fxq "$logs/docker.jsonl {" "$rotate" || fail 'Abweichender Pfad der Docker-Logrotation.'
        grep -Fq "try-restart $exporter" "$rotate" || fail 'Abweichende Docker-Logrotation.'
        sed "s@/var/log/arguswacht/@$logs/@g;s/^Description=ArgusWacht /Description=Smart PSA /" \
            "$src/../internal/console/arguswacht-docker-events.service" |
            cmp -s - "$units/$exporter" || fail 'Geänderter Docker-Exportdienst.'
        has_export=yes
    elif ! absent "$units/$watcher" || ! absent "$rotate" || ! absent "$logs/docker.jsonl"; then
        fail 'Unvollständiger oder eigenständiger Docker-Export. Bitte vor der Umstellung prüfen.'
    fi
fi

backup=$(mktemp -d "/opt/arguswacht-migration-$role.XXXXXXXX")
printf 'Sicherung unter %s. Die Überwachung wird kurz unterbrochen.\n' "$backup"
mkdir "$backup/units" "$backup/new"
for unit in "${before[@]}"; do
    cp -a -- "$units/$unit" "$backup/units/"
    sed -e 's/^Description=Smart PSA /Description=ArgusWacht /' -e 's/smart-psa-/arguswacht-/g' \
        -e 's@/var/log/smart-psa/@/var/log/arguswacht/@g' "$units/$unit" > "$backup/new/${unit/#smart-psa/arguswacht}"
done
if [[ $has_export == yes ]]; then
    cp -a -- "$rotate" "$backup/"
    sed 's@/var/log/smart-psa@/var/log/arguswacht@g;s/smart-psa-docker-events/arguswacht-docker-events/g' \
        "$rotate" > "$backup/new/arguswacht-docker"
fi
restore_units() {
    local list=("${before[@]}") i
    if [[ $1 == new ]]; then list=("${after[@]}"); fi
    systemctl daemon-reload || return 1
    for ((i=${#list[@]}-1;i>=0;i--)); do
        if [[ ${enabled[i]} == yes ]]; then systemctl enable "${list[i]}" || return 1; fi
        if [[ ${running[i]} == yes ]]; then
            systemctl start "${list[i]}" && systemctl is-active --quiet "${list[i]}" || return 1
        fi
    done
}
rollback() {
    local code=$? unit error=0
    trap - EXIT INT TERM
    set +e
    printf 'Umstellung abgebrochen. Stelle den vorherigen Stand wieder her.\n' >&2
    for unit in "${after[@]}"; do
        if [[ -f $units/$unit ]]; then
            systemctl stop "$unit" || error=1
            systemctl disable "$unit" || error=1
            mv -- "$units/$unit" "$backup/failed-$unit" || error=1
        fi
    done
    if [[ $has_export == yes ]]; then
        if [[ -f $newrotate ]]; then mv -- "$newrotate" "$backup/failed-rotation" || error=1; fi
        if absent "$rotate"; then cp -a -- "$backup/${rotate##*/}" "$rotate" || error=1; fi
    fi
    if [[ $has_logs == yes && -d $newlogs ]] && absent "$logs"; then mv -- "$newlogs" "$logs" || error=1; fi
    if [[ -d $backup/$old ]]; then
        if [[ -d $dest ]]; then mv -- "$dest" "$backup/failed-installation" || error=1; fi
        mv -- "$backup/$old" "$app" || error=1
    fi
    if getent group "$new" >/dev/null; then groupmod -n "$old" "$new" || error=1; fi
    if getent passwd "$new" >/dev/null; then usermod -l "$old" "$new" || error=1; fi
    for unit in "${before[@]}"; do
        if absent "$units/$unit"; then cp -a -- "$backup/units/$unit" "$units/" || error=1; fi
    done
    restore_units old || error=1
    if ((error)); then printf 'Rückkehr unvollständig. Sicherung prüfen (%s).\n' "$backup" >&2
    else printf 'Vorheriger Stand wiederhergestellt.\n' >&2; fi
    exit "$code"
}
trap rollback EXIT
trap 'exit 1' INT TERM
for i in "${!before[@]}"; do
    unit=${before[i]}
    systemctl stop "$unit"
    if [[ ${enabled[i]} == yes ]]; then systemctl disable "$unit"; fi
done
# The unmodified original moves into the private backup. Staging neither
# follows links in client state nor runs any binary from the installation.
staged=$backup/staged
cp -a -- "$app" "$staged"
if [[ $has_logs == yes ]]; then cp -a -- "$logs" "$backup/"; fi
render_service | sed "s@/opt/arguswacht/@$dest/@g" > "$staged/arguswacht.service"
rm -- "$staged/smart-psa.service"
sed "s|@ROLE@|$role|g;s|@JOURNAL@|$journal|g;s|@DOCKER@|$docker|g;s|@LOGFILES@|$selected|g" \
    "$src/register-service.sh" > "$staged/register-service.sh"
if [[ $role == client ]]; then
    for file in smart-psa-docker-events.service smart-psa-docker-logrotate setup-docker-export.sh; do
        if ! absent "$staged/$file"; then regular "$staged/$file"; rm -- "$staged/$file"; fi
    done
    install -m 0600 "$src/../internal/console/arguswacht-docker-events.service" "$staged/arguswacht-docker-events.service"
    install -m 0600 "$src/arguswacht-docker-logrotate" "$staged/arguswacht-docker-logrotate"
    install -m 0600 "$src/setup-docker-export.sh" "$staged/setup-docker-export.sh"
fi
usermod -l "$new" "$old"
groupmod -n "$new" "$old"
[[ $(id -u "$new") == "$uid" && $(id -g "$new") == "$gid" ]] || fail 'Kontokennung hat sich geändert.'
move "$app" "$backup/$old"
move "$staged" "$dest"
if [[ $has_logs == yes ]]; then move "$logs" "$newlogs"; fi
if [[ $has_export == yes ]]; then
    rm -- "$rotate"
    install -m 0644 "$backup/new/arguswacht-docker" "$newrotate"
fi
for i in "${!before[@]}"; do
    rm -- "$units/${before[i]}"
    install -m 0644 "$backup/new/${after[i]}" "$units/${after[i]}"
done
restore_units new
if [[ ${running[0]} == yes ]]; then
    # Check across the collector worker's startup window, before the
    # standard ten-second systemd restart can conceal an early crash.
    for ((attempt=0;attempt<8;attempt++)); do
        sleep 1
        systemctl is-active --quiet "$new.service" || fail 'ArgusWacht ist nach dem Start nicht aktiv.'
    done
fi
trap - EXIT INT TERM
printf 'Umstellung auf %s abgeschlossen. Dienstkonto und Gruppe heißen %s. Daten unter %s.\n' "$new" "$new" "$dest"
if [[ ${running[0]} == no ]]; then printf '%s bleibt gestoppt.\n' "$new.service"; fi
