package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

// RelayHost is a host that may carry the connections of others (#595).
type RelayHost struct {
	AgentID string
	Addrs   []string // host:port where it carries others
	Next    string   // agent id of the host its link goes through, "" if none
	Never   bool     // it carries nobody: a person said so, or its agent
}

// RelayProject is what the hosts of a project are to know.
type RelayProject struct {
	Hosts []RelayHost // by agent id
	// Barred are agent ids that the server refuses, RevokedCerts serials:
	// both only while there is a certificate that has not expired. An archived
	// host is not among them: it comes back when its agent does.
	Barred       []string
	RevokedCerts []int64
	Tickets      []RelayTicket // good ones, the newest first
	Doors        []JoinDoor    // of the good join keys, the newest first
}

// RelayTicket lets the new hosts of one install command through others.
type RelayTicket struct {
	Hash      string
	ExpiresAt time.Time
}

// RelayGateway is a host that a new one can enroll through.
type RelayGateway struct {
	HostID, Hostname string
	Addrs            []string
}

// RelayRepo stores who carries others.
type RelayRepo struct {
	db   *sql.DB
	news *relayNews
}

func (db *DB) Relay() *RelayRepo { return &RelayRepo{db: db.DB, news: db.relayNews} }

// relayNews tells the links at once what a person changed. The bus takes it to
// the other replicas; without it they find it at their next look.
type relayNews struct {
	mu     sync.Mutex
	ch     chan struct{}
	others func()
}

// Changed returns a channel that is closed at the next change a person makes.
func (r *RelayRepo) Changed() <-chan struct{} {
	r.news.mu.Lock()
	defer r.news.mu.Unlock()
	if r.news.ch == nil {
		r.news.ch = make(chan struct{})
	}
	return r.news.ch
}

// OnNotify sets what tells the other replicas. Set once at startup.
func (r *RelayRepo) OnNotify(others func()) {
	r.news.mu.Lock()
	defer r.news.mu.Unlock()
	r.news.others = others
}

// Notify is for changes that are not made here, as of an install link.
func (r *RelayRepo) Notify() {
	r.NotifyLocal()
	r.news.mu.Lock()
	others := r.news.others
	r.news.mu.Unlock()
	if others != nil {
		others()
	}
}

// NotifyLocal is Notify for what another replica wrote.
func (r *RelayRepo) NotifyLocal() {
	r.news.mu.Lock()
	defer r.news.mu.Unlock()
	if r.news.ch != nil {
		close(r.news.ch)
		r.news.ch = nil
	}
}

// Enabled returns the project's switch; ErrNotFound without the project.
func (r *RelayRepo) Enabled(ctx context.Context, projectID string) (bool, error) {
	var on int
	err := r.db.QueryRowContext(ctx, `SELECT relay_enabled FROM projects WHERE id = ?`, projectID).Scan(&on)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	return on != 0, err
}

// SetEnabled sets the project's switch; ErrNotFound without the project.
func (r *RelayRepo) SetEnabled(ctx context.Context, projectID string, on bool) error {
	res, err := r.db.ExecContext(ctx, `UPDATE projects SET relay_enabled = ? WHERE id = ?`, boolToInt(on), projectID)
	if err != nil {
		return err
	}
	defer r.Notify()
	return expectOneRow(res)
}

// SetNever says whether a host carries nobody; ErrNotFound without the host.
func (r *RelayRepo) SetNever(ctx context.Context, hostID string, never bool) error {
	res, err := r.db.ExecContext(ctx, `
		INSERT INTO host_relay (host_id, never) SELECT id, ? FROM hosts WHERE id = ?
		ON CONFLICT (host_id) DO UPDATE SET never = excluded.never`, boolToInt(never), hostID)
	if err != nil {
		return err
	}
	defer r.Notify()
	return expectOneRow(res)
}

// NeverHosts returns the ids of the hosts that a person marked to carry nobody,
// and of those whose agents refuse to.
func (r *RelayRepo) NeverHosts(ctx context.Context, projectID string) (marked, refusing []string, err error) {
	const q = `SELECT h.id FROM hosts h JOIN host_relay r ON r.host_id = h.id
		  WHERE h.project_id = ? AND h.archived_at IS NULL AND `
	if marked, err = relayColumn[string](ctx, r.db, q+`r.never <> 0 ORDER BY h.id`, projectID); err != nil {
		return nil, nil, err
	}
	refusing, err = relayColumn[string](ctx, r.db, q+`r.refuses <> 0 ORDER BY h.id`, projectID)
	return marked, refusing, err
}

