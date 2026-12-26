package server

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/WangYihang/Platypus/internal/api"
	"github.com/WangYihang/Platypus/internal/cluster"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/hostmetrics"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

// Cluster is this process's place in a multi-replica deployment.
// On a single server node is nil, the bus drops every event
// and the elector always leads, so the code wiring it needs no
// branches.
type Cluster struct {
	node    *cluster.Node // nil on a single server
	bus     cluster.Bus
	pgBus   *cluster.PGBus // nil on a single server
	elector *cluster.Elector
	links   *core.AgentLinkService
	dr      *drain.State // this server's drain (#438), every mode
	secret  []byte
	bulk    *operations.BulkTasks // set by wireBulkTasks
	metrics *hostmetrics.Hub      // set by wireMetrics
	// endSessions closes the links' rows; set by wire.
	endSessions func(context.Context) error
	// waitSignIns waits for what sign-ins have still to store; set by sharedLogins.
	waitSignIns func(context.Context)
}

// replicaID is "" on a single server.
func (cl *Cluster) replicaID() string {
	if cl.node == nil {
		return ""
	}
	return cl.node.ReplicaID()
}

// drainSpread is how long a stopping replica takes to hand its agents
// over to the other replicas, so they do not all reconnect at once.
const drainSpread = 5 * time.Second

// reconnectWithin is the drain notice's bound on the random delay
// before an agent reconnects: with drainSpread it spreads the
// agents of a stopping replica over the others.
const reconnectWithin = 3 * time.Second

// NewCluster builds the cluster runtime. With --cluster it stamps the
// replica id on the rows this process writes and builds the bus and
// the replica node; nothing runs until Start.
func NewCluster(cfg *config.Options, db *storage.DB) *Cluster {
	cl := &Cluster{
		bus:     cluster.LocalBus{},
		elector: cluster.NewLocalElector(),
		links:   core.NewAgentLinkService(),
		dr:      drain.New(),
	}
	if !cfg.Cluster {
		return cl
	}
	db.ReplicaID = cfg.ReplicaID
	bootID := cluster.NewBootID()
	cl.secret = []byte(cfg.ReplicaSecret)
	cl.pgBus = cluster.NewPGBus(db, cfg.DatabaseDSN(), cfg.ReplicaID+"/"+bootID, log.L)
	cl.bus = cl.pgBus
	node, err := cluster.New(db, cl.links, cl.bus, cluster.Config{
		ReplicaID: cfg.ReplicaID,
		Listen:    cfg.ReplicaListen,
		Advertise: cfg.ReplicaAdvertise,
		Secret:    cl.secret,
		Version:   version.Version,
		BootID:    bootID,
		Logger:    log.L,
	})
	if err != nil {
		log.Error("cluster: %v", err)
		os.Exit(1)
	}
	cl.node = node
	cl.elector = node.Elector()
	return cl
}

// StartBus starts listening for the other replicas' events. It waits a
// few seconds for the first LISTEN so the replica does not serve
// requests while deaf to revocations.
func (cl *Cluster) StartBus(ctx context.Context) {
	if cl.pgBus == nil {
		return
	}
	ready := make(chan struct{})
	go cl.pgBus.Run(ctx, ready)
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		log.L.Warn("cluster_bus_not_ready", "hint", "revocations from other replicas apply after the token cache TTL until the bus connects")
	}
}

// closeAuditTails closes the sessions rows a previous run left open:
// all of them on a single server, only this replica's and dead
// replicas' with --cluster (another replica's live links stay open).
func (cl *Cluster) closeAuditTails(ctx context.Context, db *storage.DB) (int64, error) {
	if cl.node == nil {
		return db.Sessions().StampOpenAuditRowsClosed(ctx)
	}
	return db.Sessions().StampReclaimableAuditRowsClosed(ctx, cl.node.ReplicaID(), cl.node.LiveSince())
}

