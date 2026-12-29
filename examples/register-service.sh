#!/bin/sh
# Copyright (c) 2026 Smart PSA GmbH
# SPDX-License-Identifier: MIT

set -eu
PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH
umask 077
fail() { printf '%s\n' "$1" >&2; exit 1; }

# The installer substitutes constants from the validated role and source list.
role='@ROLE@'
journal='@JOURNAL@'
docker='@DOCKER@'
logs='@LOGFILES@'
[ "$(id -u)" -eq 0 ] || fail "Zum Einrichten des Dienstes sind root-Rechte erforderlich."
mode=${1:-}
prefix=arguswacht
description='ArgusWacht Systemüberwachung'
if [ "$mode" = --enable-docker ]; then
    [ "$#" = 1 ] || fail '--enable-docker allein aufrufen.'
    source_dir=$(CDPATH='' cd -P "$(dirname "$0")" && pwd)
fi
if [ "$mode" = --repair ] || [ "$mode" = --update-client ] || [ "$mode" = --enable-docker ]; then
    role=client
    logs=''
    # Keep an existing client's identity, account and service name in place.
    legacy=/etc/systemd/system/smart-psa-client.service
    if [ -e "$legacy" ] || [ -L "$legacy" ]; then
        [ ! -e /etc/systemd/system/arguswacht-client.service ] && [ ! -L /etc/systemd/system/arguswacht-client.service ] ||
            fail 'Zwei Clientdienste vorhanden. Bitte die Installationen manuell prüfen.'
        prefix=smart-psa
        description='Smart PSA Systemüberwachung'
    fi
    dir="/opt/$prefix-client"
    cd -P "$dir" || fail 'Keine Standardinstallation des Linux-Clients gefunden.'
    [ "$PWD" = "$dir" ] || fail 'Verknüpften Installationsordner prüfen.'
else
    case "$role" in server|client) ;; *) fail "Nur das Skript im Installationsordner verwenden." ;; esac
    cd -P "$(dirname "$0")"
