package storage

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// What is known of a machine on the networks of a project's hosts. It
// is the first of these that applies.
const (
	// MachineAgent: its MAC is one of a host of the project.
	MachineAgent = "agent"
	// MachineExpected: someone knows what it is.
	MachineExpected = "expected"
	// MachineOnServer: its MAC is one of a host of another project. That is all
	// the project learns: not which host, or which project.
	MachineOnServer = "on_server"
	// MachineRouter: it passes packets on, or has the MAC of a virtual router.
	MachineRouter = "router"
	// MachineHostAddress: a host of the project has its address, but another
	// MAC. It may be that host, or one of another place.
	MachineHostAddress = "host_address"
	// MachineUnknown: none of them.
	MachineUnknown = "no_agent"
)

// MachineStates are all states, in that order.
var MachineStates = []string{MachineAgent, MachineExpected, MachineOnServer, MachineRouter, MachineHostAddress, MachineUnknown}

const (
	// MaxNetworkMachines is how many a project keeps; no more are added then.
	MaxNetworkMachines = 10_000
	// MaxMachineAddresses is how many of a machine are kept, the last seen.
	MaxMachineAddresses = 100
)

// NetworkMachine is a machine that hosts of a project saw, by its MAC.
type NetworkMachine struct {
	MAC            string
	Router         bool
	FirstSeenUnix  int64
	LastSeenUnix   int64
	LastHostID     string
	Expected       bool
	Note, MarkedBy string
	MarkedAtUnix   int64
	State          string
	// Addresses, the last seen first.
	Addresses []MachineAddress
}

// MachineAddress is an IP address that a machine answered for.
type MachineAddress struct {
	Address       string `json:"address"`
	FirstSeenUnix int64  `json:"first_seen_unix"`
	LastSeenUnix  int64  `json:"last_seen_unix"`
}

// lately is for how long before a machine was last seen its addresses count:
// one it had longer ago may have gone to a host since.
const lately = 24 * 60 * 60

// Lately are the addresses it had when it was last seen.
func (m *NetworkMachine) Lately() []string {
	var out []string
	for _, a := range m.Addresses {
		if a.LastSeenUnix >= m.LastSeenUnix-lately {
			out = append(out, a.Address)
		}
	}
	return out
}

// SeenMachine is a machine as a host just saw it.
type SeenMachine struct {
	MAC       string
	Router    bool
	SeenUnix  int64
	Addresses []MachineAddress
}

// NetworkMachinesRepo stores the machines a project knows from its hosts.
type NetworkMachinesRepo struct{ db *Pool }

func (db *DB) NetworkMachines() *NetworkMachinesRepo { return &NetworkMachinesRepo{db: db.Pool} }

// Record adds what a host saw and returns how many machines were left out,
// because the project has too many.
func (r *NetworkMachinesRepo) Record(ctx context.Context, projectID, hostID string, seen []SeenMachine) (leftOut int, err error) {
	err = inTx(ctx, r.db, func(tx *sql.Tx) error {
		stored, err := queryTxStrings(ctx, tx, `SELECT mac FROM network_machines WHERE project_id = ?`, projectID)
		if err != nil {
			return fmt.Errorf("network_machines: %w", err)
		}
		seen, leftOut = withRoom(stored, seen)
		var machines, addresses [][]any
		for _, m := range seen {
			machines = append(machines, []any{projectID, m.MAC, boolInt(m.Router), m.SeenUnix, m.SeenUnix, hostID})
			for _, a := range m.Addresses[:min(len(m.Addresses), MaxMachineAddresses)] {
				addresses = append(addresses, []any{projectID, m.MAC, a.Address, a.LastSeenUnix, a.LastSeenUnix})
			}
		}
		// A row that a slower host saw earlier must not go back in time.
		if _, err := insertRows(ctx, tx, "network_machines", "project_id, mac, router, first_seen_unix, last_seen_unix, last_host_id", `
			ON CONFLICT(project_id, mac) DO UPDATE SET
				router = CASE WHEN excluded.last_seen_unix >= network_machines.last_seen_unix THEN excluded.router ELSE network_machines.router END,
				last_host_id = CASE WHEN excluded.last_seen_unix >= network_machines.last_seen_unix THEN excluded.last_host_id ELSE network_machines.last_host_id END,
				first_seen_unix = CASE WHEN excluded.first_seen_unix < network_machines.first_seen_unix THEN excluded.first_seen_unix ELSE network_machines.first_seen_unix END,
				last_seen_unix = CASE WHEN excluded.last_seen_unix > network_machines.last_seen_unix THEN excluded.last_seen_unix ELSE network_machines.last_seen_unix END`,
			machines); err != nil {
			return err
		}
		if _, err := insertRows(ctx, tx, "network_machine_addresses", "project_id, mac, address, first_seen_unix, last_seen_unix", `
			ON CONFLICT(project_id, mac, address) DO UPDATE SET
				last_seen_unix = CASE WHEN excluded.last_seen_unix > network_machine_addresses.last_seen_unix THEN excluded.last_seen_unix ELSE network_machine_addresses.last_seen_unix END`,
			addresses); err != nil {
			return err
		}
		return trimAddresses(ctx, tx, projectID)
	})
	return leftOut, err
}

