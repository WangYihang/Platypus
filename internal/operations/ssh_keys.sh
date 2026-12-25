#!/bin/sh
# Changes who may sign in to a Linux host with an SSH key. The server sends this
# to the host (ssh_keys_host.go) as $script:
#
#   add USER KEY...            KEY is a line of a .pub file
#   remove ask|always SUM...   SUM is the SHA-256 of a key in hex; ask changes
#                              nothing if nobody could sign in by SSH then
#   restore (USER PATH COPY SUM)...  undoes one of these, while PATH still has SUM
#
# It answers in lines of fields with tabs between them; see report(). A file is
# replaced by a rename only, so it is whole wherever this stops.
export LC_ALL=C
export PATH="${PATH:-/bin}:/usr/local/sbin:/usr/sbin:/usr/bin:/sbin:/bin"
umask 077
set -f
cd /

NOT_ROOT=77 BUSY=75 NO_TOOL=69
CHANGED=3 UNREADABLE=4 NOTHING=5
PATIENCE=60 # seconds for what runs as a user
TAB=$(printf '\t')
NL='
'

have() { command -v "$1" >/dev/null 2>&1; }
sum() { sha256sum | cut -d' ' -f1; }
report() (
    IFS=$TAB
    printf '%s\n' "$*"
)

# From PATH up to STOP all is owned by root or UID, and nobody else may write it.
tight() (
    at=$1
    while :; do
        mode=$(stat -L -c '%u %a' "$at" 2>/dev/null) || return 1
        owner=${mode% *}
        [ "$owner" = 0 ] || [ "$owner" = "$2" ] || return 1
        [ $((0${mode#* } & 022)) = 0 ] || return 1
        [ "$at" != "$3" ] && [ "$at" != / ] || return 0
        at=${at%/*}
        at=${at:-/}
    done
)

# ---- what runs as the owner of a home, so that root follows no link there

# PATH is surely not there. In a home on NFS root may not look.
absent() {
    [ ! -e "$1" ] || return 1
    up=${1%/*}
    while [ -n "$up" ] && [ ! -e "$up" ]; do up=${up%/*}; done
    (cd "${up:-/}") 2>/dev/null
}

# Prints each key of standard input: its line, whether it opens a session from
# anywhere, its type and itself. As sshd does, it looks for the key at the start
# of the line, else behind the options, which may have spaces in quotes. It skips
# these characters in a key, and a line ends for it at a NUL. Up to OpenSSH 7.6 a
# type has a short name too.
key_lines() {
    tr -d '\r\v\f' | tr '\000' '\001' | awk '
        function short(s) { return tolower(s) ~ /^(rsa|dsa|ed25519)[ \t]+[a-z0-9+\/]+=*([ \t]|$)/ }
        function key(s) { return short(s) || s ~ /^(ssh-|ecdsa-|sk-)[-a-z0-9@.]*[ \t]+[A-Za-z0-9+\/]+=*([ \t]|$)/ }
        {
            sub(/\001.*/, "")
            s = $0; sub(/^[ \t]+/, "", s); plain = 1
            if (s == "" || s ~ /^#/) next
            if (!key(s)) {
                quoted = 0
                for (i = 1; i <= length(s); i++) {
                    c = substr(s, i, 1)
                    if (c == "\\" && substr(s, i + 1, 1) == "\"") i++
                    else if (c == "\"") quoted = !quoted
                    else if (!quoted && (c == " " || c == "\t")) break
                }
                options = "," tolower(substr(s, 1, i - 1)) ","
                if (options ~ /,(command|from|expiry-time|principals)=|,(restrict|no-pty|cert-authority),/) plain = 0
                s = substr(s, i); sub(/^[ \t]+/, "", s)
                if (!key(s)) next
            }
            split(s, field, /[ \t]+/)
            if (field[1] == "ssh-dss" || short(s)) plain = 0
            print NR, plain, field[1], field[2]
        }'
}

# look PATH UID HOME SUM...: the sum of the file, then "wanted LINE" for a key with
# one of the sums, "way" for another one that opens a session, "other" for the rest.
# NOTHING: there is no file, or a FIFO or a folder, which sshd does not read.
look() {
    path=$1 uid=$2 home=$3
    shift 3
    ! absent "$path" || return $NOTHING
    [ ! -e "$path" ] || [ -f "$path" ] || return $NOTHING
    cat -- "$path" >/dev/null || return $UNREADABLE
    way=way
    tight "$(readlink -f -- "$path")" "$uid" "$(readlink -f -- "$home")" || way=other
    sum <"$path"
    key_lines <"$path" | while read -r line plain _ blob; do
        got=$(printf %s "$blob" | base64 -d 2>/dev/null | sum)
        case " $* " in
        *" $got "*) echo "wanted $line" ;;
        *) [ "$plain" = 1 ] && echo $way || echo other ;;
        esac
    done
}

# The file PATH leads to, and the names beside it. The ones made here begin with
# a dot and end in ~, so nothing takes them for the file.
names() {
    path=$(readlink -f -- "$1") && [ -n "$path" ] || return 1
    # The answer is a line with tabs.
    case $path in *[$TAB$NL]*) echo "a folder has a tab or a line break in its name" >&2; return 1 ;; esac
    new=${path%/*}/.${path##*/}.platypus-new~
    copy=${path%/*}/.${path##*/}.platypus-$2~
}

# swap SUM COMMAND...: replaces $path, whose sum is SUM, with what COMMAND makes of it.
swap() {
    was=$1
    shift
    owner=$(stat -c '%u %g' "$path") && mode=$(stat -c %a "$path") || return $UNREADABLE
    rm -f "$new"
    # A copy first: it brings the rights, the ACL and the SELinux label along.
    cp -a -- "$path" "$new" && chmod u+w "$new" && "$@" <"$path" >"$new" || return 1
    # Not every program says that the disk is full.
    now=$(sum <"$new")
    [ "$now" = "$("$@" <"$path" | sum)" ] || { echo "the new file could not be written in full" >&2; return 1; }
    [ $((0$mode & 0200)) != 0 ] || chmod "$mode" "$new" || return 1
    if [ -n "$copy" ]; then
        # One of another change must stay, so it is not this one's to remove.
        [ ! -e "$copy" ] || { copy=; echo "changed twice in a second" >&2; return 1; }
        cp -a -- "$path" "$copy" && [ "$(sum <"$copy")" = "$was" ] ||
            { echo "the copy could not be written in full" >&2; return 1; }
    fi
    sync "$new" ${copy:+"$copy"} 2>/dev/null
    [ "$(sum <"$path")" = "$was" ] || return $CHANGED
    mv -f -- "$new" "$path" || return 1
    report "$now" "${owner% *}" "${owner#* }" "$copy"
}

# without EXPRESSION...: standard input without some of its lines.
without() { sed "$@"; }

with_keys() {
    cat
    [ -z "$(tail -c 1 "$path")" ] || echo
    printf '%s\n' "$@"
}

copied() { cat -- "$from"; }

# drop PATH STAMP SUM LINE..., put PATH STAMP SUM KEY... and back PATH COPY SUM
# change a file; make PATH MODE KEY... begins one.
change() {
    verb=$1
    names "$2" "$3" || return $UNREADABLE
    was=$4
    # Without it, two failures to read would look like the same content.
    [ -n "$was" ] && [ -f "$path" ] && cat -- "$path" >/dev/null || return $UNREADABLE
    case $verb in
    drop)
        shift 4
        for line; do
            set -- "$@" -e "${line}d"
            shift
        done
        swap "$was" without "$@"
        ;;
    put)
        shift 4
        swap "$was" with_keys "$@"
        ;;
    back)
        from=$3 copy=
        # Only a copy made here, as its name came from what ran as the user.
        case $from in "${path%/*}/.${path##*/}.platypus-"*~) ;; *) return $UNREADABLE ;; esac
        [ "$(sum <"$path")" = "$was" ] || return $CHANGED
        swap "$was" copied
        ;;
    esac
    code=$?
    # The copy goes too: without a new file there is nothing to go back from.
    [ $code = 0 ] || { rm -f "$new"; [ -z "$copy" ] || [ $verb = back ] || rm -f "$copy"; }
    return $code
}

