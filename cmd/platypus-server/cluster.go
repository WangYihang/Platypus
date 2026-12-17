package main

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/WangYihang/Platypus/internal/api"
	"github.com/WangYihang/Platypus/internal/cluster"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

// clusterRuntime is this process's place in a multi-replica deployment
// (#425). On a single server node is nil, the bus drops every event
// and the elector always leads, so the code wiring it needs no
// branches.
type clusterRuntime struct {
	node    *cluster.Node // nil on a single server
	bus     cluster.Bus
	pgBus   *cluster.PGBus // nil on a single server
	elector *cluster.Elector
	links   *core.AgentLinkService
	secret  []byte
	batches cluster.BatchCloser // set by wire
}

// drainSpread is how long a stopping replica takes to hand its agents
// over to the other replicas, so they do not all reconnect at once.
const drainSpread = 5 * time.Second

// setupCluster builds the cluster runtime. With --cluster it stamps the
// replica id on the rows this process writes and builds the bus and
// the replica node; nothing runs until startCluster.
func setupCluster(cfg *config.Options, db *storage.DB) *clusterRuntime {
	cl := &clusterRuntime{
		bus:     cluster.LocalBus{},
		elector: cluster.NewLocalElector(),
		links:   core.NewAgentLinkService(),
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

// startBus starts listening for the other replicas' events. It waits a
// few seconds for the first LISTEN so the replica does not serve
// requests while deaf to revocations.
func (cl *clusterRuntime) startBus(ctx context.Context) {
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
func (cl *clusterRuntime) closeAuditTails(ctx context.Context, db *storage.DB) (int64, error) {
	if cl.node == nil {
		return db.Sessions().StampOpenAuditRowsClosed(ctx)
	}
	return db.Sessions().StampReclaimableAuditRowsClosed(ctx, cl.node.ReplicaID(), cl.node.LiveSince())
}

// abandonRecordings marks recordings a previous run left "recording"
// as failed: all of them on a single server, only this replica's and
// dead replicas' with --cluster, so restarting one replica does not
// fail the recordings live on another.
func (cl *clusterRuntime) abandonRecordings(ctx context.Context, db *storage.DB, msg string) (int64, error) {
	now := time.Now().UTC()
	if cl.node == nil {
		return db.TerminalRecordings().MarkAbandoned(ctx, msg, now)
	}
	return db.TerminalRecordings().MarkAbandonedReclaimable(ctx, msg, now, cl.node.ReplicaID(), cl.node.LiveSince())
}

// clusterHooks is what the REST engine hands the cluster runtime to
// relay between replicas.
type clusterHooks struct {
	relay     api.ClusterRelay
	hostLogs  *api.HostLogsHandler
	agentLink *api.AgentLinkHandler
	fleet     *api.FleetUpgradesHandler
}

// previewSigner returns the file-preview URL signer: per process on a
// single server, derived from the replica secret with --cluster so a
// URL minted by one replica verifies on all.
func (cl *clusterRuntime) previewSigner() (*api.PreviewSigner, error) {
	if cl.node != nil {
		return api.NewSharedPreviewSigner(cl.secret), nil
	}
	return api.NewPreviewSigner()
}

// sharedTickets moves the WebSocket tickets into the database with
// --cluster. Call before auth.SetOpaqueVerifier.
func (cl *clusterRuntime) sharedTickets(auth *api.Auth, db *storage.DB) {
	if cl.node != nil {
		auth.UseSharedWSTickets(db)
	}
}

// wire relays the in-process events between replicas and, with
// --cluster, attaches the node to the handlers that forward or drain.
func (cl *clusterRuntime) wire(db *storage.DB, h clusterHooks) {
	api.WireClusterBus(cl.bus, h.relay)
	if cl.node == nil {
		return
	}
	h.hostLogs.WithForwarder(cl.node)
	h.agentLink.WithDraining(cl.node.Draining)
	h.fleet.WithSharedBatches(db, cl.node.ReplicaID())
	cl.batches = h.fleet
}

// start joins the cluster (with --cluster) and starts the elector,
// which runs the singleton work on one replica at a time. rest serves
// the requests other replicas forward here. Call after every elector
// task was added.
func (cl *clusterRuntime) start(ctx context.Context, rest http.Handler) {
	if cl.node != nil {
		cl.node.SetHTTPHandler(rest)
		if err := cl.node.Start(ctx); err != nil {
			log.Error("cluster: %v", err)
			os.Exit(1)
		}
		cl.elector.Add("cluster-janitor", cl.node.Janitor(cl.batches))
	}
	go cl.elector.Run(ctx)
}

// drain hands this replica's agents to the others and gives up the
// leader lease before the HTTP server stops (the #438 drain hook).
func (cl *clusterRuntime) drain(ctx context.Context) {
	if cl.node == nil {
		cl.links.CloseAll()
		return
	}
	cl.node.Drain(ctx, drainSpread)
	cl.links.CloseAll()
}

// close leaves the cluster once the HTTP server stopped.
func (cl *clusterRuntime) close(ctx context.Context) {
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
