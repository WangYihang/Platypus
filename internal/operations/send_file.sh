#!/bin/sh
# What an upload of the agent does not do when the server sends a file to many
# hosts (send_file_host.go):
#
#   look PATH OWNER MODE       says what is there and what OWNER (user:group)
#                              is in numbers; nothing changes
#   keep PATH SUM STAMP        a second name for the file that is replaced
#   drop PATH COPY             takes that name away: it was not replaced
#   dress PATH SUM OWNER MODE  sets them on the new file
#   restore PATH SUM COPY OLD  puts COPY, whose sum is OLD, back while PATH
#                              still has SUM
#
# PATH is as look printed it, but for look. It answers in lines of fields with
# tabs between them, or ends with one of these codes.
export LC_ALL=C
export PATH="${PATH:-/bin}:/usr/local/sbin:/usr/sbin:/usr/bin:/sbin:/bin"
umask 077
cd /

NO_TOOL=69 NOT_ROOT=77
NO_FOLDER=40 NOT_FILE=41 NO_OWNER=42 OPEN_FOLDER=43 NO_COPY=44 CHANGED=45 COPY_LOST=46
KEPT=.platypus
TAB=$(printf '\t')
NL='
'
me=$(id -u)

die() {
    [ -z "$2" ] || printf '%s\n' "$2" >&2
    exit "$1"
}
sum() { sha256sum <"$1" | cut -d' ' -f1; }
plain() { [ -f "$1" ] && [ ! -L "$1" ]; }

# Nobody but root and the agent can change what is on the way to the folder $1.
closed() (
    at=$1
    while :; do
        # shellcheck disable=SC2046 # two words
        set -- $(stat -c '%u %a' "$at" 2>/dev/null)
        [ "$1" = 0 ] || [ "$1" = "$me" ] || return 1
        [ $((0$2 & 022)) = 0 ] || return 1
        [ "$at" != / ] || return 0
        at=${at%/*}
        at=${at:-/}
    done
)

# walk PATH: $at is where it leads, $users the ids of the ordinary users who
# have a link on the way.
walk() {
    rest=$1 at='' left=40 users=''
    while [ -n "$rest" ]; do
        part=${rest%%/*}
        case $rest in */*) rest=${rest#*/} ;; *) rest='' ;; esac
        case $part in
        '' | .) continue ;;
        ..) at=${at%/*} && continue ;;
        esac
        at=$at/$part
        [ -L "$at" ] || continue
        uid=$(stat -c %u "$at")
        [ "$uid" = 0 ] || [ "$uid" = "$me" ] || users="$users ${uid:-unknown}"
        [ $((left -= 1)) -gt 0 ] && to=$(readlink -- "$at") || return 0
        case $to in /*) at='' ;; *) at=${at%/*} ;; esac
        rest=$to/$rest
    done
}

# into PATH: goes to its folder; what follows is seen from there, wherever the
# folder is moved. $name is the file.
into() {
    dir=${1%/*} name=${1##*/}
    cd -P "${dir:-/}" 2>/dev/null || die $NO_FOLDER
}

# into_kept: goes to the folder of copies, which nobody else may write.
into_kept() {
    [ ! -L $KEPT ] && cd -P $KEPT 2>/dev/null || die $NO_COPY "there is no folder $KEPT that can be used"
    set -- $(stat -c '%u %a' .)
    [ "$1" = "$me" ] && [ $((0$2 & 022)) = 0 ] || die $NO_COPY "the folder $KEPT belongs to somebody else"
}