make() {
    path=$1 mode=$2
    shift 2
    dir=${path%/*} new=${path%/*}/.${path##*/}.platypus-new~
    [ -d "$dir" ] || mkdir -m 700 -- "$dir" || return 1
    printf '%s\n' "$@" >"$new" && [ "$(sum <"$new")" = "$(printf '%s\n' "$@" | sum)" ] && chmod "$mode" "$new" &&
        # A link, not a rename: it fails if there is a file by now.
        ln "$new" "$path" || { rm -f "$new"; return 1; }
    now=$(sum <"$path")
    rm -f "$new"
    report "$now" "$(id -u)" "$(id -g)"
}

# ---- what root does

entry_of() { getent "$1" "$2" 2>/dev/null || name=$2 awk -F: '$1 == ENVIRON["name"]' "/etc/$1" 2>/dev/null; }

account() {
    IFS=: read -r user _ uid gid _ home shell <<END
$1
END
    [ "$home" != / ] || home=
}

# as_owner COMMAND...: a function of this script, run as $user. setpriv leaves no
# trace in the log of sign-ins; busybox has only su, which takes an argument that
# begins with a dash for its own. The user can halt what runs as them, so it has
# an end, and it does not get the lock.
# shellcheck disable=SC2016 # for the other shell
as_owner() {
    set -- 'script=$1; shift; eval "$script"' platypus-keys "$script" "$@"
    if [ -n "$setpriv" ]; then
        timeout -s KILL $PATIENCE setpriv --reuid "$uid" --regid "$gid" --init-groups sh -c "$@"
    else
        code=$1
        shift
        timeout -s KILL $PATIENCE su -s /bin/sh "$user" -c "$code" "$@"
    fi </dev/null 9>&-
}

