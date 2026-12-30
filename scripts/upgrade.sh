#!/bin/sh
# Upgrade a Platypus server that runs with Docker Compose or systemd.
#
#   curl -fsSLO https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/upgrade.sh
#   sh upgrade.sh --dry-run      # what would happen; changes nothing
#   sh upgrade.sh                # to the newest version, or: sh upgrade.sh v2.2.0
#
# With Compose run it in the folder of the Compose file, with systemd as root.
# It backs up, starts the new version, and goes back by itself when that one
# does not start. docs/upgrading.md
#
#   --dry-run          say what would happen, and stop
#   --yes              do not ask
#   --with-recordings  back up the recordings of terminals and desktops too

set -eu
umask 077

SERVICE=platypus-server
GUIDE="https://github.com/WangYihang/Platypus/blob/main/docs/upgrading.md"
DRY_RUN=0
YES=0
RECORDINGS=""
TO=""

say() { printf '%s\n' "$*" >&2; }
step() { printf '\n==> %s\n' "$*" >&2; }
die() { say "upgrade.sh: $*"; exit 1; }

# What Compose and systemd do differently. Each has:
#   prepare        checks that the script can work here
#   server ARGS    runs platypus-server ARGS with the settings of the server
#   check          upgrade-check, and that the new version can be set
#   fetch          gets the new version while the old one runs
#   switch new|old sets the version for the next start
#   start          starts it and waits until it is ready
#   starting       is it still at it, with migrations perhaps?
#   data           the folder of its data on this machine
#   logs, restore

# ---------- Docker Compose ----------

