package api

import (
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// NewDBTransferRecorder is the production TransferRecorder: it writes
// to the file_transfers table through the operation layer, and is
// safe to share across many in-flight transfers.
func NewDBTransferRecorder(db *storage.DB) TransferRecorder {
	return operations.NewTransferRecorder(db)
}