# Only root can change what is on the way to PATH, or where it leads. A link of
# somebody else could lead to any file of root, so only root itself may have one.
roots() {
    real=$(readlink -f -- "$1" 2>/dev/null) && [ -n "$real" ] || return 1
    [ "$uid" = 0 ] || [ "$real" = "$1" ] || return 1
    for on_way in "$1" "$real"; do
        [ -e "$on_way" ] || on_way=${on_way%/*}
        tight "$on_way" 0 / || return 1
    done
}

# at PATH COMMAND...: as root where roots PATH, else as the user.
at() {
    where=$1
    shift
    if roots "$where"; then
        "$@"
    elif [ "$uid" = 0 ]; then
        # Reading does no harm.
        case $1 in change | make) echo "others than root can change it" >&2; return 1 ;; esac
        "$@"
    else
        as_owner "$@"
    fi
}

sshd=$(command -v sshd)
setting() { printf '%s\n' "$settings" | sed -n "s/^$1 //p"; }

# config_of FILE PLACE DEPTH: the lines of sshd_config with its includes: setting,
# PLACE, words, with tabs between them. PLACE is 1 where a Match asks for more than
# who signs in, such as the address: sshd -T cannot say what holds then.
config_of() (
    [ -r "$1" ] && [ "$3" -lt 16 ] || { report unread 1; exit; }
    depth=$(($3 + 1))
    awk -v outer="$2" '
        function words(s,    n, w, q, c, d, i, some) {
            for (i = 1; i <= length(s); i++) {
                c = substr(s, i, 1); d = substr(s, i + 1, 1)
                if (c == "\\" && (d == "\\" || d == "\"" || d == "\047" || (d == " " && q == ""))) { w = w d; some = 1; i++ }
                else if (q != "") { if (c == q) q = ""; else w = w c }
                else if (c == "\"" || c == "\047") { q = c; some = 1 }
                else if (c == " " || c == "\t") { if (some) word[++n] = w; w = ""; some = 0 }
                else if (c == "#" && !some) break
                else { w = w c; some = 1 }
            }
            if (some) word[++n] = w
            return n + 0
        }
        BEGIN { place = outer }
        {
            gsub(/[\r\f]/, ""); s = $0; sub(/^[ \t]+/, "", s)
            if (s == "" || s ~ /^#/ || !match(s, /^[^ \t="]+/)) next
            name = tolower(substr(s, 1, RLENGTH)); s = substr(s, RLENGTH + 1)
            sub(/^[ \t]*=?[ \t]*/, "", s); n = words(s)
            if (name == "match") {
                place = outer
                for (i = 1; i <= n; i += 2) {
                    c = tolower(word[i])
                    if (c ~ /=/ || c == "all") i--
                    if (c !~ /^((invalid-)?user|group)(=|$)/ && c != "all") place = 1
                }
                next
            }
            out = name "\t" place
            for (i = 1; i <= n; i++) out = out "\t" word[i]
            print out
        }' "$1" | while IFS= read -r line; do
        case $line in "include$TAB"*) ;; *) printf '%s\n' "$line"; continue ;; esac
        IFS=$TAB
        set -- $line
        inside=$2
        shift 2
        for pattern; do
            case $pattern in /*) ;; *) pattern=${CONFIG%/*}/$pattern ;; esac
            IFS=
            set +f
            for file in $pattern; do
                set -f
                [ ! -e "$file" ] || config_of "$file" "$inside" $depth
            done
            set -f
        done
    done
)

CONFIG=${PLATYPUS_SSHD_CONFIG:-/etc/ssh/sshd_config}
[ -e "$CONFIG" ] || CONFIG=/usr/etc/ssh/sshd_config
config=
# by_place SETTING: it depends on more than who signs in.
by_place() { printf '%s\n' "$config" | grep -q "^\($1\|unread\)${TAB}1"; }

# The words of an AuthorizedKeysFile, a line each. sshd -T puts no quotes around one
# with a space, so they are looked up in sshd_config.
key_patterns() {
    printf '%s\n' "$config" | value=$1 awk -F '\t' '
        $1 == "authorizedkeysfile" {
            s = $3
            for (i = 4; i <= NF; i++) s = s " " $i
            if ($0 ~ / /) spaced = 1
            if (s != ENVIRON["value"]) next
            for (i = 3; i <= NF; i++) print $i
            found = 1; exit
        }
        END {
            if (found) exit
            if (spaced) print "?" # and still what it may mean
            n = split(ENVIRON["value"], w, " ")
            for (i = 1; i <= n; i++) print w[i]
        }'
}

# The settings of sshd for $user, and the files it reads their keys from.
# $known_files is empty if it did not say.
ask_sshd() {
    settings=
    # Newer ones write PermitRootLogin, older ones permitrootlogin.
    [ -z "$sshd" ] || settings=$("$sshd" -T -C "user=$user,host=localhost,addr=127.0.0.1" 2>/dev/null |
        awk '{ print tolower($1) substr($0, length($1) + 1) }')
    files=
    patterns=$(setting authorizedkeysfile)
    known_files=$patterns
    [ -n "$patterns" ] || patterns='.ssh/authorized_keys .ssh/authorized_keys2'
    IFS=$NL
    for pattern in $(key_patterns "$patterns"); do
        [ "$pattern" != '?' ] || { known_files=; continue; }
        [ "$pattern" != none ] || continue
        out=
        while :; do
            case $pattern in
            *%*) ;;
            *) break ;;
            esac
            out=$out${pattern%%\%*}
            pattern=${pattern#*%}
            case $pattern in
            %*) out=$out% ;;
            h*) out=$out$home ;;
            u*) out=$out$user ;;
            U*) out=$out$uid ;;
            esac
            pattern=${pattern#?}
        done
        out=$out$pattern
        case $out in
        /*) ;;
        *) out=$home/$out ;;
        esac
        files=$files$out$NL
    done
    IFS=$OLD_IFS
}

# listed SETTING NAME...: whether one of the names fits a pattern of the setting.
# A pattern that also names a host does not count.
listed() {
    patterns=$(setting "$1")
    shift
    for pattern in $patterns; do
        for name; do
            # shellcheck disable=SC2254 # a pattern
            case $name in $pattern) return 0 ;; esac
        done
    done
    return 1
}

# Whether sshd surely lets $user in who has one of $ways: key, password.
may_sign_in() {
    [ -n "$settings" ] && [ -n "$ways" ] && [ -z "$unsure" ] || return 1
    case $shell in */nologin | */false) return 1 ;; esac
    [ -x "${shell:-/bin/sh}" ] || return 1
    groups=$(id -Gn "$user" 2>/dev/null)
    # Whom DenyUsers names with a host is not surely let in.
    case " $(setting denyusers | tr '\n' ' ') " in *" $user@"* | *'*@'*) return 1 ;; esac
    case $(setting '\(allow\|deny\)\(users\|groups\)') in *!*) return 1 ;; esac
    ! listed denyusers "$user" && ! listed denygroups $groups || return 1
    [ -z "$(setting allowusers)" ] || listed allowusers "$user" || return 1
    [ -z "$(setting allowgroups)" ] || listed allowgroups $groups || return 1
    case $(setting authenticationmethods) in '' | any) ;; *) return 1 ;; esac
    secret=$(entry_of shadow "$user")
    expires=$(echo "$secret" | cut -d: -f8)
    [ -z "$expires" ] || [ "$expires" -gt $(($(date +%s) / 86400)) ] || return 1
    root=yes
    [ "$uid" != 0 ] || root=$(setting permitrootlogin)
    case $ways in *key*)
        case $root in yes | without-password | prohibit-password)
            [ "$(setting pubkeyauthentication)" != yes ] || return 0
            ;;
        esac
        ;;
    esac
    case $(echo "$secret" | cut -d: -f2) in '$'*) ;; *) return 1 ;; esac
    [ "$root" = yes ] || return 1
    [ "$(setting passwordauthentication)" = yes ] ||
        [ "$(setting kbdinteractiveauthentication)$(setting challengeresponseauthentication)$(setting usepam)" = yesyes ]
}

