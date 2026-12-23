package storage

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
)

// historyWindow is how many commands of a file are compared with the
// stored ones before the first of them is written. A collection page has
// up to 500.
const historyWindow = 2000

// HistoryRecorder stores one collection of a host's command history. A
// shell that reached its size limit drops the oldest lines of its file, so
// a command is recognised by its place in the sequence and not by its
// position in the file, which moves (#572). EntryIndex of a stored entry is
// therefore its position counted from the first collection.
type HistoryRecorder struct {
	repo              *CommandHistoryRepo
	hostID, projectID string
	nowUnix           int64

	// file is where the entries that Add gets are from, nil before the
	// first; window are those of it that are not written yet.
	file   *historyFile
	path   string
	window []*CommandHistoryEntry
}

// Recorder starts a collection at nowUnix.
func (r *CommandHistoryRepo) Recorder(hostID, projectID string, nowUnix int64) *HistoryRecorder {
	return &HistoryRecorder{repo: r, hostID: hostID, projectID: projectID, nowUnix: nowUnix}
}

// Add records entries: a file's in their order, and one file after the
// other. Some are only written by a later Add or by Close.
func (h *HistoryRecorder) Add(ctx context.Context, entries []*CommandHistoryEntry) error {
	for _, e := range entries {
		if e.SourcePath == "" || e.Command == "" {
			continue
		}
		if e.SourcePath != h.path {
			if err := h.flush(ctx, true); err != nil {
				return err
			}
			h.file, h.path = nil, e.SourcePath
		}
		if h.window = append(h.window, e); len(h.window) == historyWindow {
			if err := h.flush(ctx, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// Close writes the rest. complete says that the last file was read to its
// end.
func (h *HistoryRecorder) Close(ctx context.Context, complete bool) error {
	return h.flush(ctx, complete)
}

func (h *HistoryRecorder) flush(ctx context.Context, complete bool) error {
	if len(h.window) == 0 {
		return nil
	}
	commands := make([]readCommand, len(h.window))
	for i, e := range h.window {
		commands[i] = newReadCommand(e)
	}
	if h.file == nil {
		stored, err := h.repo.storedFile(ctx, h.hostID, h.path)
		if err != nil {
			return err
		}
		h.file = newHistoryFile(stored, commands, complete)
	}
	var parts historyParts
	for i, e := range h.window {
		placed := *e
		placed.CommandHash = commands[i].token.hash
		stored, index := h.file.place(commands[i])
		placed.ID, placed.EntryIndex = stored.id, index
		switch {
		case stored.id == "":
			parts.added = append(parts.added, &placed)
		case stored.index == index && stored.token == commands[i].token && stored.username == e.Username && stored.shell == e.Shell:
			parts.same = append(parts.same, &placed)
		default:
			parts.changed = append(parts.changed, &placed)
		}
	}
	h.window = h.window[:0]
	_, err := h.repo.record(ctx, h.hostID, h.projectID, parts, h.nowUnix)
	return err
}

// historyToken is what two readings of one command have in common.
type historyToken struct {
	hash string
	// occurred is 0 when the shell stores no times.
	occurred int64
}

// readCommand is a command of the file as it is read now.
type readCommand struct {
	token historyToken
	// damaged is what an agent before sys-command-history-linux 1.1.1 made
	// of it, the same as token for most.
	damaged historyToken
}

func newReadCommand(e *CommandHistoryEntry) readCommand {
	c := readCommand{token: historyToken{commandHash(e.Command), max(e.OccurredAtUnix, 0)}}
	c.damaged = c.token
	if e.Shell == "zsh" {
		c.damaged.hash = commandHash(damagedZsh(e.Command))
	}
	return c
}

// is reports whether c is the stored command t.
func (c readCommand) is(t historyToken) bool { return t == c.token || t == c.damaged }

// damagedZsh is how a command with letters beyond ASCII was stored: zsh
// writes some bytes as 0x83 and the byte with a bit flipped, which was not
// undone, and what is no UTF-8 then became U+FFFD.
func damagedZsh(command string) string {
	raw := make([]byte, 0, len(command))
	for _, b := range []byte(command) {
		if b >= 0x83 && b <= 0xa2 {
			raw = append(raw, 0x83)
			b ^= 0x20
		}
		raw = append(raw, b)
	}
	return string([]rune(string(raw)))
}

// storedCommand is a stored entry of a file.
type storedCommand struct {
	id        string
	index     int64
	token     historyToken
	firstSeen int64

	username, shell string
}

// historyFile finds the stored entries of one file again while the file is
// read from its start.
type historyFile struct {
	stored []storedCommand
	// next is the index of the next new entry, above all stored ones.
	next int64
	// at is the stored entry that comes next as long as the file goes on
	// like the stored sequence.
	at int
	// loose, when it does not, has what is left by token. What is found
	// there moves to the end, so that the stored sequence is again the
	// file's.
	loose map[historyToken][]storedCommand
}

// newHistoryFile: stored are the entries of the file by index, start is how
// it begins now, or all of it when complete.
func newHistoryFile(stored []storedCommand, start []readCommand, complete bool) *historyFile {
	f := &historyFile{stored: stored}
	if n := len(stored); n > 0 {
		f.next = stored[n-1].index + 1
	}
	first := 0
	if complete {
		// Only what is at its start may be missing.
		first = max(0, len(stored)-len(start))
	}
	f.at = first
	for ; f.at < len(stored); f.at++ {
		if continues(stored[f.at:], start) {
			break
		}
	}
	// A short overlap can be chance, when commands were removed from the
	// middle of the file for example. Then most of start is stored.
	overlap := min(len(start), len(stored)-f.at)
	if left := f.unused(0); overlap*2 < countIn(left, start) {
		f.loose = left
	}
	return f
}

// continues reports whether start is stored as far as both go.
func continues(stored []storedCommand, start []readCommand) bool {
	for i := range min(len(stored), len(start)) {
		if !start[i].is(stored[i].token) {
			return false
		}
	}
	return true
}

// unused are the stored entries from i on by token, the one that was seen
// first at the front: of the copies an older release made of a command,
// that is the original.
func (f *historyFile) unused(i int) map[historyToken][]storedCommand {
	left := slices.Clone(f.stored[i:])
	slices.SortStableFunc(left, func(a, b storedCommand) int { return cmp.Compare(a.firstSeen, b.firstSeen) })
	out := make(map[historyToken][]storedCommand, len(left))
	for _, c := range left {
		out[c.token] = append(out[c.token], c)
	}
	return out
}

// countIn counts the commands that are in stored, each entry once.
func countIn(stored map[historyToken][]storedCommand, commands []readCommand) int {
	used := map[historyToken]int{}
	n := 0
	for _, c := range commands {
		for _, t := range []historyToken{c.token, c.damaged} {
			if used[t] < len(stored[t]) {
				used[t]++
				n++
				break
			}
		}
	}
	return n
}

// place returns the stored entry that the file's next command is, without
// an id when it is new, and the index it has now.
func (f *historyFile) place(c readCommand) (found storedCommand, index int64) {
	if f.loose == nil && f.at < len(f.stored) {
		if s := f.stored[f.at]; c.is(s.token) {
			f.at++
			return s, s.index
		}
		f.loose = f.unused(f.at)
	}
	for _, t := range []historyToken{c.token, c.damaged} {
		if left := f.loose[t]; len(left) > 0 {
			found, f.loose[t] = left[0], left[1:]
			break
		}
	}
	index = f.next
	f.next++
	return found, index
}

// storedFile returns the stored entries of a host's file by index.
func (r *CommandHistoryRepo) storedFile(ctx context.Context, hostID, path string) ([]storedCommand, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, entry_index, command_hash, occurred_at_unix, first_seen_at_unix, username, shell
		  FROM host_command_history WHERE host_id = ? AND source_path = ?
		 ORDER BY entry_index, first_seen_at_unix, id`, hostID, path)
	if err != nil {
		return nil, fmt.Errorf("host_command_history: stored file: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []storedCommand
	for rows.Next() {
		var c storedCommand
		if err := rows.Scan(&c.id, &c.index, &c.token.hash, &c.token.occurred, &c.firstSeen, &c.username, &c.shell); err != nil {
			return nil, fmt.Errorf("host_command_history: stored file: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// historyParts are the entries of a collection by what is to be written.
// Those that are stored, same and changed, have their id.
type historyParts struct {
	// same differ from the stored entry in the line number at most.
	same, changed, added []*CommandHistoryEntry
}

// record writes entries and returns how many.
func (r *CommandHistoryRepo) record(
	ctx context.Context, hostID, projectID string, parts historyParts, nowUnix int64,
) (int, error) {
	if hostID == "" || projectID == "" {
		return 0, errors.New("host_command_history: host_id + project_id required")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("host_command_history: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	rows, total := historyRows(hostID, projectID, parts.same, nowUnix)
	for chunk := range slices.Chunk(rows, historyChunk) {
		n, err := touchHistory(ctx, tx, chunk, nowUnix)
		if err != nil {
			return 0, err
		}
		if n < int64(len(chunk)) { // some were deleted since they were read
			parts.changed = append(parts.changed, parts.same...)
			break
		}
	}
	for _, part := range []struct {
		conflict string
		entries  []*CommandHistoryEntry
	}{{historyKnown, parts.changed}, {historyConflict, parts.added}} {
		rows, n := historyRows(hostID, projectID, part.entries, nowUnix)
		total += n
		if _, err := insertRows(ctx, tx, "host_command_history", historyCols, part.conflict, rows); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("host_command_history: commit: %w", err)
	}
	return total, nil
}
