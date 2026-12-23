package storage

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
)

// saveHostAddresses keeps by which MACs and IP addresses others see a host.
// reported are all of them, or none for an agent that does not say: then what
// is known of h is added.
func saveHostAddresses(ctx context.Context, tx *sql.Tx, h *Host, reported []string) error {
	want := reported
	if len(want) == 0 {
		want = []string{h.PrimaryMAC, h.PrimaryIP}
	}
	want = slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(want))), func(a string) bool { return a == "" })
	stored, err := queryTxStrings(ctx, tx, `SELECT address FROM host_addresses WHERE host_id = ? ORDER BY address`, h.ID)
	if err != nil {
		return fmt.Errorf("host_addresses: %w", err)
	}
	// Every connect reports them, and they rarely change.
	slices.Sort(stored)
	if len(want) == 0 || slices.Equal(stored, want) {
		return nil
	}
	rows := make([][]any, len(want))
	for i, a := range want {
		rows[i] = []any{h.ID, a}
	}
	if len(reported) > 0 {
		return replaceRows(ctx, tx, "host_addresses", "host_id, address", h.ID, rows)
	}
	_, err = insertRows(ctx, tx, "host_addresses", "host_id, address", "ON CONFLICT(host_id, address) DO NOTHING", rows)
	return err
}

func queryTxStrings(ctx context.Context, tx *sql.Tx, q string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return scanStrings(rows)
}
