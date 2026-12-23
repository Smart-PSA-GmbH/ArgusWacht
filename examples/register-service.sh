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
logs='@LOGFILES@'
[ "$(id -u)" -eq 0 ] || fail "Zum Einrichten des Dienstes sind root-Rechte erforderlich."
mode=${1:-}
if [ "$mode" = --repair ] || [ "$mode" = --update-client ]; then
    role=client
    logs=''
    cd -P /opt/smart-psa-client || fail 'Keine Standardinstallation des Linux-Clients gefunden.'
    [ "$PWD" = /opt/smart-psa-client ] || fail 'Verknüpften Installationsordner prüfen.'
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
name="smart-psa-$role"
unit="/etc/systemd/system/$name.service"
trusted_file() {
    [ -f "$1" ] && [ ! -L "$1" ] && [ "$(stat -c %u "$1")" = 0 ] &&
        [ -z "$(find "$1" -maxdepth 0 -perm /022 -print)" ]
}
if [ "$mode" = --repair ] || [ "$mode" = --update-client ]; then
    for path in monitor smart-psa.service "$unit"; do
        trusted_file "$path" || fail "Registrierte Installation prüfen ($path)."
    done
    [ -f installation.json ] && [ ! -L installation.json ] && [ -d state ] && [ ! -L state ] ||
        fail 'Clientkonfiguration oder Zustandsverzeichnis fehlt.'
    account=$(awk -F= '/^User=/{print $2}' "$unit")
    printf '%s\n' "$account" | grep -Eq '^[a-z_][a-z0-9_-]{0,30}$' || fail 'Dienstkonto prüfen.'
    case "$account" in *[!a-z0-9_-]*) fail 'Ungültiges Dienstkonto.' ;; esac
    if ! grep -Fxq 'Description=Smart PSA Systemüberwachung' "$unit" ||
        ! grep -Fxq "ExecStart=\"$PWD/monitor\" start" "$unit" ||
        ! sed "s/^User=svc_monitor$/User=$account/" smart-psa.service | cmp -s - "$unit"; then
        fail 'Abweichende Client-Unit. Bestehende Installation prüfen.'
    fi
    uid=$(id -u "$account") || fail 'Dienstkonto nicht gefunden.'
    [ "$uid" -gt 0 ] || fail 'Der Dienst darf nicht als root laufen.'
    if [ "$mode" = --update-client ]; then
        [ "$#" -eq 2 ] && [ -f "$2" ] && [ -x "$2" ] && [ ! -L "$2" ] ||
            fail 'Neu gebautes Clientprogramm fehlt.'
        new_binary=$2
    fi
else
    [ ! -e "$unit" ] && [ ! -L "$unit" ] || fail "Dienst bereits eingerichtet."
    [ "$(systemctl show -p LoadState --value "$name.service")" = not-found ] || fail "Dienst vorhanden oder systemd nicht erreichbar."
    [ -d state ] && [ ! -L state ] && [ -z "$(find state -mindepth 1 -print -quit)" ] || fail "Dienst nur vor dem ersten Start einrichten."
    for path in monitor smart-psa.service installation.json private state; do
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

    # Keep the binary, directories and unit under administrator control.
    chmod 0711 . private "$identity"
    chmod 0755 monitor
    for file in installation.json "$identity/ca.pem" "$identity/cert.pem" "$identity/key.pem" private/admin-password.txt private/model.json; do
        if [ ! -f "$file" ]; then continue; fi
        [ ! -L "$file" ] || fail "Unerwartete Verknüpfung im Installationsordner."
        chmod 0400 "$file"
        chown "$uid" "$file"
    done
    chown "$uid" state
    chmod 0700 state
    (
        set -C
        sed "s/^User=svc_monitor$/User=$account/" smart-psa.service > "$unit"
    )
    chmod 0644 "$unit"
fi

grant_log_read() {
    file=$1
    [ -f "$file" ] && [ ! -L "$file" ] && [ "$(realpath -e "$file")" = "$file" ] || return 1
    if runuser -u "$account" -- test -r "$file"; then return 0; fi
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
    setfacl -m "u:$uid:r--" "$file" && runuser -u "$account" -- test -r "$file"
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

exporter=smart-psa-docker-events.service
export_unit=/etc/systemd/system/$exporter
export_log=/var/log/smart-psa/docker.jsonl
export_state=none
prepare=no
need_acl=no
if [ "$role" = client ]; then
    if [ "$mode" = -NewAccount ]; then
        for path in $logs; do
            if [ -f "$path" ] && [ ! -L "$path" ] && ! runuser -u "$account" -- test -r "$path"; then
                need_acl=yes
                break
            fi
        done
    fi
    if [ -f setup-docker-export.sh ] && [ ! -e "$export_log" ] && [ ! -L "$export_log" ] &&
        [ -x /usr/bin/docker ] && [ -S /var/run/docker.sock ]; then
        prepare=yes
    fi
    if ! install_tools </dev/null; then
        printf '%s\n' 'Hilfspakete konnten nicht installiert werden. Paketquellen und Netzwerk prüfen.' >&2
    fi
    if [ "$prepare" = yes ]; then
        # The previous installer also ships this helper. Suppress its old
        # manual start instructions and validate what was actually installed.
        if ! trusted_file setup-docker-export.sh || ! /bin/sh ./setup-docker-export.sh "$account" >/dev/null ||
            [ ! -f "$export_log" ]; then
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
    if [ -f setup-docker-export.sh ] && [ -f "$export_log" ] && [ ! -L "$export_log" ]; then
        if trusted_file "$export_unit" && trusted_file "./$exporter" && cmp -s "./$exporter" "$export_unit"; then
            if runuser -u "$account" -- test -r "$export_log"; then
                export_state=activate
            else
                printf 'Docker-Export für %s nicht lesbar. Dateirechte prüfen.\n' "$account" >&2
                export_state=failed
            fi
        elif [ "$prepare" = yes ]; then
            export_state=failed
        else
            printf '%s\n' 'Vorhandener Docker-Export bleibt unverändert. Laufenden Export separat prüfen.'
        fi
    fi
fi

check_unit() {
    service=$1
    fragment=$(systemctl show -p FragmentPath --value "$service") || return 1
    overrides=$(systemctl show -p DropInPaths --value "$service") || return 1
    if [ "$fragment" != "/etc/systemd/system/$service" ] || [ -n "$overrides" ]; then
        printf 'Abweichende Unit oder systemd-Erweiterungen für %s prüfen.\n' "$service" >&2
        return 1
    fi
}

activate_unit() {
    check_unit "$1" || return 1
    systemctl enable --now "$1" && systemctl is-active --quiet "$1" || return 1
    printf 'Dienst %s ist aktiv und für den Systemstart eingerichtet.\n' "$service"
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
if [ "$export_state" = activate ] && ! activate_unit "$exporter"; then
    export_state=failed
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