// withRoom returns the machines that are stored or still fit, and the number of
// the others.
func withRoom(stored []string, seen []SeenMachine) (fit []SeenMachine, leftOut int) {
	known := make(map[string]bool, len(stored))
	for _, mac := range stored {
		known[mac] = true
	}
	for _, m := range seen {
		if !known[m.MAC] && len(known) >= MaxNetworkMachines {
			leftOut++
			continue
		}
		known[m.MAC] = true
		fit = append(fit, m)
	}
	return fit, leftOut
}

// trimAddresses keeps the last addresses of a machine that has too many, such
// as one that takes a new IPv6 address every day.
func trimAddresses(ctx context.Context, tx *sql.Tx, projectID string) error {
	over, err := queryTxStrings(ctx, tx,
		`SELECT mac FROM network_machine_addresses WHERE project_id = ? GROUP BY mac HAVING COUNT(*) > ?`, projectID, MaxMachineAddresses)
	if err != nil {
		return fmt.Errorf("network_machine_addresses: %w", err)
	}
	for _, mac := range over {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM network_machine_addresses WHERE project_id = ? AND mac = ? AND address NOT IN (
				SELECT address FROM network_machine_addresses WHERE project_id = ? AND mac = ?
				 ORDER BY last_seen_unix DESC, address LIMIT ?)`, projectID, mac, projectID, mac, MaxMachineAddresses); err != nil {
			return fmt.Errorf("network_machine_addresses: trim: %w", err)
		}
	}
	return nil
}

// NetworkMachineFilter selects machines of a project. Empty fields match
// everything.
type NetworkMachineFilter struct {
	ProjectID string
	MACs      []string
	States    []string
	// Query is a case-insensitive part of the MAC, an address or the note.
	Query string
	SortOpts
}

// machineState is the state of m. Its first argument is the project. A machine
// with a host that reach leaves out is told like one without. The sets do not
// depend on m, so that the database makes each of them once and not for every machine.
func machineState(reach HostReach, projectID string) (string, []any) {
	reached, args := reach.where("h.project_id", "h.id")
	ofProject := `(SELECT a.address FROM host_addresses a JOIN hosts h ON h.id = a.host_id WHERE ` + liveHost + ` AND h.project_id = ?` + reached + `)`
	of := `(SELECT a.address FROM host_addresses a JOIN hosts h ON h.id = a.host_id WHERE ` + liveHost + reached + `)`
	anywhere, inProject := args, append([]any{projectID}, args...)
	return `CASE
	WHEN m.mac IN ` + ofProject + ` THEN '` + MachineAgent + `'
	WHEN m.expected = 1 THEN '` + MachineExpected + `'
	WHEN m.mac IN ` + of + ` THEN '` + MachineOnServer + `'
	WHEN m.router = 1 OR m.mac LIKE '00:00:5e:00:01:%' OR m.mac LIKE '00:00:5e:00:02:%' THEN '` + MachineRouter + `'
	WHEN m.mac IN (SELECT n.mac FROM network_machine_addresses n JOIN network_machines x ON x.project_id = n.project_id AND x.mac = n.mac
		WHERE n.project_id = ? AND n.last_seen_unix >= x.last_seen_unix - ` + strconv.Itoa(lately) + `
		  AND n.address IN ` + ofProject + `) THEN '` + MachineHostAddress + `'
	ELSE '` + MachineUnknown + `' END`, slices.Concat(inProject, anywhere, []any{projectID}, inProject)
}

// seenFrom is the condition, "" or starting with " AND", that a host of reach
// saw m: at its last collection, or last of all.
func seenFrom(reach HostReach) (string, []any) {
	if !reach.Limited() {
		return "", nil
	}
	reached, args := reach.where("h.project_id", "h.id")
	hosts := `(SELECT h.id FROM hosts h WHERE h.project_id = m.project_id` + reached + `)`
	return ` AND (m.last_host_id IN ` + hosts + ` OR EXISTS (SELECT 1 FROM host_audit_items i
		WHERE i.kind = '` + InventoryKindNeighbours + `' AND substr(i.name, 1, 17) = m.mac AND i.host_id IN ` + hosts + `))`, slices.Concat(args, args)
}

// liveHost: a host that is archived or was refused does not count.
const liveHost = `h.archived_at IS NULL AND h.approval_status <> 'rejected'`

var (
	machineOrder  = listOrder{name: "last_seen", expr: "last_seen_unix", parse: anyKey(keyInt), desc: true}
	machineOrders = []listOrder{{name: "first_seen", expr: "first_seen_unix", parse: anyKey(keyInt)}}
)

// from is a FROM and WHERE for the machines f selects with one of states, as
// rows with a state, and with the MAC as id.
func (f *NetworkMachineFilter) from(reach HostReach, states []string) (string, []any) {
	state, args := machineState(reach, f.ProjectID)
	seen, seenArgs := seenFrom(reach)
	from := ` FROM (SELECT m.*, m.mac AS id, ` + state + ` AS state FROM network_machines m WHERE m.project_id = ?` + seen
	args = append(append(args, f.ProjectID), seenArgs...)
	if len(f.MACs) > 0 {
		in, list := inList(f.MACs)
		from, args = from+` AND m.mac IN (`+in+`)`, append(args, list...)
	}
	from += `) q WHERE 1 = 1`
	if len(states) > 0 {
		in, list := inList(states)
		from += ` AND state IN (` + in + `)`
		args = append(args, list...)
	}
	if text := strings.TrimSpace(f.Query); text != "" {
		like := "%" + escapeLike(strings.ToLower(text)) + "%"
		from += ` AND (mac LIKE ? ESCAPE '!' OR LOWER(note) LIKE ? ESCAPE '!' OR EXISTS (
			SELECT 1 FROM network_machine_addresses n WHERE n.project_id = q.project_id AND n.mac = q.mac AND n.address LIKE ? ESCAPE '!'))`
		args = append(args, like, like, like)
	}
	return from, args
}

// List returns one page of the machines matching f that a host of reach saw,
// with their addresses.
func (r *NetworkMachinesRepo) List(ctx context.Context, reach HostReach, f NetworkMachineFilter, page PageOpts) ([]*NetworkMachine, string, error) {
	by, err := pickOrder(f.SortOpts, machineOrder, machineOrders...)
	if err != nil {
		return nil, "", err
	}
	after, afterArgs, err := by.after(page.Cursor)
	if err != nil {
		return nil, "", err
	}
	from, args := f.from(reach, f.States)
	if after != "" {
		from, args = from+` AND `+after, append(args, afterArgs...)
	}
	list, next, err := queryPage(ctx, r.db, `SELECT mac, router, first_seen_unix, last_seen_unix, last_host_id, expected, note, marked_by, marked_at_unix, state`+from+by.sql(),
		args, page.Size(), scanNetworkMachine, func(m *NetworkMachine) []string {
			seen := m.LastSeenUnix
			if by.name == "first_seen" {
				seen = m.FirstSeenUnix
			}
			return by.cursor(intKey(seen), m.MAC)
		})
	if err != nil {
		return nil, "", fmt.Errorf("network_machines: list: %w", err)
	}
	return list, next, r.addAddresses(ctx, f.ProjectID, list)
}

func scanNetworkMachine(row rowScanner) (*NetworkMachine, error) {
	m := &NetworkMachine{Addresses: []MachineAddress{}}
	return m, row.Scan(&m.MAC, &m.Router, &m.FirstSeenUnix, &m.LastSeenUnix, &m.LastHostID, &m.Expected, &m.Note, &m.MarkedBy, &m.MarkedAtUnix, &m.State)
}

func (r *NetworkMachinesRepo) addAddresses(ctx context.Context, projectID string, list []*NetworkMachine) error {
	if len(list) == 0 {
		return nil
	}
	byMAC, macs := make(map[string]*NetworkMachine, len(list)), make([]string, len(list))
	for i, m := range list {
		byMAC[m.MAC], macs[i] = m, m.MAC
	}
	in, args := inList(macs)
	_, err := queryRows(ctx, r.db, `
		SELECT mac, address, first_seen_unix, last_seen_unix FROM network_machine_addresses
		 WHERE project_id = ? AND mac IN (`+in+`) ORDER BY last_seen_unix DESC, address`, append([]any{projectID}, args...), len(list),
		func(row rowScanner) (string, error) {
			var mac string
			var a MachineAddress
			if err := row.Scan(&mac, &a.Address, &a.FirstSeenUnix, &a.LastSeenUnix); err != nil {
				return "", err
			}
			byMAC[mac].Addresses = append(byMAC[mac].Addresses, a)
			return mac, nil
		})
	if err != nil {
		return fmt.Errorf("network_machine_addresses: %w", err)
	}
	return nil
}

// Count counts the machines matching f by state, whatever states it selects,
// and all of the project.
func (r *NetworkMachinesRepo) Count(ctx context.Context, reach HostReach, f NetworkMachineFilter) (states map[string]int, all int, err error) {
	from, args := f.from(reach, nil)
	out := make(map[string]int, len(MachineStates))
	for _, s := range MachineStates {
		out[s] = 0
	}
	_, err = queryRows(ctx, r.db, `SELECT state, COUNT(*)`+from+` GROUP BY state`, args, len(out), func(row rowScanner) (string, error) {
		var state string
		var n int
		err := row.Scan(&state, &n)
		out[state] = n
		return state, err
	})
	if err == nil {
		seen, seenArgs := seenFrom(reach)
		err = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM network_machines m WHERE m.project_id = ?`+seen, append([]any{f.ProjectID}, seenArgs...)...).Scan(&all)
	}
	if err != nil {
		return nil, 0, fmt.Errorf("network_machines: count: %w", err)
	}
	return out, all, nil
}