fi
case "$PWD" in /opt/*) ;; *) fail "Für den Systemdienst mit -out unter /opt installieren." ;; esac
parent=$PWD
while [ "$parent" != / ]; do
    [ "$(stat -c %u "$parent")" = 0 ] && [ -z "$(find "$parent" -maxdepth 0 -perm /022 -print)" ] ||
        fail "Installationspfad muss root gehören und vor fremden Änderungen geschützt sein."
    parent=$(dirname "$parent")
done
name="$prefix-$role"
unit="/etc/systemd/system/$name.service"
template="$prefix.service"
trusted_file() {
    [ -f "$1" ] && [ ! -L "$1" ] && [ "$(stat -c %u "$1")" = 0 ] &&
        [ -z "$(find "$1" -maxdepth 0 -perm /022 -print)" ]
}
check_unit() {
    service=$1
    fragment=$(systemctl show -p FragmentPath --value "$service") || return 1
    overrides=$(systemctl show -p DropInPaths --value "$service") || return 1
    if [ "$fragment" != "/etc/systemd/system/$service" ] || [ -n "$overrides" ]; then
        printf 'Abweichende Unit oder systemd-Erweiterungen für %s prüfen.\n' "$service" >&2
        return 1
    fi
}
if [ "$mode" = --repair ] || [ "$mode" = --update-client ] || [ "$mode" = --enable-docker ]; then
    for path in monitor "$template" "$unit"; do
        trusted_file "$path" || fail "Registrierte Installation prüfen ($path)."
    done
    [ -f installation.json ] && [ ! -L installation.json ] && [ -d state ] && [ ! -L state ] ||
        fail 'Clientkonfiguration oder Zustandsverzeichnis fehlt.'
    account=$(awk -F= '/^User=/{print $2}' "$unit")
    printf '%s\n' "$account" | grep -Eq '^[a-z_][a-z0-9_-]{0,30}$' || fail 'Dienstkonto prüfen.'
    case "$account" in *[!a-z0-9_-]*) fail 'Ungültiges Dienstkonto.' ;; esac
    if ! grep -Fxq "Description=$description" "$unit" ||
        ! grep -Fxq "ExecStart=\"$PWD/monitor\" start" "$unit" ||
        ! sed "s/^User=svc_monitor$/User=$account/" "$template" | cmp -s - "$unit"; then
        fail 'Abweichende Client-Unit. Bestehende Installation prüfen.'
    fi
    uid=$(id -u "$account") || fail 'Dienstkonto nicht gefunden.'
    [ "$uid" -gt 0 ] || fail 'Der Dienst darf nicht als root laufen.'
    check_unit "$name.service" || fail 'Registrierte Client-Unit prüfen.'
    # Older installers only shipped the helper for a selected Docker source.
    docker=no
    if trusted_file setup-docker-export.sh && trusted_file register-service.sh &&
        ! grep -Fxq "docker='no'" register-service.sh; then
        docker=yes
    fi
    if [ "$mode" = --update-client ]; then
        [ "$#" -eq 2 ] && [ -f "$2" ] && [ -x "$2" ] && [ ! -L "$2" ] ||
            fail 'Neu gebautes Clientprogramm fehlt.'
        new_binary=$2
    fi
else
    [ ! -e "$unit" ] && [ ! -L "$unit" ] || fail "Dienst bereits eingerichtet."
    [ "$(systemctl show -p LoadState --value "$name.service")" = not-found ] || fail "Dienst vorhanden oder systemd nicht erreichbar."
    legacy="/etc/systemd/system/smart-psa-$role.service"
    [ ! -e "$legacy" ] && [ ! -L "$legacy" ] &&
        [ "$(systemctl show -p LoadState --value "smart-psa-$role.service")" = not-found ] ||
        fail "Früheren Dienst smart-psa-$role.service oder systemd prüfen. Die bestehende Installation bleibt unverändert."
    if [ "$role" = server ]; then
        # A fresh server has just the private account database. Never hand
        # over a running installation, a link or any extra state files.
        bad=$(find state ! \( \
            \( -type d -perm 0700 \( -path state -o -path state/users \) \) -o \
            \( -type f -perm 0600 -links 1 -path state/users/users.sqlite \) \
            \) -print -quit)
        [ -z "$bad" ] && [ -s state/users/users.sqlite ] &&
            [ "$(stat -c %u state/users)" = 0 ] && [ "$(stat -c %u state/users/users.sqlite)" = 0 ] ||
            fail "Zentrale nur vor dem ersten Start mit frischer Benutzerdatenbank einrichten."
    else
        [ -d state ] && [ ! -L state ] && [ -z "$(find state -mindepth 1 -print -quit)" ] || fail "Dienst nur vor dem ersten Start einrichten."
    fi
    for path in monitor "$template" installation.json private state; do
        [ ! -L "$path" ] && [ "$(stat -c %u "$path")" = 0 ] || fail "Frische Installation als root erforderlich."
    done
    identity=private/identity
    if [ "$role" = server ]; then identity=private/server; fi
    [ -d "$identity" ] && [ ! -L "$identity" ] || fail "Zertifikatordner fehlt."
    if [ "$journal" = yes ]; then
        getent group systemd-journal >/dev/null || fail "Die Gruppe systemd-journal fehlt."
        printf '%s\n' "Der Client erhält als Dienst Lesezugriff auf das Systemjournal."
    fi
    case "$mode" in
        -NewAccount)
            account=$name
            if id "$account" >/dev/null 2>&1 || getent group "$account" >/dev/null; then
                fail "Konto oder Gruppe bereits vorhanden. Vorhandenes Konto gezielt auswählen."
            fi
            shell=$(command -v nologin) || fail "nologin fehlt."
            useradd --system --user-group --no-create-home --home-dir /nonexistent --shell "$shell" "$account"
            ;;
        -ExistingAccount)
            printf 'Vorhandenes Linux-Dienstkonto > '
            IFS= read -r account
            printf '%s\n' "$account" | grep -Eq '^[a-z_][a-z0-9_-]{0,30}$' || fail "Ungültiger Kontoname."
            ;;
        *) fail "Mit -NewAccount oder -ExistingAccount aufrufen." ;;
    esac
    uid=$(id -u "$account") || fail "Dienstkonto nicht gefunden."
    [ "$uid" -gt 0 ] || fail "Der Dienst darf nicht als root laufen."

    # Optional receiver failures must not prevent the core service from starting.
    if grep -Fxq 'SupplementaryGroups=meshstick-usb' "$template"; then
        if ! trusted_file setup-meshstick.sh || ! /bin/bash ./setup-meshstick.sh --prepare </dev/null; then
            fallback=$(sed '/^BindPaths=-\/dev\/bus\/usb$/d; /^DeviceAllow=char-usb_device rw$/d; /^SupplementaryGroups=meshstick-usb$/d' "$template")
            printf '%s\n' "$fallback" > "$template"
            printf '%s\n' 'USB-Funkempfang nicht eingerichtet. Der Dienst startet ohne USB-Freigabe.' >&2
            if [ "$role" = server ]; then
                printf '%s\n' 'Nach Behebung des Fehlers ./install.sh --enable-meshstick aufrufen.' >&2
            fi
        fi
    fi

    # Keep the binary, directories and unit under administrator control.
    chmod 0711 . private "$identity"
    chmod 0755 monitor
    for file in installation.json "$identity/ca.pem" "$identity/cert.pem" "$identity/key.pem" private/admin-password.txt private/web-ip.txt private/model.json; do
        if [ ! -f "$file" ]; then continue; fi
        [ ! -L "$file" ] || fail "Unerwartete Verknüpfung im Installationsordner."
        chmod 0400 "$file"
        chown "$uid" "$file"
    done
    if [ "$role" = server ]; then
        chown "$uid" state/users/users.sqlite state/users
    fi
    chown "$uid" state
    chmod 0700 state
    (
        set -C
        sed "s/^User=svc_monitor$/User=$account/" "$template" > "$unit"
    )
    chmod 0644 "$unit"
fi

# Use the shell's access check with supplementary groups and POSIX ACLs.
# shellcheck disable=SC2016
reader_can_read() {
    runuser -u "$account" -- /bin/sh -c '[ -r "$1" ]' sh "$1"
}

grant_log_read() {
    file=$1
    [ -f "$file" ] && [ ! -L "$file" ] && [ "$(realpath -e "$file")" = "$file" ] || return 1
    if reader_can_read "$file"; then return 0; fi
    [ "$mode" = -NewAccount ] || return 1
    # Keep custom ACLs intact and only touch regular, single-link logs under
    # administrator-controlled directories. Rotation may create a new file.
    parent=$(dirname "$file")
    while [ "$parent" != / ]; do
        [ "$(stat -c %u "$parent")" = 0 ] && [ -z "$(find "$parent" -maxdepth 0 -perm /022 -print)" ] || return 1
        parent=$(dirname "$parent")
    done
    command -v setfacl >/dev/null && command -v getfacl >/dev/null || return 1
    [ "$(stat -c %h "$file")" = 1 ] || return 1
    existing=$(getfacl -csp "$file") || return 1
    [ -z "$existing" ] || return 1
    setfacl -m "u:$uid:r--" "$file" && reader_can_read "$file"
}

# Install only missing utilities. Never install brokers, Docker Engine or
# unrelated packages when a potential source is absent on this host.
install_tools() (
    set --
    if [ "$prepare" = yes ] || [ "$need_acl" = yes ]; then
        if [ ! -x /usr/bin/setfacl ] || [ ! -x /usr/bin/getfacl ]; then set -- "$@" acl; fi
    fi
    if [ "$prepare" = yes ]; then
        command -v logrotate >/dev/null || set -- "$@" logrotate
        [ -x /usr/bin/setpriv ] || set -- "$@" util-linux
    fi
    [ "$#" -gt 0 ] || exit 0
    printf 'Installiere fehlende Hilfspakete · %s\n' "$*"
    cd / || exit 1
    umask 022
    if command -v apt-get >/dev/null; then
        export DEBIAN_FRONTEND=noninteractive
        apt-get update && apt-get install -y --no-install-recommends --no-remove "$@"
    elif command -v dnf >/dev/null; then
        dnf install -y "$@"
    else
        fail "Keine unterstützte Paketverwaltung gefunden. Benötigte Pakete: $*"
    fi
)

exporter=$prefix-docker-events.service
watcher=$prefix-docker-events.path
watch_unit=/etc/systemd/system/$watcher
export_unit=/etc/systemd/system/$exporter
export_log=/var/log/$prefix/docker.jsonl
export_state=none
prepare=no
need_acl=no
templates=.
if [ "$mode" = --enable-docker ]; then
    trusted_file /usr/bin/docker && [ -x /usr/bin/docker ] && [ -S /var/run/docker.sock ] &&
        [ ! -L /var/run/docker.sock ] && [ "$(stat -c %u /var/run/docker.sock)" = 0 ] ||
        fail 'Lokale Docker Engine und /usr/bin/docker prüfen. Der Client bleibt unverändert.'
    # Stage only fixed templates from the explicitly invoked checkout. Never
    # execute scripts supplied via the client-writable state directory.
    templates=$(mktemp -d "$PWD/.docker-templates.XXXXXXXX")
    trap 'rm -rf -- "$templates"' EXIT
    for src in "$source_dir/setup-docker-export.sh" "$source_dir/arguswacht-docker-logrotate" \
        "$source_dir/../internal/console/arguswacht-docker-events.service"; do
        [ -f "$src" ] && [ ! -L "$src" ] && [ -s "$src" ] || fail 'Vollständiges ArgusWacht-Quellverzeichnis verwenden.'
    done
    sed -n p "$source_dir/setup-docker-export.sh" >"$templates/setup-docker-export.sh"
    sed "s/arguswacht-docker-events.service/$exporter/g;s@/arguswacht/docker.jsonl@/$prefix/docker.jsonl@g" "$source_dir/arguswacht-docker-logrotate" >"$templates/$prefix-docker-logrotate"
    label=ArgusWacht
    if [ "$prefix" = smart-psa ]; then label='Smart PSA'; fi
    sed "s/Description=ArgusWacht Docker/Description=$label Docker/;s@/arguswacht/docker.jsonl@/$prefix/docker.jsonl@g" \
        "$source_dir/../internal/console/arguswacht-docker-events.service" >"$templates/$exporter"
fi

prepare_export() (
    cd "$templates" || exit 1
    trusted_file setup-docker-export.sh || exit 1
    if [ "$mode" = --enable-docker ]; then
        /bin/sh ./setup-docker-export.sh "$account" "$prefix"
    else
        /bin/sh ./setup-docker-export.sh "$account"
    fi
)

# The request is a trigger only. No privileged command reads its contents.
render_watcher() {
    printf '%s\n' '[Unit]' 'Description=ArgusWacht Docker export activation' '' \
        '[Path]' "PathChanged=$PWD/state/docker.request" "Unit=$exporter" '' \
        '[Install]' 'WantedBy=multi-user.target'
}

valid_marker() {
    trusted_file docker-provision && [ "$(stat -c %u:%a:%h docker-provision)" = 0:644:1 ] &&
        printf '1\n' | cmp -s - docker-provision
}

prepare_watcher() {
    [ "$(stat -c %u:%a state)" = "$uid:700" ] || return 1
    [ ! -L state/docker.request ] && { [ ! -e state/docker.request ] || [ -f state/docker.request ]; } || return 1
    [ ! -L docker-provision ] && { [ ! -e docker-provision ] || valid_marker; } || return 1
    if [ -e "$watch_unit" ] || [ -L "$watch_unit" ]; then
        trusted_file "$watch_unit" && render_watcher | cmp -s - "$watch_unit"
    else
        [ "$(systemctl show -p LoadState --value "$watcher")" = not-found ] &&
            [ ! -e "$watch_unit.d" ] && [ ! -L "$watch_unit.d" ] &&
            (set -C; render_watcher > "$watch_unit") && chmod 0644 "$watch_unit"
    fi
}

mark_provisioned() {
    if [ ! -e docker-provision ]; then
        (set -C; printf '1\n' > docker-provision) && chmod 0644 docker-provision || return 1
    fi
    valid_marker
}

if [ "$role" = client ]; then
    resolved=''
    for path in $logs; do
        case "$path" in
            /var/log/arguswacht/*.jsonl)
                previous=/var/log/smart-psa/${path##*/}
                if [ ! -e "$path" ] && [ ! -L "$path" ] && [ -f "$previous" ]; then path=$previous; fi ;;
        esac
        resolved="$resolved $path"
    done
    logs=$resolved
    if [ "$mode" = -NewAccount ]; then
        for path in $logs; do
            if [ -f "$path" ] && [ ! -L "$path" ] && ! reader_can_read "$path"; then
                need_acl=yes
                break
            fi
        done
    fi
    if [ -f "$templates/setup-docker-export.sh" ] && [ ! -e "$export_log" ] && [ ! -L "$export_log" ] &&
        [ -x /usr/bin/docker ] && [ -S /var/run/docker.sock ]; then
        prepare=yes
    fi
    if ! install_tools </dev/null; then
        printf '%s\n' 'Hilfspakete konnten nicht installiert werden. Paketquellen und Netzwerk prüfen.' >&2
    fi
    if [ "$prepare" = yes ]; then
        # The previous installer also ships this helper. Suppress its old
        # manual start instructions and validate what was actually installed.
        if ! prepare_export >/dev/null || [ ! -f "$export_log" ]; then
            export_state=failed
        fi
    fi
    for path in $logs; do
        if [ ! -e "$path" ]; then
            printf 'Kein lokales Protokoll vorhanden · %s\n' "$path"
        elif grant_log_read "$path"; then
            printf 'Lesbar für %s · %s\n' "$account" "$path"
        else
            printf 'Leserechte für %s manuell prüfen · %s\n' "$account" "$path" >&2
        fi
    done
    # shellcheck disable=SC2016
    if [ -f "$templates/setup-docker-export.sh" ] && trusted_file "$export_log"; then
        if trusted_file "$export_unit" && trusted_file "$templates/$exporter" && cmp -s "$templates/$exporter" "$export_unit"; then
            if [ "$(realpath -e "$export_log")" = "$export_log" ] && [ "$(stat -c %u:%h "$export_log")" = 0:1 ] &&
                runuser -u "$account" -- /bin/sh -c ': < "$1"' sh "$export_log" &&
                runuser -u "$account" -- /bin/sh -c '[ -S "$1" ] && [ ! -w "$1" ]' sh /var/run/docker.sock && prepare_watcher; then
                export_state=activate
            else
                printf 'Docker-Export für %s, Dateirechte und Pfadüberwachung prüfen.\n' "$account" >&2
                export_state=failed
            fi
        elif [ "$prepare" = yes ]; then
            export_state=failed
        else
            printf '%s\n' 'Vorhandener Docker-Export bleibt unverändert. Laufenden Export separat prüfen.'
        fi
    fi
