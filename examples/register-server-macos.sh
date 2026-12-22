#!/bin/sh
# Copyright (c) 2026 Smart PSA GmbH
# SPDX-License-Identifier: MIT

set -eu
umask 077
export PATH=/usr/bin:/bin:/usr/sbin:/sbin LC_ALL=C

fail() { printf '%s\n' "$*" >&2; exit 1; }

[ "$(/usr/bin/id -u)" = 0 ] || fail 'Die Dienstregistrierung benötigt root.'
[ "$#" = 1 ] || fail 'Bitte -NewAccount oder -ExistingAccount angeben.'
case "$1" in
    -NewAccount|-ExistingAccount) ;;
    *) fail 'Bitte -NewAccount oder -ExistingAccount angeben.' ;;
esac

label=de.smart-psa.server
daemons=/Library/LaunchDaemons
plist=$daemons/$label.plist
case "$0" in
    /Library/*/register-server-macos.sh) root=${0%/*} ;;
    ./register-server-macos.sh|register-server-macos.sh) root=$PWD ;;
    *) fail 'Bitte den absoluten Skriptpfad unter /Library/ verwenden.' ;;
esac
case "$root" in /Library/*) ;; *) fail 'Installationsordner unter /Library/ erforderlich.' ;; esac
cd -P "$root"
[ "$(/bin/pwd -P)" = "$root" ] || fail 'Installationspfad ohne Verknüpfungen verwenden.'
trusted_parent() {
    [ -d "$1" ] && [ ! -L "$1" ] && [ "$(/usr/bin/stat -f '%u:%Lp' "$1")" = 0:755 ] || fail "Verzeichnis prüfen: $1"
    acl=$(/usr/bin/find "$1" -maxdepth 0 -acl -print)
    [ -z "$acl" ] || fail "Zugriffsrechte prüfen: $1"
}
trusted_parent "$daemons"
parent=${root%/*}
while :; do
    trusted_parent "$parent"
    [ "$parent" != /Library ] || break
    parent=${parent%/*}
done
[ ! -e "$plist" ] && [ ! -L "$plist" ] || fail "Dienstdatei existiert bereits: $plist"
if /bin/launchctl print "system/$label" >/dev/null 2>&1; then
    fail "Dienst ist bereits geladen: $label"
fi

# Accept only private, root-owned directories and single-link regular files.
bad=$(/usr/bin/find "$root" \( ! -user root -o -acl -o ! \( \
    \( -type d -perm 0700 \) -o \( -type f -links 1 \( -perm 0600 -o -perm 0700 \) \) \
    \) \) -print -quit)
[ -z "$bad" ] || fail 'Nur eine frische, von root angelegte Installation ohne Verknüpfungen und ACLs verwenden.'
state=$(/usr/bin/find "$root/state" -mindepth 1 -print -quit)
[ -d "$root/state" ] && [ -z "$state" ] || fail 'Nur vor dem ersten Start mit leerem state registrieren.'
[ "$(/usr/bin/plutil -extract role raw "$root/installation.json")" = server ] || fail 'Serverinstallation erforderlich.'
mode=$1
set -- "$root/installation.json" "$root/private/admin-password.txt" \
    "$root/private/server/ca.pem" "$root/private/server/cert.pem" "$root/private/server/key.pem"
for file in "$root/monitor" "$root/register-server-macos.sh" "$@"; do
    [ -f "$file" ] && [ -s "$file" ] || fail "Datei fehlt oder ist leer: $file"
done

if [ "$mode" = -NewAccount ]; then
    account=smartpsaserver
    if /usr/bin/id "$account" >/dev/null 2>&1 || [ -e "/Users/$account" ] || [ -L "/Users/$account" ]; then
        fail 'Konto oder Benutzerordner vorhanden. Konto prüfen und bei Bedarf -ExistingAccount verwenden.'
    fi
    printf '%s\n' 'macOS fragt nach dem Passwort für das neue Standardkonto smartpsaserver und der Admin-Freigabe.'
    /usr/sbin/sysadminctl -addUser "$account" -fullName 'Smart PSA Server' -shell /usr/bin/false -password - interactive </dev/tty
    [ "$(/usr/bin/dscl . -read "/Users/$account" UserShell)" = 'UserShell: /usr/bin/false' ] || fail 'Neues Konto und Shell prüfen.'
else
    printf '%s' 'Kurzname des lokalen Standardkontos für den Dienst: ' >/dev/tty
    IFS= read -r account </dev/tty
    case "$account" in ''|[!a-zA-Z]*|*[!a-zA-Z0-9_.-]*) fail 'Ungültiger Kurzname.' ;; esac
fi
uid=$(/usr/bin/id -u "$account") || fail 'Konto nicht gefunden.'
[ "$uid" -ge 501 ] && [ "$(/usr/bin/dscl . -read "/Users/$account" UniqueID)" = "UniqueID: $uid" ] || fail 'Lokales Standardkonto erforderlich.'
groups=$(/usr/bin/id -G "$account") || fail 'Gruppen konnten nicht geprüft werden.'
case " $groups " in *' 0 '*|*' 80 '*) fail 'Dienstkonto darf weder wheel noch admin angehören.' ;; esac

# Let plutil encode both the path and the account. Publish without overwriting.
tmp=$(/usr/bin/mktemp "$daemons/.$label.XXXXXXXX")
trap '/bin/rm -f "$tmp"' EXIT
/usr/bin/plutil -create xml1 - >"$tmp"
/usr/bin/plutil -insert Label -string "$label" "$tmp"
/usr/bin/plutil -insert UserName -string "$account" "$tmp"
/usr/bin/plutil -insert WorkingDirectory -string "$root" "$tmp"
/usr/bin/plutil -insert ProgramArguments -array "$tmp"
/usr/bin/plutil -insert ProgramArguments.0 -string "$root/monitor" "$tmp"
/usr/bin/plutil -insert ProgramArguments.1 -string start "$tmp"
/usr/bin/plutil -insert Umask -integer 63 "$tmp"
/usr/bin/plutil -insert KeepAlive -bool true "$tmp"
/usr/bin/plutil -insert ThrottleInterval -integer 30 "$tmp"
/usr/bin/plutil -lint -s "$tmp"
/usr/sbin/chown root:wheel "$tmp"
/bin/chmod 0644 "$tmp"

/bin/chmod 0400 "$@"
/usr/sbin/chown "$uid" "$@" "$root/state"
/bin/chmod +a "user:$account allow read,readattr,execute" "$root/monitor"
/bin/chmod +a "user:$account allow search,readattr" "$root/private/server" "$root/private" "$root"
/bin/ln "$tmp" "$plist"

printf '%s\n' "Dienst für $account vorbereitet. Automatischer Start beim nächsten Systemstart." \
    "Zum bewussten Start jetzt: sudo /bin/launchctl bootstrap system $plist" \
    "Status prüfen: sudo /bin/launchctl print system/$label"
