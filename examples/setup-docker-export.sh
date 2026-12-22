#!/bin/sh
# Copyright (c) 2026 Smart PSA GmbH
# SPDX-License-Identifier: MIT

set -eu
umask 077
export PATH=/usr/bin:/usr/sbin:/bin:/sbin LC_ALL=C

fail() { printf '%s\n' "$*" >&2; exit 1; }
skip() { printf '%s\n' "$*"; exit 0; }
absent() { [ ! -L "$1" ] && [ ! -e "$1" ]; }
trusted() {
    [ ! -L "$1" ] || fail "Symbolischer Link unerlaubt ($1)."
    case "$(stat -c '%u:%a' -- "$1")" in
        0:*[2367]?|0:*[2367]) fail "Gruppen- oder Fremdschreibrechte prüfen ($1)." ;;
        0:*) ;;
        *) fail "Nur Pfade im Eigentum von root verwenden ($1)." ;;
    esac
}
directory() { trusted "$1"; [ -d "$1" ] || fail "Verzeichnis fehlt ($1)."; }
as_reader() { /usr/bin/setpriv --reuid="$uid" --regid="$gid" --init-groups --no-new-privs /usr/bin/test "$@"; }

[ "$(id -u)" = 0 ] || fail 'Die Vorbereitung des Docker-Exports benötigt root.'
[ "$#" = 1 ] || fail 'Dienstkonto als einziges Argument angeben.'
account=$1
case "$account" in ''|[!a-z_]*|*[!a-z0-9_.-]*) fail 'Ungültiges Dienstkonto.' ;; esac

logs=/var/log/smart-psa
file=$logs/docker.jsonl
unit=smart-psa-docker-events.service
target=/etc/systemd/system/$unit
rotation=/etc/logrotate.d/smart-psa-docker
for dir in / /usr /usr/bin; do directory "$dir"; done
absent /usr/bin/docker && skip 'Docker-CLI fehlt unter /usr/bin/docker. Kein Export eingerichtet.'
for dir in /var /var/log; do directory "$dir"; done
if ! absent "$logs"; then
    directory "$logs"
    [ ! -L "$file" ] || fail "Der Exportpfad ist ein symbolischer Link ($file)."
    if [ -e "$file" ]; then
        [ -f "$file" ] || fail "Keine reguläre Exportdatei ($file)."
        skip "Docker-Export bereits vorhanden ($file). Inhalt, Rechte und Dienste bleiben unverändert."
    fi
fi
trusted /usr/bin/docker
[ -f /usr/bin/docker ] && [ -x /usr/bin/docker ] || fail 'Docker-CLI prüfen.'
# On merged systems /var/run is the standard alias for /run. Check the
# canonical directory explicitly, without traversing any alternate link.
run=/var/run
if [ -L "$run" ]; then
    case "$(readlink "$run")" in /run|../run) run=/run ;; *) fail 'Unerwartetes Linkziel für /var/run.' ;; esac
fi
absent "$run" && skip 'Kein Laufzeitverzeichnis für Docker gefunden. Kein Export eingerichtet.'
directory "$run"
socket=$run/docker.sock
[ ! -L "$socket" ] || fail 'Docker-Socket darf kein symbolischer Link sein.'
[ -S "$socket" ] || skip 'Lokaler Docker-Socket fehlt. Nach dem Start der Docker Engine den Export erneut vorbereiten.'
[ "$(stat -c %u "$socket")" = 0 ] || fail 'Nur den lokalen Docker-Socket von root verwenden.'

[ -x /usr/bin/setfacl ] && [ -x /usr/bin/getfacl ] ||
    fail "Paket acl installieren und im Installationsordner /bin/sh ./setup-docker-export.sh $account erneut aufrufen."
[ -x /usr/bin/setpriv ] && [ -x /usr/bin/test ] || fail 'setpriv aus util-linux und GNU coreutils installieren.'
command -v logrotate >/dev/null || fail 'Vor der Einrichtung logrotate installieren.'
[ -x /usr/bin/systemctl ] || fail 'Dieser Export benötigt systemd.'
uid=$(id -u "$account") || fail 'Dienstkonto fehlt.'
gid=$(id -g "$account") || fail 'Primäre Gruppe fehlt.'
[ "$uid" -gt 0 ] && [ "$gid" -gt 0 ] || fail 'Ein Dienstkonto ohne root-Rechte verwenden.'
as_reader -x /var/log || fail 'Das Dienstkonto muss /var/log betreten können.'
if as_reader -w "$socket"; then fail 'Das gewählte Konto kann bereits auf Docker zugreifen. Ein separates Lesekonto verwenden.'; fi

