#!/bin/sh
# Installs package updates on a Linux host, or only says what would change.
# The server sends this to the host (package_updates_host.go). It runs outside
# of the agent, so a lost connection or a new agent does not end it.
#
#   start ID check|install security|all|packages SCRIPT [NAMES]
#                                         begins a run, unless ID is there already
#   poll ID                               says how far it is
#   restart                               restarts the host
#   booted                                names this boot of the host
#
# NAMES are those of source packages, or of packages: packages updates only them
# and what they need, and removes nothing. With them the report says which
# services still use what an update replaced.
#
# A run has these files: id, began, phase, log, report, and code once it ended.
# files has those of the named packages, until the host is restarted.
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

# The installed packages that are named, or built from a source that is. The
# data calls the source of the signed kernels linux too.
apt_wanted() {
    dpkg-query -W -f '${db:Status-Status} ${source:Package} ${binary:Package}\n' | awk -v names="$names" -v arch=":$(dpkg --print-architecture)" '
        BEGIN { n = split(names, of, " "); for (i = 1; i <= n; i++) want[of[i]] }
        $1 == "installed" {
            source = $2; sub(/^linux-signed(-amd64|-arm64|-i386|-armhf)?/, "linux", source)
            name = $3; sub(/:.*/, "", name)
            sub(arch "$", "", $3)
            if (source in want || name in want) print $3
        }'
}

# A kernel never gets newer: the package that depends on it brings the next one.
apt_kernels() {
    images=$(grep -E '^linux-image-(unsigned-)?[0-9]' "$dir/wanted") || return 0
    apt-cache rdepends --installed $images 2>/dev/null 9>&- | sed -n 's/^[ |]*\(linux-[a-z].*\)/\1/p' |
        grep -vE '^linux-(image|headers|modules)[a-z-]*-[0-9]' | sort -u >"$dir/kernels"
    [ -s "$dir/kernels" ] || report "note no_kernel_package"
    cat "$dir/kernels" >>"$dir/wanted"
}

# Which packages were in the way of an update that failed.
apt_why() {
    while read -r name; do
        grep -qwF -e "$name" "$dir/try" && report "pinned $name"
    done <"$dir/held"
    apt_get -s "$@" 2>/dev/null 9>&- | sed -n 's/^Remv \([^ ]*\).*/blocker \1/p' >>"$dir/report"
}

# What the new packages were built from: of a kernel nothing else says it.
apt_sources() {
    offered=$(sed -n 's/^Inst \([^ ]*\) \(\[[^]]*\] \)*(\([^ ]*\) .*/\1=\3/p' "$dir/try")
    [ -z "$offered" ] || apt-cache show $offered 2>/dev/null 9>&- | awk '
        function done() { if (name != "") print "source", name, version, source, built; name = source = built = "" }
        /^Package: / { done(); name = $2 }
        /^Version: / { version = $2 }
        /^Source: / { source = $2; built = $3; gsub(/[()]/, "", built) }
        END { done() }' >>"$dir/report"
}

apt_run() {
    report "manager apt"
    phase refreshing
    patiently apt-get update || return $?
    # It ends well when a repository did not answer.
    grep -qE '^(W|E|Err)' "$dir/try" && report "note lists_failed"
    apt-mark showhold >"$dir/held"
    while read -r name; do report "held $name"; done <"$dir/held"
    options=
    if [ -n "$names" ]; then
        apt_kernels
        grep -xF -f "$dir/held" "$dir/wanted" | sed 's/^/pinned /' >>"$dir/report"
    fi
    if [ "$2" = packages ]; then
        update=$(grep -vxF -f "$dir/held" "$dir/wanted")
        [ -n "$update" ] || return 0
        # Without --mark-auto the named packages would count as installed by hand.
        set -- "$1" install --only-upgrade --mark-auto --no-install-recommends $update
        options=--no-remove
        automatic=
    elif [ "$2" = security ]; then
        apt-cache policy 2>/dev/null | grep -q 'a=[^,]*-security' || return $NO_SECURITY
        update=$(apt_security | grep -vxF -f "$dir/held")
        [ -n "$update" ] || return 0
        set -- "$1" install --only-upgrade $update
        options=--no-remove
        # Named packages would count as installed by hand from now on.
        automatic=$(apt-mark showauto $update)
    else
        set -- "$1" upgrade --with-new-pkgs
        automatic=
    fi
    how=$1
    shift
    if [ "$how" = check ]; then
        phase checking
        patiently apt_get -s $options "$@"
        got=$?
        if [ $got -ne 0 ]; then
            [ -z "$names" ] || apt_why "$@"
            return $got
        fi
        grep -E '^(Inst|Remv) ' "$dir/try" | sed 's/^/plan /' >>"$dir/report"
        [ -z "$names" ] || apt_sources
        return 0
    fi
    phase installing
    # What an interrupted run left behind stops every later one.
    patiently dpkg --force-confdef --force-confold --configure -a || return $?
    # Who was waited for may have installed something too.
    installed >"$dir/before"
    phase installing
    patiently apt_get $options "$@"
    got=$?
    [ $got -eq 0 ] || [ -z "$names" ] || apt_why "$@"
    [ -z "$automatic" ] || logged apt-mark auto $automatic
    sed -n "s/^Configuration file '\(.*\)'\$/kept \1/p" "$dir/log" >>"$dir/report"
    return $got
}

dnf_wanted() {
    rpm -qa --qf '%{NAME} %{NAME}.%{ARCH} %{SOURCERPM}\n' | awk -v names="$names" '
        BEGIN { n = split(names, of, " "); for (i = 1; i <= n; i++) want[of[i]] }
        { source = $3; sub(/-[^-]*-[^-]*$/, "", source) }
        $1 in want || source in want { print $2 }' | sort -u
}

