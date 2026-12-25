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
#
# What it prints about the search begins with the byte 1, a letter and the
# value: E an entry follows (cut, or its middle cut), F a file with the entries after it, G a file that
# cannot be read here, A and Z the first and last line with a time of what was
# read, M there are older entries, B not all was read, T time is over, R what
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
what=$2 since=$3 until=$4 most=$5 bytes=$7
end=$(($(date +%s) + $6))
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
function show(e,   long, p) {
    if (length(e) > 8000) {
        p = index(tolower(e), text) + length(text)
        long = p <= 8000 ? "cut" : "middle"
        # The server masks a secret by its name, so it gets more of what is
        # before the text than it shows.
        e = p <= 8000 ? substr(e, 1, 8000) : substr(e, 1, 300) " ... " substr(e, p - length(text) - 4000, 7600)
    }
    gsub(/\001/, "", e)
    printf "\001E%s\n%s\n", long, e
    fflush()
}
function finish() {
    if (!hit) return
    n++
    if (kind != "journal") kept[n % most] = entry
    else if (n <= most) show(entry)
}
BEGIN { text = tolower(ENVIRON["text"]); most = ENVIRON["most"] + 0 }
/^\001T/ { over = substr($0, 3); next }
kind == "container" && !/^[0-9]+-[0-9]+-[0-9]+T/ { if ($0 != "") said = substr($0, 1, 300); next }
{
    size += length($0) + 1
    rest = $0
    if (kind == "container") rest = substr($0, index($0, " ") + 1)
    if (begins($0) || length(entry) > 65536) {
        finish()
        if (n > most && kind == "journal") exit
        hit = 0; entry = $0
        if (kind != "file") at = $0
        if (at != "" && first == "") first = at
    } else entry = entry "\n" rest
    if (!hit && index(tolower($0), text)) hit = 1
}
END {
    if (kind != "journal" || n <= most) finish()
    if (kind != "journal") for (i = n; i > 0 && i > n - most; i--) show(kept[i % most])
    if (n > most) print "\001M"
    if (kind == "file" && size >= limit) print "\001B"
    if (over == 124 || over == 137 || over == 143) print "\001T"
    else if (over + 0 && over != 141) print "\001R" said
    print "\001A" substr(first, 1, 300)
    print "\001Z" substr(at, 1, 300)
}'
# look runs "$@" for as long as there is time and looks through its output.
look() {
    left=$((end - $(date +%s)))
    if [ "$left" -le 0 ]; then note T; return 1; fi
    { timeout "$left" "$@"; printf '\n\001T%s\n' $?; } | (
        # A line without an end must not take the memory of the host.
        ulimit -v 524288 2>/dev/null
        exec awk -v kind="$kind" -v limit="${size:-0}" "$entries"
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
    case $(readlink -f "$(command -v awk)") in */busybox) bytes=$((bytes / 8)) ;; esac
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
        size=$bytes took=$(stat -L -c %s -- "$f")
        case $f in
        *.gz)
            took=$((took * 10))
            look sh -c 'gzip -dc -- "$1" | tail -c "$2"' - "$f" "$size" ;;
        *.xz | *.zst | *.bz2) note G; continue ;;
        *) look tail -c "$size" -- "$f" ;;
        esac || break
        bytes=$((bytes - took))
    done
    ;;
esac
note X