look() {
    path=$1 owner=$2 mode=$3
    [ ! -d "$path" ] || die $NOT_FILE "a folder"
    dir=$(readlink -f -- "${path%/*}/") && [ -d "$dir" ] || die $NO_FOLDER
    real=${dir%/}/${path##*/}
    [ ! -e "$path" ] || real=$(readlink -f -- "$path")
    # A user's link leads only to a folder where the user may do the same.
    walk "$path"
    [ -L "$real" ] || [ "$at" = "$real" ] || die $CHANGED
    has=$(stat -c %u "${real%/*}/")
    for user in $users; do
        [ "$user" = "$has" ] || die $NOT_FILE "a link of user $user leads to $real"
    done
    case $real in *[$TAB$NL]*) die $NOT_FILE "a name with a tab or a line break" ;; esac
    has=
    ! plain "$real" || has=$(stat -c '%u:%g %a' "$real")
    ids=
    if [ -n "$owner" ]; then
        [ "$me" = 0 ] || die $NOT_ROOT
        user=$(number passwd "${owner%%:*}") && [ -n "$user" ] || die $NO_OWNER "${owner%%:*}"
        case $owner in
        *:*) group=$(number group "${owner#*:}") && [ -n "$group" ] || die $NO_OWNER "${owner#*:}" ;;
        *) group=${has%% *} group=${group#*:} ;;
        esac
        ids=$user:${group:-0}
    fi
    # Root sets them by name, so nobody else may put another file there.
    [ -z "$owner$mode" ] || closed "$(readlink -f -- "${real%/*}/")" || die $OPEN_FOLDER
    if [ ! -e "$real" ] && [ ! -L "$real" ]; then
        printf 'new\t%s\t%s\n' "$real" "$ids"
        return
    fi
    plain "$real" || die $NOT_FILE "not a regular file"
    was=$(sum "$real") && [ -n "$was" ] || die $NOT_FILE "it cannot be read"
    printf 'file\t%s\t%s\t%s\t%s\n' "$real" "$ids" "$was" "$has"
}

# number passwd|group NAME: its id.
number() {
    case $2 in *[!0-9]*) ;; *) echo "$2"; return ;; esac
    { getent "$1" "$2" 2>/dev/null || name=$2 awk -F: '$1 == ENVIRON["name"]' "/etc/$1"; } | cut -d: -f3 | head -n 1
}

keep() {
    into "$1"
    copy=$name.$3~
    plain "$name" || die $CHANGED
    [ -e $KEPT ] || [ -L $KEPT ] || mkdir -m 700 $KEPT || die $NO_COPY
    into_kept
    [ ! -e "$copy" ] || die $NO_COPY "there is a copy of this second already"
    # A second name for the same file: no bytes, and all that belongs to it.
    ln -- "../$name" "$copy" || die $NO_COPY
    if ! plain "$copy" || [ "$(sum "$copy")" != "$2" ]; then
        rm -f -- "$copy"
        die $CHANGED
    fi
    printf 'copy\t%s/%s/%s\n' "$dir" $KEPT "$copy"
}

# copy_of COPY: its name in the folder of copies, if it is one of $name.
copy_of() {
    copy=${1##*/}
    case $copy in "$name".*~) ;; *) die $COPY_LOST ;; esac
    [ "$1" = "$dir/$KEPT/$copy" ] || die $COPY_LOST
}

drop() {
    into "$1"
    copy_of "$2"
    into_kept
    rm -f -- "$copy"
}

dress() {
    closed "$(readlink -f -- "${1%/*}/")" || die $OPEN_FOLDER
    into "$1"
    plain "$name" && [ "$(sum "$name")" = "$2" ] || die $CHANGED
    [ -z "$3" ] || chown -h -- "$3" "$name" || exit 1
    [ -z "$4" ] || chmod -- "$4" "$name" || exit 1
}

restore() {
    into "$1"
    copy_of "$3"
    plain "$name" || die $CHANGED
    now=$(sum "$name")
    into_kept
    if ! plain "$copy"; then
        [ "$now" != "$4" ] || { echo there; return; }
        die $COPY_LOST
    fi
    [ "$now" = "$2" ] || die $CHANGED
    [ "$(sum "$copy")" = "$4" ] || die $COPY_LOST "the copy was changed"
    # An old BusyBox has no -T, which never moves into a folder.
    over=-f
    ! mv --help 2>&1 | grep -q -e ' -T' -e '\[-[A-Za-z]*T' || over=-fT
    mv $over -- "$copy" "../$name" || exit 1
    [ "$(sum "../$name")" = "$4" ] || die $CHANGED
    echo restored
}

for tool in awk chown readlink sha256sum stat; do command -v $tool >/dev/null 2>&1 || die $NO_TOOL "$tool is missing"; done
"$@"