# Whether $user, whose $groups may_sign_in found, can become root.
becomes_root() {
    [ "$uid" != 0 ] || return 0
    case " $groups " in *' sudo '* | *' wheel '* | *' admin '*) return 0 ;; esac
    return 1
}

# The accounts, with those that only their home is known of, as from LDAP:
# /home/ada or /home/example.com/ada.
accounts() {
    {
        getent passwd 2>/dev/null || cat /etc/passwd
        set +f
        { stat -c %U /home/*; stat -c %U /home/*/*/.ssh; } 2>/dev/null | sort -u | while read -r name; do getent passwd "$name" 2>/dev/null; done
        set -f
    } | awk -F: '!seen[$1]++'
}

real_name() { readlink -f -- "$1" 2>/dev/null || printf '%s\n' "$1"; }

# changed COUNT CODE: reports what a change answered, which is in $said.
changed() {
    [ "$2" = 0 ] || kept=$kept$(real_name "$file")$NL
    case $2 in
    0) ;;
    $CHANGED) report failed changed_since "$user" "$file"; return ;;
    *) report failed not_writable "$user" "$file" "$(printf %s "$said" | tail -n 1 | tr '\t' ' ')"; return ;;
    esac
    # These may be the words of the user, so root takes no path to change from them.
    IFS=$TAB read -r now owner group copy <<END
