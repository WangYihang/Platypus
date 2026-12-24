package server

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// recordRestored tells the activity log of the restored database where it is
// from: the rows of the upload are in the one that was replaced.
func recordRestored(restores *backup.Incoming) {
	if done := restores.JustRestored(); done != nil {
		operations.RecordServerEvent(context.Background(), "server.restore", map[string]any{
			"version": done.Version, "made_at": done.At.Format(time.RFC3339),
		})
	}
}

// finishRestore replaces the data of the stopped server with the backup that
// was uploaded, if there is one, and starts it again unless it was told to
// stop meanwhile. If the restore fails, the old data stays.
func finishRestore(signaled context.Context, db *storage.DB, restores *backup.Incoming, env []string) {
	if !restores.Restoring() {
		return
	}
	ctx := context.Background()
	// An admin may have been created in the moment of the confirmation.
	n, err := db.Users().Count(ctx)
	if err == nil && n > 0 {
		err = errors.New("the server got an account meanwhile")
	}
	if err := restores.Finish(ctx, errors.Join(err, db.Close())); err != nil {
		log.Error("restore: %v", err)
	}
	if signaled.Err() == nil {
		startAgain(env)
	}
}

// startAgain runs the server anew with what it was started with. Where that
// fails, whatever keeps it running has to: it ends as failed.
func startAgain(env []string) {
	exe, err := os.Executable()
	if err == nil {
		log.L.Info("server_starting_again")
		err = replaceProcess(exe, os.Args, env)
	}
	log.Error("start again: %v; start the server yourself", err)
	os.Exit(1)
}
