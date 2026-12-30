#!/bin/sh
# Runs upgrade.sh against a stand-in for docker: which steps it takes when the
# new version starts, when it does not, and when the old one needs the backup.
set -eu

SCRIPT=$(cd "$(dirname "$0")" && pwd)/upgrade.sh
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
# A folder name that the shell would take apart.
SRV="$T/it's \$HOME here"
mkdir "$T/bin" "$SRV"

# BROKEN is the version that does not start; with CONTRACT=1 the old one does
# not either once the new one ran, until the backup is restored.
cat >"$T/bin/docker" <<'STUB'
#!/bin/sh
version=${PLATYPUS_VERSION:-$(sed -n 's/^PLATYPUS_VERSION=//p' .env)}
case "$*" in
  "compose config --services") echo platypus-server ;;
  "compose config --images platypus-server") echo "repo/server:${FIXED:-$version}"; echo postgres:17 ;;
  "inspect -f {{.Config.Image}} container") echo "repo/server:$version" ;;
  "compose config --hash platypus-server") echo "platypus-server ${HASH:-same}" ;;
  "inspect -f {{index"*config-hash*) echo same ;;
  "inspect -f {{index"*) echo /srv/a.yaml,/srv/b.yaml ;;
  "inspect -f {{range .Mounts"*) echo "${DATA:-}" ;;
  "compose ps "*) echo container ;;
  "inspect -f {{.Image}} container") echo image ;;
  "image inspect "*) echo repo/server@sha256:old ;;
  "inspect -f {{.State"*) echo "${STATE:-restarting 3}" ;;
  *"upgrade-check --help") ;;
  *"upgrade-check --identity")
    case "${EMPTY:-} $version" in "1 v2"*) echo pk2 0 ;; *) echo pk1 3 ;; esac ;;
  *"upgrade-check"*) printf 'from=v1\nto=v2\nimage=sha256:new\nback=%s\nneed_mb=1\n' "${BACK:-plain}" ;;
  *" backup --no-encryption") for part in "$PWD"/platypus-*.part; do ls -l "$part" | cut -c1-10 >../mode; done; echo backup >>log; [ -z "${NO_BACKUP:-}" ] || exit 1; echo data
    [ "${CTRL_C:-}" != backup ] || kill -INT "$PPID" ;;
  *" backup --no-encryption --recordings") echo "backup with recordings" >>log; echo data ;;
  *" restore --replace") echo "restore $(cat)" >>log; rm -f changed ;;
  "compose up "*)
    echo "up $version" >>log
    [ "${CTRL_C:-}" != up ] || kill -INT "$PPID"
    case "$version" in
      v2*) [ -z "${CONTRACT:-}" ] || touch changed; [ -z "${BROKEN:-}" ] ;;
      *) [ ! -e changed ] ;;
    esac ;;
  *--version) echo "$version" ;;
esac
STUB
chmod +x "$T/bin/docker"
export PATH="$T/bin:$PATH"
cd "$SRV"

# expect NAME EXIT STEPS VERSION: after a run with the arguments in ARGS.
failed=0
expect() {
  rm -f log changed platypus-*
  [ -z "${KEEP:-}" ] || touch platypus-v0-20260101-000000.tar.gz
  [ -z "${HALF:-}" ] || { touch "$HALF" && chmod 644 "$HALF"; }
  printf 'A=1\nPLATYPUS_VERSION=v1\nB=2' >.env
  code=0
  # shellcheck disable=SC2086 # several arguments
  sh "$SCRIPT" $ARGS >out 2>&1 || code=$?
  steps=$(paste -sd, log 2>/dev/null || true)
  if ls platypus-*.part >/dev/null 2>&1; then steps="$steps,half a backup left"; fi
  if [ "$code $steps $(cat .env)" = "$2 $3 $(printf %b "$4")" ]; then
    echo "ok    $1"
  else
    echo "FAIL  $1: exit $code, steps $steps"
    cat .env out
    failed=1
  fi
}
same='A=1\nPLATYPUS_VERSION=v1\nB=2'
new='A=1\nB=2\nPLATYPUS_VERSION=v2@sha256:new'
old='A=1\nB=2\nPLATYPUS_VERSION=v1@sha256:old'