directory .
for src in "./$unit" ./smart-psa-docker-logrotate; do
    trusted "$src"
    [ -f "$src" ] && [ -s "$src" ] && [ "$(stat -c %h "$src")" = 1 ] || fail "Vorlage prüfen ($src)."
done
for dir in /etc /etc/systemd /etc/systemd/system /etc/logrotate.d; do directory "$dir"; done
for path in "$target" "$target.d" "$rotation" "$rotation-logrotate" "$file".*; do
    absent "$path" || fail "Bestehende Datei oder Konfiguration prüfen ($path)."
done
state=$(/usr/bin/systemctl --system show --property=LoadState --value "$unit" 2>/dev/null || true)
[ "$state" = not-found ] || fail "Dienst bereits vorhanden oder systemd nicht erreichbar ($unit)."

# Restrict the newly created directory to traversal by this reader. Never
# add an inheritable ACL that would disclose other application logs.
if absent "$logs"; then
    mkdir -m 0700 "$logs"
    setfacl -k "$logs"
    setfacl --set="u::rwx,u:$uid:--x,g::---,m::--x,o::---" "$logs"
fi
directory "$logs"
defaults=$(getfacl -cdp "$logs")
[ -z "$defaults" ] || fail "Standard-ACL des bestehenden Verzeichnisses prüfen ($logs)."
as_reader -x "$logs" || fail "Dem Dienstkonto gezielt das Betreten von $logs erlauben."

# Stage on the destination filesystems and publish with no-clobber links.
logtmp='' unittmp='' rottmp='' complete=no
rollback() {
    if [ -n "$1" ] && [ ! -L "$2" ] && [ -f "$2" ] &&
        [ "$(stat -c '%d:%i' -- "$1")" = "$(stat -c '%d:%i' -- "$2")" ]; then
        rm -f -- "$2"
    fi
}
cleanup() {
    if [ "$complete" = no ]; then
        rollback "$rottmp" "$rotation"
        rollback "$unittmp" "$target"
    fi
    for tmp in "$logtmp" "$unittmp" "$rottmp"; do
        if [ -n "$tmp" ]; then rm -f -- "$tmp"; fi
    done
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
logtmp=$(mktemp "$logs/.docker.XXXXXXXX")
unittmp=$(mktemp /etc/systemd/system/.smart-psa.XXXXXXXX)
rottmp=$(mktemp /etc/logrotate.d/.smart-psa.XXXXXXXX.tmp)
chown root:root "$logtmp" "$unittmp" "$rottmp"
setfacl -b "$unittmp" "$rottmp"
acl="u::rw-,u:$uid:r--,g::---,m::r--,o::---"
setfacl --set="$acl" "$logtmp"
as_reader -r "$logtmp" || fail 'Leserecht auf den neuen Export konnte nicht bestätigt werden.'
cat "./$unit" >"$unittmp"
# Replace the shared group with a private file and an explicit per-user ACL.
# The same restriction is restored before the exporter reopens each new file.
awk -v file="$file" -v acl="$acl" '
    $0 == "    create 0640 root smart-psa-logs" { create++; print "    create 0600 root root"; next }
    $0 == "    postrotate" {
        post++
        print
        print "        [ ! -L /var ] && [ ! -L /var/log ] && [ ! -L /var/log/smart-psa ] || exit 1"
        print "        [ ! -L " file " ] && [ -f " file " ] || exit 1"
        print "        [ \"$(/usr/bin/stat -c %u:%h " file ")\" = 0:1 ] || exit 1"
        print "        /usr/bin/setfacl --set=" acl " " file " || exit 1"
        next
    }
    { print }
    END { if (create != 1 || post != 1) exit 1 }
' ./smart-psa-docker-logrotate >"$rottmp" || fail 'Vorlage für die Protokollrotation prüfen.'
chmod 0644 "$unittmp" "$rottmp"
ln -T "$unittmp" "$target"
ln -T "$rottmp" "$rotation"
ln -T "$logtmp" "$file"
complete=yes

printf '%s\n' "Docker-Export vorbereitet. Nur root und $account können die neue Protokolldatei lesen." \
    'Das Dienstkonto erhält keine Docker-Rechte. Der Exportdienst selbst läuft als root.' \
    'Zum Starten als root ausführen' \
    '  systemctl daemon-reload' \
    "  systemctl enable --now $unit" \
    "  systemctl status $unit" \
    'Regelmäßige Ausführung von logrotate sicherstellen. Bei einem Neustart können Ereignisse fehlen.' \
    'Erfasst werden neue Containeraktionen ohne Befehlsargumente. Der ausführende Benutzer lässt sich daraus nicht zuverlässig bestimmen.'