# The packages that dnf would remove or replace; it asks for neither. Of the
# kernels it removes the oldest for a new one.
dnf_removes() {
    awk '
        function arch(word) { return word ~ /^(noarch|x86_64|i[3-6]86|aarch64|armv7hl|ppc64le|s390x|riscv64)$/ }
        /^[^ ]/ { section = $0; next }
        # The rest of a row whose name was too long.
        arch($1) { next }
        $1 == "replacing" {
            if (!arch($3)) sub(/\.[^.]*$/, "", $2)
            # dnf 5 says it of the old version of the package too.
            if ($2 != last) print $2
            next
        }
        { last = $1 }
        section ~ /^Installing/ { new[$1] }
        section ~ /^Removing/ { old[$1] }
        END { for (name in old) if (name !~ /^kernel/ || !(name in new)) print name }' "$dir/try" | sort -u
}

# Works out an update of what is wanted. It ends well with nothing to do.
dnf_plan() {
    patiently dnf upgrade "$@" --assumeno
    got=$?
    if grep -q '^Transaction Summary' "$dir/try"; then
        dnf_removes >"$dir/removes"
        [ -s "$dir/removes" ] || return 0
        sed 's/^/blocker /' "$dir/removes" >>"$dir/report"
        return 1
    fi
    # What a lock or an exclude keeps back is not told from what is up to date.
    cp "$dir/try" "$dir/said"
    dnf -q repoquery --setopt="disable_excludes=all,*" --upgrades --latest-limit=1 --qf 'pinned %{name}\n' "$@" 2>/dev/null 9>&- | grep . | sort -u >"$dir/pinned"
    cat "$dir/pinned" >>"$dir/report"
    [ -s "$dir/pinned" ] || grep -qE '^ *(Nothing to do|No packages marked for upgrade|Error: No packages marked for upgrade)' "$dir/said" || return $got
    return 0
}

dnf_run() {
    report "manager dnf"
    phase refreshing
    patiently dnf -y makecache || return $?
    security=
    if [ "$2" = security ]; then
        [ -n "$(dnf -q updateinfo list --all 2>/dev/null 9>&- | head -1)" ] || return $NO_SECURITY
        security=--security
    elif [ "$2" = packages ]; then
        [ -s "$dir/wanted" ] || return 0
        security="--best --setopt=install_weak_deps=False $(cat "$dir/wanted")"
        phase checking
        dnf_plan $security || return $?
        grep -q '^Transaction Summary' "$dir/try" || return 0
    fi
    if [ "$1" = check ]; then
        got=0
        if [ "$2" != packages ]; then
            phase checking
            # Ends with 1 when there is something to install.
            patiently dnf upgrade $security --assumeno
            got=$?
            grep -q '^Transaction Summary' "$dir/try" && got=0
        fi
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

# Adds the present files of the wanted packages to files, as an update may
# replace them. Of a kernel nothing is open.
remember() {
    key="$(cat /proc/sys/kernel/random/boot_id) $(echo "$names" | tr ' ' ,)"
    touch "$dir/files"
    {
        grep "^${key%% *} " "$dir/files"
        grep -vE '^(linux-|kernel)' "$dir/wanted" | if have dpkg-query; then xargs -r dpkg-query -L; else xargs -r rpm -ql; fi 2>/dev/null |
            sed "s|.*/|$key |"
    } | sort -u >"$dir/files.new" && mv "$dir/files.new" "$dir/files"
}

# Names the services, or else the programs, that still use a file which an
# update replaced: it is gone, but open.
uses() {
    # Ubuntu says for which packages the host needs a restart.
    sed 's/:.*//' "$dir/wanted" | grep -qxF -f - /run/reboot-required.pkgs 2>/dev/null && report reboot
    here=$(readlink /proc/self/ns/pid)
    grep -sF ' (deleted)' /proc/[0-9]*/maps |
        sed -nE 's#^/proc/([0-9]+)/maps:.*/([^/ ]+) \(deleted\)$#\1 \2#p' | sed -E 's/(\.dpkg-[a-z]+|;[0-9a-f]+)$//' | sort -u |
        awk -v key="$key" 'NR == FNR { if ($1 " " $2 == key) file[$3]; next } $2 in file { print $1 }' "$dir/files" - | uniq |
        while read -r pid; do
            # A container has files of its own.
            [ "$(readlink "/proc/$pid/ns/pid")" = "$here" ] || continue
            service=$(sed -nE 's#^.*:/system\.slice/(.*/)?([^/]+)\.service(/.*)?$#\2#p' "/proc/$pid/cgroup" 2>/dev/null | head -1)
            program=$(cat "/proc/$pid/comm" 2>/dev/null)
            # systemd can be started again without the host.
            if [ "$pid" = 1 ] && [ "$program" != systemd ]; then echo init; else echo "${service:-$program}"; fi
        done | grep -v '^(sd-pam)$' | sort -u | sed 's/^/uses /' >>"$dir/report"
}

run() {
    exec 9>"$dir/lock"
    flock 9
    echo >"$dir/began"
    installed >"$dir/before"
    names=$3
    if [ -n "$names" ]; then
        if have apt-get; then apt_wanted; else dnf_wanted; fi >"$dir/wanted"
        remember
    fi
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
    [ -z "$names" ] || uses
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
    set -- /bin/sh "$dir/run.sh" run "$2" "$3" "$4"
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
start) script=$5; start "$2" "$3" "$4" "$6" ;;
poll) poll "$2" ;;
run) run "$2" "$3" "$4" ;;
booted) booted ;;
restart)
    if [ -d /run/systemd/system ]; then systemctl --no-block reboot; else shutdown -r now; fi
    ;;
esac
