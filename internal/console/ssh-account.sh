# ArgusWacht · Neues SSH-Lesekonto auf dem Linux-Zielserver
if [ "$(uname -s)" != Linux ]; then
  echo 'Bitte auf dem Linux-Zielserver ausführen.'
else
sudo /bin/bash -s <<'ARGUSWACHT_SSH'
set -euo pipefail
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C
account='@ACCOUNT@'
login='@LOGIN@'
key='@KEY@'
expected='@FINGERPRINT@'
fail() { printf '%s\n' "$*" >&2; exit 1; }
[[ $account =~ ^[a-z_][a-z0-9_.-]{0,31}$ && $account != root ]] || fail 'Ungültiges Dienstkonto.'
[[ $login == key || $login == password ]] || fail 'Anmeldung prüfen.'
home="/home/$account"
for cmd in getent useradd runuser journalctl ssh-keygen; do
  command -v "$cmd" >/dev/null || fail "Programm fehlt: $cmd"
done
getent group systemd-journal >/dev/null || fail 'Gruppe systemd-journal fehlt.'
if getent passwd "$account" >/dev/null || getent group "$account" >/dev/null || [[ -e $home || -L $home ]]; then
  fail 'Konto, Gruppe oder Home existiert bereits. Keine Änderung. Bitte einen neuen Namen wählen.'
fi
fingerprint=$(ssh-keygen -E sha256 -lf /etc/ssh/ssh_host_ed25519_key.pub)
printf 'SSH-Fingerabdruck des Zielservers · %s\n' "$fingerprint"
read -r _ actual _ <<< "$fingerprint"
[[ -z $expected || $actual == "$expected" ]] || fail 'Abweichender Hostschlüssel. Keine Änderung.'
if [[ $login == key ]]; then
  if [[ -z $key ]]; then
    echo 'SHA256-Wert in ArgusWacht eintragen und Server speichern.'
    echo 'Unter Einrichten den öffentlichen Anmeldeschlüssel kopieren und hier einfügen.'
    read -r key </dev/tty
  fi
  [[ $key =~ ^ssh-ed25519\ [A-Za-z0-9+/]{68}$ ]] || fail 'Nur den öffentlichen Ed25519-Schlüssel der Zentrale einfügen.'
  printf '%s\n' "$key" | ssh-keygen -lf - >/dev/null || fail 'Schlüssel ungültig.'
else
  command -v passwd >/dev/null || fail 'Programm passwd fehlt.'
  [[ -t 1 && -r /dev/tty ]] || fail 'Das Passwort muss in einem interaktiven Terminal gesetzt werden.'
fi
@CHECKS@
useradd -M -U -d "$home" -s /bin/sh -G systemd-journal "$account"
trap 'echo "Konto $account wurde angelegt. Einrichtung unvollständig, vor dem Fortsetzen prüfen." >&2' ERR
mkdir -m 0750 "$home"
chgrp "$account" "$home"
if [[ $login == password ]]; then
  echo "Jetzt ein eigenes SSH-Passwort für $account festlegen und in ArgusWacht eintragen."
  passwd "$account" </dev/tty
else
  mkdir -m 0750 "$home/.ssh"
  chgrp "$account" "$home/.ssh"
  printf 'restrict %s\n' "$key" > "$home/.ssh/authorized_keys"
  chgrp "$account" "$home/.ssh/authorized_keys"
  chmod 0640 "$home/.ssh/authorized_keys"
fi
@EXTRAS@
trap - ERR
if runuser -u "$account" -- journalctl --system --no-pager --output=json --output-fields=_UID --lines=1 | grep -q '"__CURSOR"'; then
  echo 'Systemprotokoll lesbar.'
else
  echo 'Systemjournal und Leserechte prüfen.' >&2
fi
echo "Konto $account angelegt. In ArgusWacht den Fingerabdruck vergleichen und SSH-Zugang testen."
ARGUSWACHT_SSH
fi