// heldRows are rows that live as long as the server that wrote them.
type heldRows interface {
	DeleteHeld(ctx context.Context) (int64, error)
	DeleteReclaimable(ctx context.Context, liveSince time.Time) (int64, error)
}

// forgetHeld deletes the tunnels and the host work of a previous run, as
// closeAuditTails chooses them.
func (cl *Cluster) forgetHeld(ctx context.Context, db *storage.DB) {
	for what, rows := range map[string]heldRows{"tunnels": db.Tunnels(), "host_work": db.HostWork()} {
		var err error
		if cl.node == nil {
			_, err = rows.DeleteHeld(ctx)
		} else {
			_, err = rows.DeleteReclaimable(ctx, cl.node.LiveSince())
		}
		if err != nil {
			log.L.Warn("historical_rows_not_deleted", "table", what, "error", err.Error())
		}
	}
}

// abandonRecordings marks recordings a previous run left "recording"
// as failed: all of them on a single server, only this replica's and
// dead replicas' with --cluster, so restarting one replica does not
// fail the recordings live on another.
func (cl *Cluster) abandonRecordings(ctx context.Context, db *storage.DB, msg string) (int64, error) {
	now := time.Now().UTC()
	if cl.node == nil {
		return db.TerminalRecordings().MarkAbandoned(ctx, msg, now)
	}
	return db.TerminalRecordings().MarkAbandonedReclaimable(ctx, msg, now, cl.node.ReplicaID(), cl.node.LiveSince())
}

// clusterHooks is what the REST engine hands the cluster runtime to
// relay between replicas.
type clusterHooks struct {
	relay       api.ClusterRelay
	hostLogs    *api.HostLogsHandler
	preparation *api.HostPreparationHandler
	agentLink   *api.AgentLinkHandler
}

// forwarder sends requests to the other replicas; nil without --cluster.
func (cl *Cluster) forwarder() api.ReplicaForwarder {
	if cl.node == nil {
		return nil
	}
	return cl.node
}

// previewSigner returns the file-preview URL signer: per process on a
// single server, derived from the replica secret with --cluster so a
// URL minted by one replica verifies on all.
func (cl *Cluster) previewSigner() (*api.PreviewSigner, error) {
	if cl.node != nil {
		return api.NewSharedPreviewSigner(cl.secret), nil
	}
	return api.NewPreviewSigner()
}

// sharedTickets moves the WebSocket tickets into the database with
// --cluster. Call before auth.SetOpaqueVerifier.
func (cl *Cluster) sharedTickets(auth *api.Auth, db *storage.DB) {
	if cl.node != nil {
		auth.UseSharedWSTickets(db)
	}
}

// sharedLogins counts wrong passwords together with the other replicas
// with --cluster.
func (cl *Cluster) sharedLogins(authH *api.AuthHandler, db *storage.DB) {
	cl.waitSignIns = authH.Wait
	if cl.node != nil {
		authH.ShareLoginThrottle(db, cl.secret)
	}
}

// wire relays the in-process events between replicas and, with
// --cluster, attaches the node to the handlers that forward or drain.
func (cl *Cluster) wire(h clusterHooks) {
	api.WireClusterBus(cl.bus, h.relay)
	h.agentLink.WithDraining(cl.dr.Draining)
	cl.endSessions = h.agentLink.EndSessions
	if cl.node == nil {
		return
	}
	h.hostLogs.WithForwarder(cl.node)
	h.preparation.WithForwarder(cl.node)
}

// wireBulkTasks makes b the runner of this process's bulk tasks:
// it stops claiming when the server drains and, with --cluster, runs
// under the node's identity, whose heartbeat tells the other replicas
// it is alive. The plugin builds of its tasks are kept in objects.
func (cl *Cluster) wireBulkTasks(b *operations.BulkTasks, hub *api.NotifyHub, objects objstore.Store) *operations.BulkTasks {
	b.Drain, b.Notify, b.Builds, b.HostActs = cl.dr, api.BulkTaskNotifier(hub), objects, api.HostActNotifier(hub)
	if cl.node != nil {
		b.Runner, b.LiveSince = cl.node.Holder(), cl.node.LiveSince
	}
	cl.bulk = b
	cl.elector.Add("bulk-task-builds", b.SweepBuilds)
	return b
}

