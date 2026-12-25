# Looks for a text in the logs of a host and prints the entries that have it,
# the newest first. The first line of the standard input is the text, and the
# search ends when that input is closed.
#
#   $1  journal, file or container
#   $2  what of it: a service or "", a path, a name
#   $3  $4  from and until, in seconds since 1970
#   $5  how many entries
#   $6  how many seconds
#   $7  how many bytes of files
#   $8  1 if the server masks secrets
#
# What it prints about the search begins with the byte 1, a letter and the
# value: E an entry follows (cut, or its middle cut), F a file with the entries
# after it, G a file that cannot be read here, A and Z the first and last line
# with a time of what was read, M there are older entries (entries: too many,
# bytes: too long), B not all was read, T time is over, R what
# reads failed, D a runtime of containers with the entries after it, O the time
# zone, ! why there is nothing to search, X the end.
note() { printf '\001%s\n' "$*"; }
fail() { note "!$1"; exit 0; }

# end_all ends the processes of a session: timeout makes a group of its own, so
# that the end of one group is not enough. The first is the one that starts more.
end_all() {
    kill "$1"
    for stat in /proc/[0-9]*/stat; do
        read -r line <"$stat" || continue
        # After the name, which can have blanks: state, parent, group, session.
        # shellcheck disable=SC2086
        set -- "$1" ${line##*) }
        [ "$5" != "$1" ] || { pid=${stat#/proc/}; kill "${pid%/stat}"; }
    done
}

if [ "$1" != run ]; then
    IFS= read -r text || exit 0
    export text
    command -v setsid >/dev/null || fail no_tool
    low="nice -n 19"
    command -v ionice >/dev/null && ionice -c 3 true 2>/dev/null && low="$low ionice -c 3"
    # What runs in the background has no standard input.
    exec 3<&0
    setsid $low sh -c "$script" platypus-logs run "$@" 3<&- &
    group=$!
    # Its output is closed: whoever reads that waits until all of them end.
    # What it kills first wakes the wait below, which must not stop it then.
    (while read -r _; do :; done; trap '' TERM; end_all "$group") <&3 >/dev/null 2>&1 &
    watch=$!
    wait "$group"
    kill "$watch" 2>/dev/null
    exit 0
fi

shift
what=$2 since=$3 until=$4 most=$5 seconds=$6 bytes=$7 masked=$8
end=$(($(date +%s) + seconds))
export most LC_ALL=C

# The text is compared, never used as a pattern. An entry goes on with the
# lines that do not begin a new one, such as those of a stack trace.
entries='
function begins(line) {
    if (kind == "journal") return line ~ /^[0-9]/
    if (kind == "container") return rest !~ /^[ \t]/
    if (line ~ /^[ \t]/) return !timed
    if (substr(line, 1, 200) ~ /[0-9][0-9]:[0-9][0-9]:[0-9][0-9]|^[0-9]+\.[0-9]+ /) { timed = 1; at = line; return 1 }
    return !timed || line ~ /^\{/
}
# out is what is printed of an entry. If secrets are masked, that is all up to
# the text and some more: the server masks it as a whole, then cuts it.
function out(e,   how, p) {
    how = middle ? "middle" : ""
    if (length(e) > 8000) {
        p = index(tolower(e), text) + length(text)
        if (masked) { if (length(e) > p + 8000) { how = "cut"; e = substr(e, 1, p + 8000) } }
        else if (p > 8000) { how = "middle"; e = substr(e, 1, 300) gap substr(e, p - length(text) - 200, 7600) }
        else { if (!middle) how = "cut"; e = substr(e, 1, 8000) }
    }
    gsub(/\001/, "", e)
    return "\001E" how "\n" e
}
# finish keeps the last entries, within room bytes. gone of them are not kept,
# and full says why. The places are used again: the awk of BusyBox does not free
# what is deleted.
function finish(   e) {
    if (!hit) return
    n++
    if (kind == "journal" && (n > most || size > room)) { full = n > most ? "entries" : "bytes"; return }
    e = out(entry)
    size += length(e)
    if (kind == "journal") { print e; fflush(); return }
    while (n - gone > most || size > room) {
        full = n - gone > most ? "entries" : "bytes"
        gone++
        size -= length(kept[gone % most])
        kept[gone % most] = ""
    }
    kept[n % most] = e
}
# more_of takes the next piece of an entry. Until the text comes, only its start
# and what is just before the piece are kept, or all of it if secrets are masked.
# What is too long for that is lost, and nothing says so: that would tell that
# the text is there, perhaps in a secret.
function more_of(piece,   from) {
    if (hit) { if (length(entry) < (masked ? 81920 : 65536)) entry = entry piece; return }
    if (masked && length(entry) > 65536) { lost = 1; entry = "" }
    if (lost) return
    if (!masked && length(entry) > 8000) { entry = substr(entry, 1, 300) gap substr(entry, length(entry) - 3999); middle = 1 }
    from = length(entry) - length(text) + 2
    entry = entry piece
    if (index(tolower(substr(entry, from > 1 ? from : 1)), text)) hit = 1
}
# of_key: the line is of a private key, which can be an entry for each line. The
# journal is read backwards. In a part of a file the key can begin before it.
function of_key(line, new,   word) {
    if (key) {
        word = line
        sub(/[ \t\r]+$/, "", word)
        sub(/.*[ \t]/, "", word)
        if (word == "" || line ~ /(Proc-Type|DEK-Info):/) return 1
        if (word ~ /^[A-Za-z0-9+\/=]+$/ && (length(word) > 15 || word ~ /=$/)) return 1
        key = 0
    }
    if (index(line, "PRIVATE KEY-----") && index(line, kind == "journal" ? "-----END " : "-----BEGIN ")) key = 1
    return part && new && !timed && ++passed <= 250
}
BEGIN { text = tolower(ENVIRON["text"]); most = ENVIRON["most"] + 0; gap = " ... "; room = 4194304 }
/^\001T/ { over = substr($0, 3); next }
# The first line of a part of a file lacks its start, perhaps the name of a secret.
part && !started { started = length($0) < whole; next }
goes_on { goes_on = length($0) == whole; if (!drop) more_of($0); next }
{ goes_on = length($0) == whole; drop = 0 }
kind == "container" && !/^[0-9]+-[0-9]+-[0-9]+T/ { drop = 1; if ($0 != "") said = substr($0, 1, 300); next }
{
    rest = $0
    if (kind == "container") rest = substr($0, index($0, " ") + 1)
    new = begins($0)
    if (masked && of_key(rest, new)) { drop = 1; next }
    if (new || !masked && length(entry) > 65536) {
        finish()
        if (full && kind == "journal") exit
        hit = middle = lost = 0; entry = $0
        if (kind != "file") at = $0
        if (at != "" && first == "") first = at
    } else if (masked) { more_of("\n" rest); next }
    else entry = entry "\n" rest
    if (!hit && index(tolower(rest), text)) hit = 1
}
END {
    if (kind != "journal" || !full) finish()
    if (kind != "journal") for (i = n; i > gone; i--) print kept[i % most]
    if (full) print "\001M" full
    if (part) print "\001B"
    if (over == "" && !(kind == "journal" && full)) { over = 1; said = "not all of it could be read" }
    if (over == 124 || over == 137 || over == 143) print "\001T"
    else if (over + 0 && over != 141) print "\001R" said
    print "\001A" substr(first, 1, 300)
    print "\001Z" substr(at, 1, 300)
}'
# look runs "$@" for as long as there is time and looks through its output. fold
# cuts long lines: a line without an end must not take the memory of the host.
# That of BusyBox takes no more than 10000. The first skip - 1 bytes are left out.
whole=8192 part= skip=1
look() {
    left=$((end - $(date +%s)))
    if [ "$left" -le 0 ]; then note T; return 1; fi
    { timeout "$left" "$@"; printf '\n\001T%s\n' $?; } | tail -c "+$skip" | fold -b -w $whole | (
        ulimit -v 32768 2>/dev/null
        exec awk -v kind="$kind" -v part="$part" -v masked="$masked" -v whole=$whole "$entries"
    )
}

case $1 in
journal)
    command -v journalctl >/dev/null || fail no_journal
    kind=journal
    set -- journalctl --no-pager -a -r -o short-unix --since "@$since" --until "@$until"
    [ -z "$what" ] || set -- "$@" -u "$what"
    look "$@"
    ;;
container)
    kind=container found=
    from=$(date -u -d "@$since" +%Y-%m-%dT%H:%M:%SZ) to=$(date -u -d "@$until" +%Y-%m-%dT%H:%M:%SZ)
    for runtime in docker podman; do
        command -v $runtime >/dev/null || continue
        timeout 10 $runtime container inspect --format . "$what" >/dev/null 2>&1 || continue
        found=1
        note "D$runtime"
        look sh -c 'exec "$@" 2>&1' - $runtime logs --timestamps --since "$from" --until "$to" "$what"
    done
    [ -n "$found" ] || fail no_container
    ;;
file)
    kind=file
    [ -e "$what" ] || fail no_file
    [ -f "$what" ] || fail not_a_file
    [ -r "$what" ] || fail not_readable
    note "O$(unset TZ; date +%z)"
    # That awk takes ten times as long.
    slow=
    case $(readlink -f "$(command -v awk)") in */busybox) slow=1 bytes=$((bytes / 8)) ;; esac
    set -- "$what"
    for f in "$what"[.-][0-9]*; do
        [ ! -f "$f" ] || set -- "$@" "$f"
    done
    # A name with a line break is not one of a rotated file.
    ls -tL -- "$@" | while IFS= read -r f; do
        case $f in "$what"*) ;; *) continue ;; esac
        changed=$(stat -L -c %Y -- "$f") && [ "$changed" -ge "$since" ] || continue
        if [ "$bytes" -le 0 ]; then note B; break; fi
        note "F$f"
        took=$(stat -L -c %s -- "$f") size=$took
        case $f in
        *.gz)
            # Read from its start to its end, as its last part alone cannot be
            # read. To hold that part would take as much memory.
            took=$((took * 10)) size=0
            [ -z "$slow" ] || size=$(timeout "$((seconds / 2))" gzip -dc -- "$f" | wc -c) ;;
        *.xz | *.zst | *.bz2) note G; continue ;;
        esac
        from=1 part= skip=1
        [ "$size" -le "$bytes" ] || { from=$((size - bytes + 1)) part=1; }
        case $f in
        *.gz) skip=$from; look gzip -dc -- "$f" ;;
        *) look tail -c "+$from" -- "$f" ;;
        esac || break
        bytes=$((bytes - took))
    done
    ;;
esac
note X