// RelayReport is what an agent said when it connected.
type RelayReport struct {
	Addrs   []string
	Next    string // agent id, "" for directly
	Refuses bool   // to carry others
}

// SetReported stores what an agent said. It writes nothing
// if that is what is stored, as all agents connect at once after a restart.
func (r *RelayRepo) SetReported(ctx context.Context, agentID string, said RelayReport, now time.Time) error {
	b, err := json.Marshal(append([]string{}, said.Addrs...))
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO host_relay (host_id, addrs, refuses, next_agent_id, since_unix) SELECT id, ?, ?, ?, ? FROM hosts WHERE agent_id = ?
		ON CONFLICT (host_id) DO UPDATE SET addrs = excluded.addrs, refuses = excluded.refuses, next_agent_id = excluded.next_agent_id,
		       since_unix = CASE WHEN host_relay.next_agent_id = excluded.next_agent_id THEN host_relay.since_unix ELSE excluded.since_unix END
		 WHERE host_relay.addrs <> excluded.addrs OR host_relay.refuses <> excluded.refuses
		    OR host_relay.next_agent_id <> excluded.next_agent_id`, string(b), boolToInt(said.Refuses), said.Next, now.Unix(), agentID)
	return err
}

// Addresses returns where the hosts of a project carry others, or would, each a
// JSON array, by host id.
func (r *RelayRepo) Addresses(ctx context.Context, projectID string) (map[string]string, error) {
	type row struct{ host, addrs string }
	rows, err := relayRows(ctx, r.db, func(rows *sql.Rows) (w row, err error) {
		err = rows.Scan(&w.host, &w.addrs)
		return w, err
	}, `SELECT r.host_id, r.addrs FROM host_relay r JOIN hosts h ON h.id = r.host_id WHERE h.project_id = ?`, projectID)
	out := make(map[string]string, len(rows))
	for _, w := range rows {
		out[w.host] = w.addrs
	}
	return out, err
}

// RelayWay is how a host that is not archived reached the server last.
type RelayWay struct {
	HostID, Hostname, AgentID string
	Next                      string // agent id, "" for directly
	Since                     time.Time
	LastSeenAt                time.Time
}

// Ways returns the hosts of a project whose link goes, or went, through
// another one, and those that these name, by host id.
func (r *RelayRepo) Ways(ctx context.Context, projectID string) ([]RelayWay, error) {
	return relayRows(ctx, r.db, func(rows *sql.Rows) (w RelayWay, err error) {
		var since int64
		err = rows.Scan(&w.HostID, &w.Hostname, &w.AgentID, &w.Next, &since, &w.LastSeenAt)
		w.Since = time.Unix(since, 0)
		return w, err
	}, `
		SELECT hosts.id, `+hostNameExpr+`, hosts.agent_id, r.next_agent_id, r.since_unix, hosts.last_seen_at
		  FROM hosts JOIN host_relay r ON r.host_id = hosts.id
		 WHERE hosts.project_id = ? AND hosts.archived_at IS NULL AND hosts.approval_status = 'approved' AND hosts.agent_id <> ''
		   AND (r.next_agent_id <> '' OR hosts.agent_id IN (
		       SELECT n.next_agent_id FROM host_relay n JOIN hosts b ON b.id = n.host_id WHERE b.project_id = ?))
		 ORDER BY hosts.id`, projectID, projectID)
}

// Project returns the hosts seen since then, and who is not to be let in.
func (r *RelayRepo) Project(ctx context.Context, projectID string, since, now time.Time) (*RelayProject, error) {
	p := &RelayProject{}
	var err error
	if p.Hosts, err = r.hosts(ctx, projectID, since); err != nil {
		return nil, err
	}
	if p.Barred, err = relayColumn[string](ctx, r.db, `
		SELECT DISTINCT h.agent_id FROM hosts h
		  JOIN issued_certs c ON c.project_id = h.project_id AND c.agent_id = h.agent_id
		 WHERE h.project_id = ? AND h.approval_status = 'rejected'
		   AND c.not_after > ? ORDER BY h.agent_id`, projectID, now.UTC()); err != nil {
		return nil, err
	}
	p.RevokedCerts, err = relayColumn[int64](ctx, r.db, `
		SELECT serial FROM issued_certs
		 WHERE project_id = ? AND revoked_at IS NOT NULL AND not_after > ? ORDER BY serial`, projectID, now.UTC())
	if err != nil {
		return nil, err
	}
	if p.Tickets, err = r.tickets(ctx, projectID, now); err != nil {
		return nil, err
	}
	p.Doors, err = joinDoors(ctx, r.db, projectID, now)
	return p, err
}

// AddTicket stores the ticket of an install command, and removes old ones.
func (r *RelayRepo) AddTicket(ctx context.Context, downloadID string, t RelayTicket, now time.Time) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM relay_ticket WHERE expires_unix <= ?`, now.Unix()); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO relay_ticket (download_id, hash, expires_unix) VALUES (?, ?, ?)`,
		downloadID, t.Hash, t.ExpiresAt.Unix())
	r.Notify()
	return err
}

func (r *RelayRepo) tickets(ctx context.Context, projectID string, now time.Time) ([]RelayTicket, error) {
	return relayRows(ctx, r.db, func(rows *sql.Rows) (t RelayTicket, err error) {
		var at int64
		err = rows.Scan(&t.Hash, &at)
		t.ExpiresAt = time.Unix(at, 0)
		return t, err
	}, `
		SELECT t.hash, t.expires_unix FROM relay_ticket t JOIN install_download_tokens d ON d.download_id = t.download_id
		 WHERE d.project_id = ? AND d.revoked = 0 AND t.expires_unix > ? ORDER BY t.expires_unix DESC, t.hash LIMIT 64`, projectID, now.Unix())
}

// Gateways returns hosts seen since then that carry others, those first that
// reach the server directly.
func (r *RelayRepo) Gateways(ctx context.Context, projectID string, since time.Time, most int) ([]RelayGateway, error) {
	return relayRows(ctx, r.db, func(rows *sql.Rows) (g RelayGateway, err error) {
		var addrs string
		if err = rows.Scan(&g.HostID, &g.Hostname, &addrs); err == nil {
			err = json.Unmarshal([]byte(addrs), &g.Addrs)
		}
		return g, err
	}, `
		SELECT h.id, h.hostname, r.addrs FROM hosts h JOIN host_relay r ON r.host_id = h.id
		 WHERE h.project_id = ? AND h.archived_at IS NULL AND h.approval_status = 'approved'
		   AND r.never = 0 AND r.refuses = 0 AND r.addrs <> '[]' AND h.last_seen_at > ?
		 ORDER BY CASE r.next_agent_id WHEN '' THEN 0 ELSE 1 END, h.hostname, h.id LIMIT ?`, projectID, since.UTC(), most)
}

// hosts has the marked ones always: one that comes back after a long time, or
// from the archive, would else carry others until the next look.
func (r *RelayRepo) hosts(ctx context.Context, projectID string, since time.Time) ([]RelayHost, error) {
	return relayRows(ctx, r.db, func(rows *sql.Rows) (h RelayHost, err error) {
		var addrs string
		var never int
		if err = rows.Scan(&h.AgentID, &addrs, &h.Next, &never); err == nil {
			err = json.Unmarshal([]byte(addrs), &h.Addrs)
		}
		h.Never = never != 0
		return h, err
	}, `
		SELECT h.agent_id, r.addrs, r.next_agent_id, r.never + r.refuses FROM hosts h JOIN host_relay r ON r.host_id = h.id
		 WHERE h.project_id = ? AND h.agent_id IS NOT NULL AND h.agent_id <> ''
		   AND (r.never <> 0 OR h.archived_at IS NULL AND h.approval_status = 'approved' AND h.last_seen_at > ?) ORDER BY h.agent_id`, projectID, since.UTC())
}

func relayColumn[T any](ctx context.Context, db *sql.DB, q string, args ...any) ([]T, error) {
	return relayRows(ctx, db, func(rows *sql.Rows) (v T, err error) { return v, rows.Scan(&v) }, q, args...)
}

func relayRows[T any](ctx context.Context, db *sql.DB, scan func(*sql.Rows) (T, error), q string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
