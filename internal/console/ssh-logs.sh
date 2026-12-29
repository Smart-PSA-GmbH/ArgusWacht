for log in @LOGS@; do
  dir=${log%/*}
  if [[ -L $dir || -L $log || ! -f $log ]]; then
    echo "Reguläre Protokolldatei fehlt oder Pfad ist ein Link · $log" >&2
    continue
  fi
  # shellcheck disable=SC2016
  if ! runuser -u "$account" -- /bin/sh -c 'cd "$1"' sh "$dir" 2>/dev/null; then
    setfacl -n -m "u:$account:--x" "$dir"
  fi
  setfacl -n -m "u:$account:r--" "$log"
  # shellcheck disable=SC2016
  if runuser -u "$account" -- /bin/sh -c ': < "$1"' sh "$log"; then
    echo "Lesbar · $log"
  else
    echo "Effektive ACL-Maske prüfen · $log" >&2
  fi
done
echo 'Diese Leserechte nach der Logrotation erneut prüfen.'