ARGS=--dry-run expect "dry run changes nothing" 0 "" "$same"
ARGS="--yes v2" expect "good version" 0 "backup,up v2@sha256:new" "$new"
ARGS="--yes --with-recordings" expect "with the recordings" 0 "backup with recordings,up v2@sha256:new" "$new"
says() { grep -qF "$1" out || { echo "FAIL  it does not say: $1"; cat out; failed=1; }; }
says "the space for them is not checked"
backup=$(ls "$PWD"/platypus-*.tar.gz)
says "holds the whole database, with its secrets, and is not encrypted"
[ "$(stat -c %a "$backup" 2>/dev/null || stat -f %Lp "$backup")" = 600 ] || { echo "FAIL  others can read the backup"; failed=1; }
[ "$(cat "$T/mode")" = "-rw-------" ] || { echo "FAIL  others can read the backup while it is written: $(cat "$T/mode")"; failed=1; }
! grep -q "earlier upgrades" out || { echo "FAIL  it names backups that are not there"; failed=1; }
touch platypus-other.tar.gz
# deletes FILE...: the commands that it says, as somebody pastes them, delete these and nothing else.
deletes() {
  ls >"$T/before"
  grep '^ *rm --' out >"$T/pasted"
  (cd / && sh "$T/pasted") || failed=1
  gone=$(ls | diff - "$T/before" | sed -n 's/^> //p' | paste -sd' ' -)
  [ "$gone" = "$*" ] || { echo "FAIL  the commands delete: $gone; not: $*"; failed=1; }
}
deletes "$(basename "$backup")"
mkdir -p data/recordings && head -c 3000000 /dev/zero >data/recordings/a.cast
ARGS="--yes --with-recordings" DATA=$PWD/data expect "with the size of the recordings" 0 "backup with recordings,up v2@sha256:new" "$new"
says "up to 4 MB, not encrypted"
# More than any disk has.
printf '#!/bin/sh\necho 99999999999 x\n' >"$T/bin/du" && chmod +x "$T/bin/du"
ARGS="--yes --with-recordings" DATA=$PWD/data expect "no space for the recordings" 1 "" "$same"
says "there is not enough space"
ARGS=--yes DATA=$PWD/data expect "but enough without them" 0 "backup,up v2@sha256:new" "$new"
rm "$T/bin/du"
mkdir empty
ARGS="--yes --with-recordings" DATA=$PWD/empty expect "no recordings yet" 0 "backup with recordings,up v2@sha256:new" "$new"
says "up to 1 MB, not encrypted"
ARGS="--yes --with-recordings" BACK=dump expect "recordings, but PostgreSQL" 1 "" "$same"
ARGS="--dry-run v2" expect "dry run of a version" 0 "" "$same"
grep -q "sh upgrade.sh --with-recordings v2\$" out || { echo "FAIL  it does not say how to include the recordings"; failed=1; }
ARGS=--yes EMPTY=1 expect "runs, but with an empty database" 1 "backup,up v2@sha256:new,up v1@sha256:old" "$old"
ARGS=--yes BROKEN=1 expect "broken version" 1 "backup,up v2@sha256:new,up v1@sha256:old" "$old"
says "v2 did not start. v1 runs again, and nothing is lost"
deletes platypus-*.tar.gz
KEEP=1 ARGS=--yes expect "with a backup of before" 0 "backup,up v2@sha256:new" "$new"
says "earlier upgrades"
[ -e platypus-v0-20260101-000000.tar.gz ] || { echo "FAIL  it deleted the backup of before"; failed=1; }
deletes platypus-*.tar.gz
# A file with the name of the backup, which others may read.
printf '#!/bin/sh\necho 20260102-000000\n' >"$T/bin/date" && chmod +x "$T/bin/date"
HALF=platypus-v1-20260102-000000.tar.gz.part ARGS=--yes expect "half a backup of before" 0 "backup,up v2@sha256:new" "$new"
[ "$(cat "$T/mode")" = "-rw-------" ] || { echo "FAIL  the backup keeps the mode of a file of before: $(cat "$T/mode")"; failed=1; }
rm "$T/bin/date"
ARGS=--yes BROKEN=1 CONTRACT=1 BACK=backup \
  expect "broken after a contract migration" 1 "backup,up v2@sha256:new,up v1@sha256:old,restore data,up v1@sha256:old" "$old"
ARGS=--yes BROKEN=1 CONTRACT=1 BACK=dump expect "PostgreSQL is never restored" 1 "up v2@sha256:new,up v1@sha256:old" "$old"
ARGS=--yes BROKEN=1 STATE="running 0" expect "a long migration is not stopped" 1 "backup,up v2@sha256:new" "$new"
ARGS=--yes NO_BACKUP=1 expect "no backup, no upgrade" 1 "backup" "$same"
ARGS=--yes FIXED=v1 expect "fixed version in the Compose file" 1 "" "$same"
ARGS=--yes HASH=other expect "started with other files" 1 "" "$same"
ARGS=--yes BROKEN=1 CTRL_C=up expect "interrupted: says so, and stops" 1 "backup,up v2@sha256:new" "$new"
ARGS=--yes CTRL_C=backup expect "interrupted while backing up" 1 "backup" "$same"
exit "$failed"