fi

activate_unit() {
    check_unit "$1" || return 1
    systemctl enable --now "$1" && systemctl is-active --quiet "$1" || return 1
    # The installer probes the web listener before reporting server readiness.
    if [ "$role" = client ]; then
        printf 'Dienst %s ist aktiv und für den Systemstart eingerichtet.\n' "$service"
    fi
}

update_client() {
    check_unit "$name.service" || fail 'Registrierte Client-Unit prüfen.'
    backup=$(mktemp -d ./.previous.XXXXXXXX)
    printf 'Bisheriges Clientprogramm wird unter %s/%s gesichert.\n' "$PWD" "${backup#./}"
    ln monitor "$backup/monitor"
    install -o root -g root -m 0755 -- "$new_binary" "$backup/new"
    systemctl enable "$name.service"
    mv -T -- "$backup/new" monitor
    if systemctl restart "$name.service" && systemctl is-active --quiet "$name.service"; then
        printf 'Client aktualisiert. %s.service ist aktiv.\n' "$name"
        return
    fi
    mv -T -- "$backup/monitor" monitor
    if ! systemctl restart "$name.service" || ! systemctl is-active --quiet "$name.service"; then
        fail 'Bisheriges Programm wiederhergestellt. Clientdienst prüfen.'
    fi
    fail 'Aktualisierung fehlgeschlagen. Der vorherige Client läuft wieder.'
}

systemctl daemon-reload || fail 'systemd konnte die Dienstdateien nicht neu laden.'
if [ "$export_state" = activate ]; then
    if ! check_unit "$exporter" || ! activate_unit "$watcher" || ! mark_provisioned; then
        export_state=failed
    elif [ "$docker" = yes ]; then
        if ! activate_unit "$exporter"; then export_state=failed; fi
    else
        printf '%s\n' 'Docker-Export für die Freigabe in der Zentrale vorbereitet. Das Dienstkonto erhält keine Docker-Rechte.'
    fi
fi
if [ "$mode" = --enable-docker ]; then
    [ "$export_state" = activate ] || fail 'Docker-Export nicht vorbereitet. Dienstdateien und Zugriffsrechte prüfen.'
    exit 0
fi
if [ "$mode" = --update-client ]; then
    update_client
else
    activate_unit "$name.service" ||
        fail "Dienststart fehlgeschlagen. Prüfen mit sudo systemctl status $name.service --no-pager"
fi
if [ "$export_state" = failed ]; then
    printf '%s\n' 'Client läuft. Docker-Export unvollständig. Ursache prüfen und ./install.sh --repair erneut aufrufen.' >&2
    exit 3
fi
