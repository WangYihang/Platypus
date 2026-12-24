package api

import (
	"encoding/json"
	"log/slog"

	"github.com/WangYihang/Platypus/internal/cluster"
	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/settings"
)

// ClusterRelay names the in-process state that has to follow events
// taken on other replicas. Verifier and Notify are required;
// the rest is optional.
type ClusterRelay struct {
	Verifier  *TokenVerifier
	Notify    *NotifyHub
	Settings  *settings.Registry
	Transfers *TransferCancelRegistry
	Runner    *resumable.Runner
	// LogLevel pushes a project's log-forwarding level to the agents
	// this replica holds.
	LogLevel func(projectID string, level logfwd.Level)
	Tunnels  *operations.Tunnels
	// Hosts are those that carry others: what changed about them.
	Hosts interface {
		OnNotify(others func())
		NotifyLocal()
	}
}

// LogLevelEvent is a project's log-forwarding level change as it
// travels between replicas.
type LogLevelEvent struct {
	ProjectID string       `json:"project_id"`
	Level     logfwd.Level `json:"level"`
}

// WireClusterBus relays the in-process events of h over b: what
// happens here is published, what another replica published is
// applied here with the *Local forms, which do not publish again. On a
// single server b drops everything, so this costs nothing.
func WireClusterBus(b cluster.Bus, h ClusterRelay) {
	wireAuthRelay(b, h.Verifier, h.Notify)
	wireNotifyRelay(b, h.Notify)
	if h.Settings != nil {
		wireSettingsRelay(b, h.Settings, h.Verifier)
	}
	if h.Transfers != nil {
		h.Transfers.WithRemote(func(id string) { b.Publish(cluster.TopicTransferCancel, id) })
		onBus(b, cluster.TopicTransferCancel, func(id string) { h.Transfers.Cancel(id) })
	}
	if h.Runner != nil {
		onBus(b, cluster.TopicResumableCancel, h.Runner.AbortLocal)
		b.Subscribe(cluster.TopicResumableWake, func(json.RawMessage) { h.Runner.Nudge() })
	}
	if h.Tunnels != nil {
		h.Tunnels.OnRecheck(func() { b.Publish(cluster.TopicTunnelRecheck, struct{}{}) })
		b.Subscribe(cluster.TopicTunnelRecheck, func(json.RawMessage) { h.Tunnels.RecheckLocal() })
		b.OnResync(h.Tunnels.RecheckLocal)
	}
	if h.Hosts != nil {
		h.Hosts.OnNotify(func() { b.Publish(cluster.TopicRelayHosts, struct{}{}) })
		b.Subscribe(cluster.TopicRelayHosts, func(json.RawMessage) { h.Hosts.NotifyLocal() })
	}
	if h.LogLevel != nil {
		onBus(b, cluster.TopicLogForwardLevel, func(ev LogLevelEvent) { h.LogLevel(ev.ProjectID, ev.Level) })
	}
}

// RelayLogLevel wraps the log-forwarding level push so the other
// replicas push it to the agents they hold too.
func RelayLogLevel(b cluster.Bus, local func(string, logfwd.Level)) func(string, logfwd.Level) {
	return func(projectID string, level logfwd.Level) {
		local(projectID, level)
		b.Publish(cluster.TopicLogForwardLevel, LogLevelEvent{ProjectID: projectID, Level: level})
	}
}

// ResumableRelay is the runner option relaying wakes and cancels: only
// the leader runs segments.
func ResumableRelay(b cluster.Bus) resumable.Option {
	return resumable.WithClusterRelay(
		func() { b.Publish(cluster.TopicResumableWake, struct{}{}) },
		func(ids []string) { b.Publish(cluster.TopicResumableCancel, ids) },
	)
}

// wireAuthRelay: a revoked token, user or role is dropped from every
// replica's cache and its /notify sockets closed at once.
func wireAuthRelay(b cluster.Bus, v *TokenVerifier, n *NotifyHub) {
	v.OnInvalidate(func(id string) { b.Publish(cluster.TopicTokenInvalidate, id) })
	v.OnInvalidateUser(func(id string) { b.Publish(cluster.TopicUserInvalidate, id) })
	v.OnInvalidateRole(func(slug string) { b.Publish(cluster.TopicRoleInvalidate, slug) })
	onBus(b, cluster.TopicTokenInvalidate, func(id string) {
		v.InvalidateLocal(id)
		n.ForgetToken(id)
	})
	onBus(b, cluster.TopicUserInvalidate, func(id string) {
		v.InvalidateUserLocal(id)
		n.ForgetUser(id)
	})
	onBus(b, cluster.TopicRoleInvalidate, v.InvalidateRoleLocal)
	// Events may have been missed while the bus was down: drop every
	// cached token rather than trust one that may have been revoked.
	b.OnResync(v.InvalidateAllLocal)
}

// wireNotifyRelay: a /notify event published on any replica reaches
// the browsers connected to every replica, under the same scope rules.
func wireNotifyRelay(b cluster.Bus, n *NotifyHub) {
	n.OnPublish(func(ev RelayedEvent) { b.Publish(cluster.TopicNotify, ev) })
	onBus(b, cluster.TopicNotify, n.PublishRelayed)
}

// wireSettingsRelay: an admin settings change drops the cached value
// on every replica, and the cached sessions when it says who must have a second
// factor.
func wireSettingsRelay(b cluster.Bus, s *settings.Registry, v *TokenVerifier) {
	s.OnChange(func(key string) { b.Publish(cluster.TopicSettingInvalidate, key) })
	onBus(b, cluster.TopicSettingInvalidate, func(key string) {
		s.InvalidateLocal(key)
		recheckSecondFactor(v, key)
	})
	b.OnResync(func() { s.InvalidateLocal("") })
}

func onBus[T any](b cluster.Bus, topic string, fn func(T)) {
	b.Subscribe(topic, func(raw json.RawMessage) {
		var v T
		if err := json.Unmarshal(raw, &v); err != nil {
			slog.Warn("cluster bus: bad event", "topic", topic, "error", err.Error())
			return
		}
		fn(v)
	})
}
