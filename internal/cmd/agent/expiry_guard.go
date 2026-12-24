package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"net"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/link"
)

// expiryGuard handles an agent whose certificate has expired. It cannot renew
// itself; running the install command again enrolls the host anew. So the
// agent stays, looks every hour, and stops once another process has enrolled:
// the identity on disk then has a new key. While it waits it gives up the
// instance lock, so that the other process can start.
type expiryGuard struct {
	root     string
	logger   *slog.Logger
	endpoint string
	// key is the key of the identity last found expired, nil once
	// this process linked or wrote an identity itself.
	key []byte
	// reenroll lets the next connect enroll an expired identity again
	// with the install token (BootstrapV2Options.ReenrollExpired).
	reenroll bool
	lock     *instanceLock
}

func newExpiryGuard(root string, logger *slog.Logger, endpoint string, lock *instanceLock) *expiryGuard {
	return &expiryGuard{root: root, logger: logger, endpoint: endpoint, reenroll: true, lock: lock}
}

// stopped returns why the connect loop must stop before dialing: ctx
// ended, or another process replaced the expired identity or is about to.
func (g *expiryGuard) stopped(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if g.key != nil && !activeKeyIs(g.root, g.key) {
		g.logger.Info("this host was enrolled again by another agent process; this one stops")
		return errors.New("agent: identity replaced by a re-enrollment")
	}
	// Held already, unless this process waited with an expired identity.
	return g.lock.acquire(0)
}

// enrolled records that this process wrote a fresh identity: a key
// change on disk is then its own (BootstrapV2Options.OnEnrolled).
func (g *expiryGuard) enrolled() { g.key = nil }

// attempted records the outcome of a connect (nil: linked). Only the
// first connect re-enrolls an expired identity, and the next ones for
// as long as that enrollment cannot reach the server.
func (g *expiryGuard) attempted(err error) {
	if err == nil {
		g.key = nil
	}
	g.reenroll = g.reenroll && reenrollUnreached(err)
}

// reenrollUnreached reports whether err is a re-enrollment of an
// expired identity that failed in transport, before the server
// answered.
func reenrollUnreached(err error) bool {
	var ne net.Error
	return errors.Is(err, agent.ErrCertificateExpired) && errors.As(err, &ne)
}

// failed logs why a connect failed and returns the error for the reconnect
// loop: with err as it is, that tries again.
func (g *expiryGuard) failed(err error, attempt int, elapsed time.Duration) error {
	// Approval gate: the agent is enrolled but the operator hasn't clicked
	// Approve yet. Don't spam the log with the full error chain: print a
	// single friendly status line and let the backoff retry.
	if errors.Is(err, link.ErrPendingApproval) {
		g.logger.Info("agent waiting for admin approval — ask an administrator to approve this host in the Web UI",
			slog.String("endpoint", g.endpoint),
			slog.Int("attempt", attempt),
		)
		return err
	}
	// Hard reject: the cert is dead from the server's perspective
	// (rejected, revoked, wrong project) or the agent has no server key to
	// authenticate the server. Stop retrying, unless the agent's own
	// certificate expired (see refused).
	if errors.Is(err, link.ErrApprovalRejected) || errors.Is(err, link.ErrLinkDenied) ||
		errors.Is(err, agent.ErrNoServerKey) || errors.Is(err, agent.ErrCertificateExpired) {
		return g.refused(err)
	}
	g.logger.Warn("agent bootstrap failed",
		slog.String("endpoint", g.endpoint),
		slog.Int("attempt", attempt),
		slog.Duration("elapsed", elapsed),
		slog.String("error", err.Error()),
	)
	return err
}

// refused handles a hard refusal: when the agent's own certificate has
// expired, a retry with the usual backoff while re-enrolling it has
// not reached the server, else an hourly retry; otherwise a permanent
// stop.
func (g *expiryGuard) refused(err error) error {
	if notAfter, expired := agent.IdentityExpired(g.root, time.Now()); expired &&
		(errors.Is(err, link.ErrLinkDenied) || errors.Is(err, agent.ErrCertificateExpired)) {
		g.key = activeKey(g.root)
		if g.reenroll {
			g.logger.Warn("agent certificate expired; re-enrolling with the install token could not reach the server, retrying",
				slog.String("endpoint", g.endpoint),
				slog.String("error", err.Error()),
			)
			return err
		}
		g.logger.Error("agent "+agent.ExpiredCertificateHelp(notAfter),
			slog.String("endpoint", g.endpoint),
			slog.String("error", err.Error()),
		)
		g.lock.release()
		return agent.RetryAfter(err, time.Hour)
	}
	g.logger.Error("agent cannot link to the server; obtain a fresh install command and re-enroll",
		slog.String("endpoint", g.endpoint),
		slog.String("error", err.Error()),
	)
	return agent.Permanent(err)
}

// activeKey is the public key of the active identity under root, nil
// when there is none.
func activeKey(root string) []byte {
	id, err := agent.LoadActiveIdentity(root)
	if err != nil {
		return nil
	}
	return id.PrivateKey.Public().(ed25519.PublicKey)
}

// activeKeyIs reports whether the active identity under root still has
// key. An identity that cannot be read counts as unchanged.
func activeKeyIs(root string, key []byte) bool {
	cur := activeKey(root)
	return cur == nil || bytes.Equal(cur, key)
}