// HostOfAddress is a host of a project that has an address, a MAC or an IP.
type HostOfAddress struct{ Address, HostID string }

// HostsOf returns the hosts of the project that have one of addresses.
func (r *NetworkMachinesRepo) HostsOf(ctx context.Context, reach HostReach, projectID string, addresses []string) ([]HostOfAddress, error) {
	if len(addresses) == 0 {
		return nil, nil
	}
	in, args := inList(addresses)
	reached, reachArgs := reach.where("h.project_id", "h.id")
	return queryRows(ctx, r.db, `
		SELECT a.address, a.host_id FROM host_addresses a JOIN hosts h ON h.id = a.host_id
		 WHERE h.project_id = ? AND `+liveHost+` AND a.address IN (`+in+`)`+reached+` ORDER BY a.host_id, a.address`,
		slices.Concat([]any{projectID}, args, reachArgs), len(addresses), func(row rowScanner) (h HostOfAddress, err error) {
			return h, row.Scan(&h.Address, &h.HostID)
		})
}

// SeenBy returns by MAC the hosts of the project that saw one of macs at their
// last collection.
func (r *NetworkMachinesRepo) SeenBy(ctx context.Context, reach HostReach, projectID string, macs []string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(macs) == 0 {
		return out, nil
	}
	in, args := inList(macs)
	reached, reachArgs := reach.where("h.project_id", "h.id")
	_, err := queryRows(ctx, r.db, `
		SELECT DISTINCT substr(i.name, 1, 17), i.host_id FROM host_audit_items i JOIN hosts h ON h.id = i.host_id
		 WHERE i.kind = '`+InventoryKindNeighbours+`' AND substr(i.name, 1, 17) IN (`+in+`) AND h.project_id = ?`+reached+` ORDER BY i.host_id`,
		append(append(args, projectID), reachArgs...), len(macs), func(row rowScanner) (string, error) {
			var mac, host string
			err := row.Scan(&mac, &host)
			out[mac] = append(out[mac], host)
			return mac, err
		})
	if err != nil {
		return nil, fmt.Errorf("network_machines: seen by: %w", err)
	}
	return out, nil
}

