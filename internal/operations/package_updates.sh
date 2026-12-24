#!/bin/sh
# Installs package updates on a Linux host, or only says what would change.
# The server sends this to the host (package_updates_host.go). It runs outside
# of the agent, so a lost connection or a new agent does not end it.
#
#   start ID check|install security|all   begins a run, unless ID is there already
#   poll ID                               says how far it is
#   restart                               restarts the host
#   booted                                names this boot of the host
#
# A run has these files: id, began, phase, log, report, and code once it ended.
export LC_ALL=C DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=l
export PATH="${PATH:-/bin}:/usr/sbin:/usr/bin:/sbin:/bin"
# Some packages create files while they install.
umask 022
dir=${PLATYPUS_UPDATE_DIR:-/var/lib/platypus-update}
# How long to wait while another program installs, such as unattended-upgrades.
patience=${PLATYPUS_UPDATE_PATIENCE:-300}

NOT_ROOT=77 NO_MANAGER=69 BUSY=75 NO_SECURITY=78

report() { echo "$*" >>"$dir/report"; }
phase() { echo "$1" >"$dir/phase"; }
have() { command -v "$1" >/dev/null 2>&1; }

# 9 is the lock of the run. What an update starts must not inherit it: a
# service would hold it for as long as it lives.
logged() { "$@" >>"$dir/log" 2>&1 9>&-; }

# Runs a command again while another program holds the lock it needs. Nothing
# has changed on the host when that is why it failed.
patiently() {
    until="$(($(date +%s) + patience))"
    while :; do
        "$@" >"$dir/try" 2>&1 9>&-
        got=$?
        cat "$dir/try" >>"$dir/log"
        [ $got -eq 0 ] && return 0
        grep -qiE 'could not get lock|unable to (acquire|lock)|locked by another process' "$dir/try" || return $got
        [ "$(date +%s)" -lt "$until" ] || return $BUSY
        phase waiting
        sleep 5
    done
}

apt_get() {
    apt-get -y -o Dpkg::Use-Pty=0 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold "$@"
}

