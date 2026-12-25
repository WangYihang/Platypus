package server

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/api"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The production wiring of the file transfer routes records each
// finished transfer once: FileArchiveDeps.Activity used to be
// left unset, so completions wrote no activity row.
func TestTransferAuditWiringRecordsCompletion(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rec := activity.New(db)
	deps := withTransferAudit(api.FileArchiveDeps{}, rec)
	if deps.Activity == nil {
		t.Fatal("FileArchiveDeps.Activity is not wired")
	}
	at := time.Now().UTC()
	deps.Activity.Finished(&storage.FileTransfer{
		ID: "ft-1", ProjectID: storage.DefaultProjectID, HostID: "h-1", UserID: "u-1",
		Status: storage.TransferStatusDone, BytesTransferred: 42, FinishedAt: &at,
	}, "upload.file", "/srv/x", nil)
	rec.Close()

	rows, _, err := db.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{"upload.file"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Outcome != storage.OutcomeSuccess || rows[0].ActorUser != "u-1" || rows[0].TargetLabel != "/srv/x" {
		t.Fatalf("rows = %+v", rows)
	}
}
