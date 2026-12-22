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
case "$role" in server|client) ;; *) fail "Nur das Skript im Installationsordner verwenden." ;; esac
[ "$(id -u)" -eq 0 ] || fail "Zum Einrichten des Dienstes sind root-Rechte erforderlich."
cd -P "$(dirname "$0")"
case "$PWD" in /opt/*) ;; *) fail "Für den Systemdienst mit -out unter /opt installieren." ;; esac
parent=$PWD
while [ "$parent" != / ]; do
    [ "$(stat -c %u "$parent")" = 0 ] && [ -z "$(find "$parent" -maxdepth 0 -perm /022 -print)" ] ||
        fail "Installationspfad muss root gehören und vor fremden Änderungen geschützt sein."
    parent=$(dirname "$parent")
done
name="smart-psa-$role"
unit="/etc/systemd/system/$name.service"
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
mode=${1:-}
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
if [ "$role" = client ]; then
    if [ -f setup-docker-export.sh ] && [ ! -e /var/log/smart-psa/docker.jsonl ] && [ -x /usr/bin/docker ] && [ -S /var/run/docker.sock ]; then
        /bin/sh ./setup-docker-export.sh "$account" || printf '%s\n' 'Docker-Export separat prüfen und einrichten.' >&2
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
fi
printf 'Dienst %s unter %s eingerichtet. Zum Starten ausführen\n' "$name" "$account"
printf 'sudo systemctl daemon-reload && sudo systemctl enable --now %s.service\n' "$name"