# The packages with a version in a security suite that is newer than theirs.
apt_security() {
    apt list --upgradable -a 2>/dev/null 9>&- | awk '
        /\[installed/ { split($1, at, "/"); now[at[1] ":" $3] = $2; next }
        $1 ~ /\/.*-security/ { split($1, at, "/"); print at[1], $3, $2 }
        END { for (k in now) print "=", k, now[k] }' | sort -r >"$dir/security"
    grep -v '^=' "$dir/security" | while read -r name arch version; do
        old=$(awk -v k="$name:$arch" '$1 == "=" && $2 == k { print $3 }' "$dir/security")
        [ -z "$old" ] || dpkg --compare-versions "$version" gt "$old" && echo "$name"
    done | sort -u
}

apt_run() {
    report "manager apt"
    phase refreshing
    patiently apt-get update || return $?
    # It ends well when a repository did not answer.
    grep -qE '^(W|E|Err)' "$dir/try" && report "note lists_failed"
    apt-mark showhold >"$dir/held"
    while read -r name; do report "held $name"; done <"$dir/held"
    if [ "$2" = security ]; then
        apt-cache policy 2>/dev/null | grep -q 'a=[^,]*-security' || return $NO_SECURITY
        names=$(apt_security | grep -vxF -f "$dir/held")
        [ -n "$names" ] || return 0
        set -- "$1" install --only-upgrade --no-remove $names
        # Named packages would count as installed by hand from now on.
        automatic=$(apt-mark showauto $names)
    else
        set -- "$1" upgrade --with-new-pkgs
        automatic=
    fi
    how=$1
    shift
    if [ "$how" = check ]; then
        phase checking
        patiently apt_get -s "$@" || return $?
        grep -E '^(Inst|Remv) ' "$dir/try" | sed 's/^/plan /' >>"$dir/report"
        return 0
    fi
    phase installing
    # What an interrupted run left behind stops every later one.
    patiently dpkg --force-confdef --force-confold --configure -a || return $?
    # Who was waited for may have installed something too.
    installed >"$dir/before"
    phase installing
    patiently apt_get "$@"
    got=$?
    [ -z "$automatic" ] || logged apt-mark auto $automatic
    sed -n "s/^Configuration file '\(.*\)'\$/kept \1/p" "$dir/log" >>"$dir/report"
    return $got
}

dnf_run() {
    report "manager dnf"
    phase refreshing
    patiently dnf -y makecache || return $?
    security=
    if [ "$2" = security ]; then
        [ -n "$(dnf -q updateinfo list --all 2>/dev/null 9>&- | head -1)" ] || return $NO_SECURITY
        security=--security
    fi
    if [ "$1" = check ]; then
        phase checking
        # Ends with 1 when there is something to install.
        patiently dnf upgrade $security --assumeno
        got=$?
        grep -q '^Transaction Summary' "$dir/try" && got=0
        sed 's/^/plan /' "$dir/try" >>"$dir/report"
        # It names the new versions only.
        awk 'NR == FNR { listed[$1]; next } { name = $1; sub(/\.[^.]*$/, "", name) } name in listed { print "was", $0 }' \
            "$dir/try" "$dir/before" >>"$dir/report"
        return $got
    fi
    phase installing
    patiently dnf -y upgrade $security
    got=$?
    sed -n 's/.*warning: \(.*\) created as .*\.rpmnew.*/kept \1/p' "$dir/log" >>"$dir/report"
    return $got
}

installed() {
    if have dpkg-query; then
        dpkg-query -W -f '${db:Status-Status} ${binary:Package} ${Version}\n' | sed -n 's/^installed //p'
    else
        rpm -qa --qf '%{NAME}.%{ARCH} %{EVR}\n'
    fi | sort
}

run() {
    exec 9>"$dir/lock"
    flock 9
    echo >"$dir/began"
    installed >"$dir/before"
    if have apt-get; then
        apt_run "$1" "$2"
    else
        dnf_run "$1" "$2"
    fi
    got=$?
    if [ "$1" = install ]; then
        installed >"$dir/after"
        comm -23 "$dir/before" "$dir/after" | sed 's/^/- /' >>"$dir/report"
        comm -13 "$dir/before" "$dir/after" | sed 's/^/+ /' >>"$dir/report"
    fi
    echo $got >"$dir/code.new" && mv "$dir/code.new" "$dir/code"
}

start() {
    [ "$(id -u)" = 0 ] || exit $NOT_ROOT
    have apt-get || have dnf || exit $NO_MANAGER
    mkdir -p "$dir" && chmod 700 "$dir" || exit 1
    # The server may ask twice: it did not hear the first answer.
    [ "$(cat "$dir/id" 2>/dev/null)" != "$1" ] || exit 0
    exec 9>"$dir/lock"
    flock -n 9 || exit $BUSY
    (cd "$dir" && rm -f began phase log report code) || exit 1
    : >"$dir/log"
    printf '%s\n' "$script" >"$dir/run.sh" || exit 1
    echo "$1" >"$dir/id"
    exec 9>&-
    set -- /bin/sh "$dir/run.sh" run "$2" "$3"
    if [ -d /run/systemd/system ] && have systemd-run; then
        exec systemd-run --quiet --unit="platypus-update-$(date +%s)" "$@"
    fi
    setsid "$@" </dev/null >/dev/null 2>&1 &
}

# Of a line that was written over, such as a percentage, the last state.
end_of_log() { tail -c 16384 log | tr '\r' '\n' | awk '!/^\(Reading database .*([0-9]%|\.\.\. )$/'; }

poll() {
    cd "$dir" 2>/dev/null && [ "$(cat id 2>/dev/null)" = "$1" ] || { echo "state gone"; exit 0; }
    exec 9>lock
    if [ -f code ]; then
        echo "state ended"
        echo "code $(cat code)"
        cat report
        echo log
        end_of_log
    elif [ ! -f began ] && [ -z "$(find id -mmin +1)" ]; then
        echo "state waiting"
    elif flock -n 9 && [ ! -f code ]; then
        # Nobody holds the lock and nobody wrote how it ended.
        echo "state gone"
        cat report 2>/dev/null
        echo log
        end_of_log
    else
        echo "state running"
        echo "phase $(cat phase 2>/dev/null)"
    fi
}

# The start of the first process tells a container that was restarted apart.
booted() { echo "$(cat /proc/sys/kernel/random/boot_id) $(sed 's/.*) //' /proc/1/stat | cut -d' ' -f20)"; }

case $1 in
start) script=$5; start "$2" "$3" "$4" ;;
poll) poll "$2" ;;
run) run "$2" "$3" ;;
booted) booted ;;
restart)
    if [ -d /run/systemd/system ]; then systemctl --no-block reboot; else shutdown -r now; fi
    ;;
esac