label() { docker inspect -f "{{index .Config.Labels \"com.docker.compose.$1\"}}" "$CONTAINER"; }
compose_prepare() {
  # In .env it is ours to set, and the shell would win over it.
  unset PLATYPUS_VERSION
  CONTAINER=$(docker compose ps -q "$SERVICE") || die "docker compose does not work here"
  [ -n "$CONTAINER" ] || die "$SERVICE does not run; start it first: docker compose up -d --wait"
  # Else "up" would replace the server by another one, perhaps with an empty
  # database: it was started with -f, or a setting was in the shell.
  if [ "$(docker compose config --hash "$SERVICE" | awk '{ print $2 }')" != "$(label config-hash)" ]; then
    die "the server that runs was started with other files or settings than those here.
    Its files: $(label project.config_files)
    With several: export COMPOSE_FILE=$(label project.config_files | tr , :)
    Settings belong into .env. Then run: docker compose up -d --wait
    See that the server is as before, and start this script again"
  fi
  image=$(docker inspect -f '{{.Config.Image}}' "$CONTAINER")
  image=${image%@*}
  REPOSITORY=${image%:*}
  OLD=${image##*:}
  # By digest, as a tag can move. An image that was built here has none.
  id=$(docker inspect -f '{{.Image}}' "$CONTAINER")
  digest=$(docker image inspect -f '{{range .RepoDigests}}{{println .}}{{end}}' "$id" | sed -n "s|^$REPOSITORY@||p" | head -n 1)
  OLD="$OLD${digest:+@$digest}"
}
# The list also has the images of the services that this one depends on.
compose_has() { docker compose config --images "$SERVICE" | grep -qxF "$1"; }
# </dev/null: with `curl | sh` standard input is this script.
compose_server() { docker compose exec -T "$SERVICE" platypus-server "$@" </dev/null; }
compose_check() {
  PLAN=$(compose_server upgrade-check ${TO:+"$TO"}) || exit 1
  NEW="$(value to)@$(value image)"
  [ "$NEW" != "$(value to)@" ] || die "the release has no image"
  (export PLATYPUS_VERSION="$NEW" && compose_has "$REPOSITORY:$NEW") \
    || die "the Compose file has a fixed version. Change its line to
    image: $REPOSITORY:\${PLATYPUS_VERSION:-${OLD%@*}}"
}
compose_fetch() { docker pull "$REPOSITORY:$NEW" >&2; }
compose_switch() {
  version=$NEW
  [ "$1" = new ] || version=$OLD
  touch .env
  { awk '!/^PLATYPUS_VERSION=/' .env; echo "PLATYPUS_VERSION=$version"; } >.env.new
  cat .env.new >.env # keeps the owner and the mode
  rm .env.new
  compose_has "$REPOSITORY:$version" || die "PLATYPUS_VERSION=$version in .env has no effect"
}
compose_start() { docker compose up -d --wait "$SERVICE" >&2; }
compose_starting() {
  [ "$(docker inspect -f '{{.State.Status}} {{.RestartCount}}' "$(docker compose ps -aq "$SERVICE")")" = "running 0" ]
}
# The image has no du, so the size of the recordings is that of the volume.
compose_data() { docker inspect -f '{{range .Mounts}}{{if eq .Destination "/app/data"}}{{.Source}}{{end}}{{end}}' "$CONTAINER"; }
compose_logs() { docker compose logs --no-log-prefix --tail 5 "$SERVICE" >&2; }
compose_restore() {
  docker compose stop "$SERVICE" >&2
  docker compose run --rm -T --no-deps "$SERVICE" restore --replace <"$1"
}

# ---------- systemd, as platypus-server install sets it up ----------

systemd_prepare() {
  [ "$(id -u)" = 0 ] || die "run it as root"
  systemctl -q is-active "$SERVICE" || die "$SERVICE does not run; start it first: systemctl start $SERVICE"
  BIN=$(systemctl show -p ExecStart --value "$SERVICE" | sed -n 's/^{ path=\([^ ;]*\).*/\1/p')
  [ -x "$BIN" ] || die "cannot find the program of $SERVICE"
  # platypus.env or a drop-in can name another one, and this script does not know it.
  tr '\0' '\n' <"/proc/$(systemctl show -p MainPID --value "$SERVICE")/environ" | grep -qx PLATYPUS_DATA_DIR=/var/lib/platypus \
    || die "the data directory of $SERVICE is not /var/lib/platypus. Upgrade by hand: $GUIDE#single-binary"
  # systemd_server reads that file only: with a database named elsewhere it would back up another one.
  for name in $(tr '\0' '\n' <"/proc/$(systemctl show -p MainPID --value "$SERVICE")/environ" | sed -n 's/^\(PLATYPUS_[A-Z0-9_]*\)=.*/\1/p'); do
    case "$name" in PLATYPUS_DATA_DIR | PLATYPUS_CA_KEK_FILE | PLATYPUS_EXTERNAL_ADDR) continue ;; esac
    grep -q "^[[:space:]]*$name=" /etc/platypus/platypus.env 2>/dev/null \
      || die "$name is set in the unit or a drop-in. Move it into /etc/platypus/platypus.env, restart $SERVICE, and start this script again"
  done
}
# systemd-run, as it reads the settings in platypus.env like the service.
systemd_server() {
  systemd-run --quiet --pipe --wait --collect -p EnvironmentFile=-/etc/platypus/platypus.env \
    "$BIN" "$@" --data-dir /var/lib/platypus --ca-kek-file /etc/platypus/ca.kek </dev/null
}
systemd_check() { PLAN=$(systemd_server upgrade-check ${TO:+"$TO"}) || exit 1; }
systemd_fetch() { said=$(systemd_server upgrade-check "$(value to)" --save "$BIN.new" 2>&1) || die "$said"; }
systemd_switch() {
  if [ "$1" = new ]; then
    cp -p "$BIN" "$BIN.old"
    mv -f "$BIN.new" "$BIN"
  else
    mv -f "$BIN.old" "$BIN"
  fi
}
systemd_start() {
  systemctl reset-failed "$SERVICE"
  systemctl restart "$SERVICE" || return 1
  tries=900 # with the pause 30 minutes, as in the Compose file
  while [ "$tries" -gt 0 ]; do
    systemd_starting || return 1
    systemd_server healthcheck 2>/dev/null && return 0
    tries=$((tries - 1))
    sleep 2
  done
  return 1
}
systemd_starting() { [ "$(systemctl show -p ActiveState -p NRestarts --value "$SERVICE" | sort | xargs)" = "0 active" ]; }
systemd_data() { echo /var/lib/platypus; }
systemd_logs() { journalctl -u "$SERVICE" -n 5 -o cat --no-pager >&2; }
systemd_restore() {
  systemctl stop "$SERVICE"
  systemd_server restore --replace "$1"
}