// Start joins the cluster (with --cluster) and starts the elector,
// which runs the singleton work on one replica at a time. rest serves
// the requests other replicas forward here. Call after every elector
// task was added.
func (cl *Cluster) Start(ctx context.Context, rest http.Handler) {
	if cl.node != nil {
		cl.node.SetHTTPHandler(cl.dr.Handler(rest))
		if err := cl.node.Start(ctx); err != nil {
			log.Error("cluster: %v", err)
			os.Exit(1)
		}
		cl.elector.Add("cluster-janitor", cl.node.Janitor)
	}
	go cl.elector.Run(ctx)
	// On every replica, after the first heartbeat.
	go cl.bulk.Run(ctx)
}

// shutdown drains the server (internal/drain): it stops being ready, gives up
// the lease, hands the agent links over and gives requests and streams the
// grace period. With --cluster the links go spread over drainSpread, so as not
// to flood the other replicas; a single server closes them as soon as they are
// idle.
func (cl *Cluster) shutdown(ctx context.Context, srv *http.Server, grace time.Duration) {
	opts := core.HandoverOptions{ReconnectWithin: reconnectWithin}
	if cl.node != nil {
		opts.Spread = drainSpread
		opts.Moving = func(ids []string) {
			cl.node.AnnounceMoving(ids, grace+drainSpread+reconnectWithin+5*time.Second)
		}
	}
	cl.dr.Shutdown(ctx, drain.Plan{
		Grace: grace,
		HTTP:  srv,
		Begin: func(ctx context.Context) {
			if cl.node != nil {
				cl.node.BeginDrain(ctx)
				return
			}
			cl.elector.Resign()
		},
		Handover: func(ctx context.Context, idleBy time.Time) {
			opts.IdleBy = idleBy
			cl.links.Handover(ctx, opts)
			cl.links.CloseAll() // links registered in a race with the drain
		},
		Ended: func(ctx context.Context) {
			if err := cl.endSessions(ctx); err != nil {
				log.L.Warn("link.session_records.close_failed", "error", err.Error(), "hint", "the next start closes them")
			}
		},
		Logger: log.L,
	})
}

// wireMetrics takes in the usage of the hosts linked here; the
// leader condenses it.
func (cl *Cluster) wireMetrics(ctx context.Context, db *storage.DB, reg *settings.Registry) *hostmetrics.Hub {
	cl.metrics = hostmetrics.NewHub(db, reg, log.L)
	go cl.metrics.Run(ctx)
	cl.elector.Add("host-metrics", hostmetrics.NewCondenser(db, reg, log.L).Run)
	return cl.metrics
}

// Close writes the last usage samples and leaves the cluster once the
// HTTP server stopped.
func (cl *Cluster) Close(ctx context.Context) {
	if cl.metrics != nil {
		if err := cl.metrics.Flush(ctx); err != nil {
			log.L.Warn("host_metrics_not_written", "error", err.Error())
		}
	}
	if cl.node != nil {
		cl.node.Close(ctx)
	}
}

// warnUnclustered flags a server running without --cluster on a
// database other replicas use: it would fail their live recordings
// and miss their events.
func warnUnclustered(ctx context.Context, cfg *config.Options, db *storage.DB) {
	if cfg.Cluster || !cfg.IsPostgres() {
		return
	}
	live, err := db.Replicas().Live(ctx, time.Now().UTC().Add(-30*time.Second))
	if err == nil && len(live) > 0 {
		log.L.Error("cluster_replicas_without_cluster_flag", "live_replicas", len(live),
			"hint", "other replicas with --cluster use this database; start this server with --cluster too")
	}
}
