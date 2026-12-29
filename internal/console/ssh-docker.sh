unit=arguswacht-docker-events.service
[[ -x /usr/bin/docker && -S /var/run/docker.sock ]] || fail 'Lokale Docker Engine oder /usr/bin/docker fehlt.'
command -v logrotate >/dev/null || fail 'Auf dem Zielserver zuerst sudo apt install logrotate ausführen.'
for path in /var/log/{arguswacht,smart-psa} /etc/logrotate.d/{arguswacht,smart-psa}-docker* /etc/systemd/system/{arguswacht,smart-psa}-docker-events.service*; do
  [[ ! -e $path && ! -L $path ]] || fail "Bestehenden Docker-Export prüfen · $path"
done
for service in "$unit" smart-psa-docker-events.service; do
  [[ $(systemctl show -p LoadState --value "$service") == not-found ]] || fail "Bestehenden Dienst prüfen · $service"
done
# Install after account creation
mkdir -m 0750 /var/log/arguswacht
(
  cd /var/log/arguswacht
  [[ $(stat -c '%u:%a' .) == 0:750 && ! -L /var/log/arguswacht ]] || fail 'Unsicherer Exportordner.'
  chgrp "$account" .
  set -C
  : > docker.jsonl
  chgrp "$account" docker.jsonl
  chmod 0640 docker.jsonl
)
(
  set -C
  cat > "/etc/systemd/system/$unit" <<'ARGUSWACHT_UNIT'
@UNIT@
ARGUSWACHT_UNIT
  cat > /etc/logrotate.d/arguswacht-docker <<'ARGUSWACHT_ROTATE'
@ROTATION@
ARGUSWACHT_ROTATE
  chmod 0644 "/etc/systemd/system/$unit" /etc/logrotate.d/arguswacht-docker
)
systemctl daemon-reload
systemctl enable --now "$unit"
systemctl is-active --quiet "$unit"
runuser -u "$account" -- /bin/sh -c ': < /var/log/arguswacht/docker.jsonl'
echo 'Docker-Export aktiv und lesbar.'