# ---------- The same for both ----------

value() { printf '%s\n' "$PLAN" | sed -n "s/^$1=//p"; }

# The MB of the recordings, or an error where they cannot be measured.
recordings_mb() {
  data=$("${KIND}_data") && [ -n "$data" ] && [ -r "$data" ] && [ -x "$data" ] || return 1
  [ -e "$data/recordings" ] || { echo 0; return; }
  size=$(du -sk "$data/recordings/" 2>/dev/null) || return 1
  echo $((${size%%[!0-9]*} / 1024 + 1))
}

ask() {
  [ "$YES" = 0 ] || return 0
  # In a subshell: without a terminal the redirection ends the shell.
  answer=$( (printf '\nUpgrade now? [y/N] ' >/dev/tty && read -r a </dev/tty && printf '%s' "$a") 2>/dev/null) \
    || die "there is no terminal to ask on; look at --dry-run, then use --yes"
  case "$answer" in y | Y | yes) ;; *) die "stopped; nothing was changed" ;; esac
}

# $1 as a word that can be pasted into a shell.
quoted() { printf "'%s'" "$(printf %s "$1" | sed "s/'/'\\\\''/g")"; }
# Where the backup is, what is in it, and how to delete it: the last thing that is said.
remind() {
  [ -n "${BACKUP:-}" ] || return 0
  say "
Delete the backup once everything works. It holds the whole database, with its secrets, and is not encrypted:
    rm -- $(quoted "$BACKUP")"
  older=""
  for file in "$PWD"/platypus-*-[0-9]*-[0-9]*.tar.gz; do
    [ ! -f "$file" ] || [ "$file" = "$BACKUP" ] || older="$older $(quoted "$file")"
  done
  [ -z "$older" ] || say "Backups of earlier upgrades are still here, and are not encrypted either:
    rm --$older"
}

# The key that agents know the server by, which is in the database, and the number of hosts.
identity() { "${KIND}_server" upgrade-check --identity; }
# Running is not enough: with an empty database a server runs too.
same_server() { NOW=$(identity) && [ "${NOW% *}" = "${WAS% *}" ]; }
runs_again() {
  same_server || die "$(value from) runs again, but not with the data of before, as its link key is another one${BACKUP:+; the backup is $BACKUP}. $GUIDE#when-an-upgrade-fails"
  say "$(value to) $1. $(value from) runs again, $2. It is the same server for its agents; hosts: ${NOW#* }"
  remind
  exit 1
}

not_ready() {
  step "$(value to) does not start"
  "${KIND}_logs"
  if "${KIND}_starting"; then
    die "it still runs, perhaps with a long migration, and is not stopped. Look at its log. $GUIDE#when-an-upgrade-fails"
  fi
  go_back "did not start"
}
go_back() {
  step "Going back to $(value from)"
  "${KIND}_switch" old
  if "${KIND}_start"; then
    runs_again "$1" "and nothing is lost"
  fi
  [ "$(value back)" = backup ] || { "${KIND}_logs"; die "$(value from) does not start either${BACKUP:+; the backup is $BACKUP}. $GUIDE#when-an-upgrade-fails"; }
  step "The database is changed already: restoring the backup of $TAKEN"
  "${KIND}_restore" "$BACKUP" || die "that failed; the backup is $BACKUP. $GUIDE#when-an-upgrade-fails"
  "${KIND}_start" || { "${KIND}_logs"; die "$(value from) does not start. $GUIDE#when-an-upgrade-fails"; }
  runs_again "$1" "with the data of $TAKEN"
}

