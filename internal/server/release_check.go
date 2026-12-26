package server

import (
	"context"
	"net/http"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/releases"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/pkg/version"
)

const (
	releaseCheckEvery = 24 * time.Hour
	// releaseCheckPoll is how soon a change of the setting has an effect.
	releaseCheckPoll = 10 * time.Minute
)

// releaseCheck asks GitHub once a day whether a new version is out. Time and
// answer are in the database, so that a restart or another replica does not
// ask again.
type releaseCheck struct {
	db         *storage.DB
	settings   *settings.Registry
	releaseURL string
	running    string
	now        func() time.Time
	// tried since this start.
	tried bool
}

// Run is a task of the leader.
func (r *releaseCheck) Run(ctx context.Context) {
	if !version.IsRelease(r.running) || r.releaseURL == "" || r.releaseURL == "off" {
		return
	}
	tick := time.NewTicker(releaseCheckPoll)
	defer tick.Stop()
	for {
		r.checkIfDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (r *releaseCheck) checkIfDue(ctx context.Context) {
	if version.Edition != "" || !r.settings.NewVersionNotice() { // the releases are of the open edition
		return
	}
	var known storage.NewVersion
	if _, err := r.db.State(ctx, storage.StateNewVersion, &known); err != nil {
		log.L.Debug("release_check_failed", "error", err.Error())
		return
	}
	// Without a time of the answer, from before v2.8.0, ask at once.
	if r.now().Sub(known.CheckedAt) < releaseCheckEvery && (r.tried || !known.AnsweredAt.IsZero()) {
		return
	}
	r.tried = true
	// After a failure too: the next try is a day later, with the old answer.
	known.CheckedAt = r.now()
	if err := r.ask(ctx, &known); err != nil {
		log.L.Debug("release_check_failed", "error", err.Error())
	} else {
		known.AnsweredAt = known.CheckedAt
	}
	if err := r.db.SetState(ctx, storage.StateNewVersion, known); err != nil {
		log.L.Debug("release_check_failed", "error", err.Error())
	}
}

func (r *releaseCheck) ask(ctx context.Context, known *storage.NewVersion) error {
	newest, err := releases.Newest(ctx, &http.Client{Timeout: 30 * time.Second}, version.Repo, r.running)
	if err != nil {
		return err
	}
	// What is known of the same version stays when its release.json fails today.
	if newest != known.Version {
		known.Version, known.SecureFrom = newest, ""
	}
	if newest == "" {
		return nil
	}
	client, err := releases.ClientFor(r.releaseURL, version.Repo, newest)
	if err != nil {
		return err
	}
	release, err := client.Release(ctx, newest)
	if err != nil {
		return err
	}
	known.SecureFrom = release.SecureFrom
	return nil
}