$(printf '%s\n' "$said" | tail -n 1)
END
    path=$(readlink -f -- "$file" 2>/dev/null)
    # Where the user replaced a file of root it is theirs now. Root gives it back
    # only in a folder of theirs, which cannot be swapped under it.
    (cd -P -- "${path%/*}" && [ "$(stat -c %u .)" = "$uid" ] && [ "$uid" != 0 ] || exit
        [ "$(stat -c %g "${path##*/}")" = "$group" ] || chgrp -h "$group" "${path##*/}"
        [ "$owner" != 0 ] || chown -h 0 "${path##*/}") 2>/dev/null
    report file "$user" "$file" "$1" "$copy" "$now"
}

add() {
    entry=$(entry_of passwd "$1")
    [ -n "$entry" ] || { report failed no_user "$1" "" ""; return; }
    account "$entry"
    shift
    ask_sshd
    IFS=$NL
    set -- $files "" "$@"
    IFS=$OLD_IFS
    file=$1
    [ -n "$file" ] || { report failed no_key_file "$user" "" ""; return; }
    known=
    while [ -n "$1" ]; do
        absent "$1" || known=$known$(at "$1" everything "$1" 2>/dev/null)$NL
        shift
    done
    shift
    for key; do
        blob=$(printf '%s\n' "$key" | key_lines | cut -d' ' -f4)
        shift
        case $NL$known in
        *"$NL$blob$NL"*) report there "$user" "$file" ;;
        *) set -- "$@" "$key" ;;
        esac
    done
    [ $# -gt 0 ] || return 0
    if absent "$file" || ! at "$file" there "$file"; then
        begun=$file
        [ -d "${file%/*}" ] || begun=${file%/*}
        # sshd reads it as the user, also where only root may write.
        mode=600
        [ "$uid" = 0 ] || ! roots "$file" || mode=644
        said=$(at "$file" make "$file" $mode "$@" 2>&1)
        code=$?
        ! have restorecon || [ $code != 0 ] || restorecon -R "$begun" 2>/dev/null
    else
        said=$(at "$file" change put "$file" "$stamp" "$(at "$file" read_sum "$file")" "$@" 2>&1)
        code=$?
    fi
    changed $# $code
}

everything() { key_lines <"$1" | cut -d' ' -f4; }
read_sum() { sum <"$1"; }
there() { [ -e "$1" ]; }

# not_seen SETTING: sshd may take keys by it that nobody looked at. Only its name is
# told, as a command may hold a secret.
not_seen() { case $NL$unseen in *"$NL$1$NL"*) ;; *) unseen=$unseen$1$NL ;; esac; }

remove() {
    how=$1
    shift
    found='' in='' others='' last='' unseen='' shared='' unread='' kept='' unsure=''
    if [ -n "$sshd" ]; then
        config=$(config_of "$CONFIG" 0 0)
        ! by_place '[a-z]*authentication\|permitrootlogin\|authenticationmethods\|authorizedkeysfile\|\(allow\|deny\)\(users\|groups\)' || unsure=yes
        for source in authorizedkeysfile authorizedkeyscommand trustedusercakeys; do
            ! by_place $source || not_seen $source
        done
    fi
    IFS=$NL
    for entry in $(accounts); do
        IFS=$OLD_IFS
        account "$entry"
        ask_sshd
        ways=password mine=
        IFS=$NL
        for file in $files; do
            IFS=$OLD_IFS
            ! absent "$file" || continue
            seen=$(at "$file" look "$file" "$uid" "$home" "$@" 2>/dev/null)
            code=$?
            [ $code != $NOTHING ] || continue
            if [ $code != 0 ]; then
                # sshd cannot read it as the user either, until they change its mode.
                seen=$(user=root uid=0 gid=0; as_owner look "$file" 0 "$home" "$@" 2>/dev/null)
                case $?$seen in
                0*"${NL}wanted "*) ;;
                0* | $NOTHING*) continue ;;
                esac
                unread=$unread$user$TAB$file$NL
                kept=$kept$(real_name "$file")$NL
                continue
            fi
            case $seen in *"${NL}way"*) ways="$ways key" ;; esac
            lines=$(printf '%s\n' "$seen" | sed -n 's/^wanted //p' | tr '\n' ' ')
            [ -n "$lines" ] || continue
            # Accounts may share a file.
            real=$(real_name "$file")
            mine=$mine$user$TAB$real$NL
            case $NL$shared in *"$NL$real$NL"*) continue ;; esac
            shared=$shared$real$NL
            found="$found$entry$TAB$file$TAB${seen%%"$NL"*}$TAB$lines$NL"
        done
        [ "$ways" != password ] || last=$last$mine
        if may_sign_in; then
            others=yes
            ! becomes_root || in=yes
        fi
        # Then the files are only those that it reads when nothing is set.
        [ -z "$sshd" ] || [ -n "$known_files" ] || not_seen authorizedkeysfile
        for source in authorizedkeyscommand trustedusercakeys; do
            case $(setting $source) in none | '') ;; *) not_seen $source ;; esac
        done
        IFS=$NL
    done
    for line in $unseen; do report unseen "$line"; done
    if [ -n "$found" ] && [ -z "$in" ] && [ "$how" = ask ] && { [ -n "$sshd" ] || have dropbear; }; then
        for line in $found; do report ask "${line%%:*}" "$(echo "$line" | cut -f2)" ${others:+no_admin}; done
        found='' last=''
    fi
    for line in $unread; do report failed not_writable "${line%%"$TAB"*}" "${line#*"$TAB"}" "the user cannot read it"; done
    for line in $found; do
        IFS=$OLD_IFS
        account "$(echo "$line" | cut -f1)"
        file=$(echo "$line" | cut -f2)
        was=$(echo "$line" | cut -f3)
        lines=$(echo "$line" | cut -f4)
        said=$(at "$file" change drop "$file" "$stamp" "$was" $lines 2>&1)
        code=$? # before the next $(): bash would take the status of that
        changed "$(echo $lines | wc -w)" $code
        IFS=$NL
    done
    # Whose key stayed after all still has one.
    for line in $last; do
        case $NL$kept in *"$NL${line#*"$TAB"}$NL"*) unread=$unread$line$NL ;; esac
    done
    for user in $(printf '%s\n' "$last" | cut -f1 | sort -u); do
        case $NL$unread in *"$NL$user$TAB"*) ;; *) report last "$user" ;; esac
    done
    IFS=$OLD_IFS
}

restore() {
    while [ $# -ge 4 ]; do
        file=$2
        account "$(entry_of passwd "$1")"
        if [ -z "$user" ]; then
            report failed no_user "$1" "$2" ""
        else
            said=$(at "$file" change back "$file" "$3" "$4" 2>&1)
            code=$?
            changed 0 $code
        fi
        shift 4
    done
}

OLD_IFS=$IFS kept=
verb=$1
shift
case $verb in
look | change | make | everything | read_sum | there) "$verb" "$@" ;;
add | remove | restore)
    [ "$(id -u)" = 0 ] || exit $NOT_ROOT
    for tool in awk base64 sha256sum stat readlink flock timeout; do have $tool || { echo "$tool is missing" >&2; exit $NO_TOOL; }; done
    # An old busybox wants -t before the seconds.
    timeout -s KILL $PATIENCE true || { echo "timeout is too old" >&2; exit $NO_TOOL; }
    exec 9>"${PLATYPUS_KEYS_LOCK:-/run/platypus-ssh-keys.lock}"
    flock -n 9 || exit $BUSY
    setpriv=
    ! setpriv --reuid 0 --regid 0 --clear-groups true 2>/dev/null || setpriv=yes
    stamp=$(date +%Y%m%d-%H%M%S)
    "$verb" "$@"
    ;;
esac