interrupted() {
  trap '' HUP INT TERM
  set +e # the terminal may be gone
  die "interrupted. $(value to) may be set and starting, or $(value from) again.
    Look at its log${BACKUP:+; the backup is $BACKUP}. To go back by hand: $GUIDE#when-an-upgrade-fails"
}

main() {
  for arg in "$@"; do
    case "$arg" in
      --dry-run) DRY_RUN=1 ;;
      --yes) YES=1 ;;
      --with-recordings) RECORDINGS=--recordings ;;
      -h | --help) say "usage: upgrade.sh [--dry-run] [--yes] [--with-recordings] [version]   $GUIDE"; exit 0 ;;
      -*) die "unknown argument $arg" ;;
      *) TO=$arg ;;
    esac
  done
  if docker compose config --services 2>/dev/null | grep -qx "$SERVICE"; then
    KIND=compose
  elif systemctl cat "$SERVICE" >/dev/null 2>&1; then
    KIND=systemd
  else
    die "no Compose file with $SERVICE in this folder, and no service $SERVICE. For docker run and Kubernetes see $GUIDE"
  fi

  "${KIND}_prepare"
  "${KIND}_server" --version >/dev/null 2>&1 \
    || die "$SERVICE does not answer. If an upgrade was interrupted: $GUIDE#when-an-upgrade-fails"
  "${KIND}_server" upgrade-check --help >/dev/null 2>&1 \
    || die "$("${KIND}_server" --version) is too old for this script. Upgrade it by hand once: $GUIDE"
  "${KIND}_check"
  WAS=$(identity) || die "cannot read the link key of the server; nothing was changed"
  say "Hosts         ${WAS#* }"
  if [ "$(value back)" != dump ]; then
    BACKUP="$PWD/platypus-$(value from)-$(date +%Y%m%d-%H%M%S).tar.gz"
    need=$(value need_mb)
    more=""
    if [ -n "$RECORDINGS" ]; then
      # upgrade-check of the old server does not count them.
      if mb=$(recordings_mb); then need=$((need + mb)); else more=" and the recordings"; fi
    fi
    say "Backup        $BACKUP, up to $need MB$more, not encrypted"
    [ -z "$more" ] || say "Recordings    in the backup. Their size cannot be read here, so the space for them is not checked"
    [ -n "$RECORDINGS" ] || say "Recordings    not in the backup, as they can be large. To include them: sh upgrade.sh --with-recordings${TO:+ $TO}
              If you go back later without them, the old version may not play the recordings"
    [ "$(df -Pk . | awk 'NR == 2 { print int($4 / 1024) }')" -gt "$need" ] || die "there is not enough space for the backup here"
  elif [ -n "$RECORDINGS" ]; then
    die "with PostgreSQL this script makes no backup, so --with-recordings has no effect. Make one by hand: $GUIDE"
  fi
  say "Away          from the restart until the migrations are done, usually for seconds"
  [ "$DRY_RUN" = 0 ] || { step "Nothing was changed"; exit 0; }
  ask

  step "Getting $(value to), while $(value from) runs"
  "${KIND}_fetch"
  if [ -n "${BACKUP:-}" ]; then
    step "Backing up"
    TAKEN=$(date '+%Y-%m-%d %H:%M:%S')
    trap 'rm -f "$BACKUP.part"; die "interrupted; nothing was changed"' HUP INT TERM
    # A file that is there already would keep its own mode.
    rm -f "$BACKUP.part"
    "${KIND}_server" backup --no-encryption ${RECORDINGS:+"$RECORDINGS"} >"$BACKUP.part" || { rm -f "$BACKUP.part"; die "no backup, so no upgrade; nothing was changed"; }
    mv "$BACKUP.part" "$BACKUP"
  fi
  step "Starting $(value to)"
  trap interrupted HUP INT TERM
  "${KIND}_switch" new
  "${KIND}_start" || not_ready
  same_server || go_back "runs without the data of before"

  step "$("${KIND}_server" --version) runs. It is the same server for its agents; hosts: ${NOW#* }"
  say "Next, upgrade the agents: $GUIDE#upgrading-agents"
  remind
}

main "$@"