// Mark says that a machine is expected and why, or takes that back. ErrNotFound
// when the project does not know it.
func (r *NetworkMachinesRepo) Mark(ctx context.Context, projectID, mac string, expected bool, note, by string, atUnix int64) error {
	if !expected {
		note, by, atUnix = "", "", 0
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE network_machines SET expected = ?, note = ?, marked_by = ?, marked_at_unix = ? WHERE project_id = ? AND mac = ?`,
		boolInt(expected), note, by, atUnix, projectID, mac)
	if err != nil {
		return fmt.Errorf("network_machines: mark: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteNotSeenSince deletes what was not seen since cutoffUnix: machines but
// those someone marked, addresses, and what a host knew at a collection before.
func (r *NetworkMachinesRepo) DeleteNotSeenSince(ctx context.Context, cutoffUnix int64, _ int) (int64, error) {
	var total int64
	for _, q := range []string{
		`DELETE FROM network_machine_addresses WHERE last_seen_unix < ?`,
		`DELETE FROM network_machines WHERE last_seen_unix < ? AND expected = 0`,
		`DELETE FROM host_audit_items WHERE kind = '` + InventoryKindNeighbours + `' AND host_id IN (
			SELECT host_id FROM host_audits WHERE kind = '` + InventoryKindNeighbours + `' AND collected_at_unix < ?)`,
		`DELETE FROM host_audits WHERE kind = '` + InventoryKindNeighbours + `' AND collected_at_unix < ?`,
	} {
		res, err := r.db.ExecContext(ctx, q, cutoffUnix)
		if err != nil {
			return total, fmt.Errorf("network_machines: delete old: %w", err)
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}
