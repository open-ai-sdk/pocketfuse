package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// pruneBatch bounds how many traces one delete transaction removes. The store
// runs on a single connection, so small batches let ingestion interleave with
// a large cleanup instead of waiting for all of it.
const pruneBatch = 500

// PruneBefore deletes traces whose timestamp is before cutoff, together with
// their observations and scores, then sessions that no longer have any trace
// and were last updated before cutoff. It returns the number of traces
// removed.
//
// Without pruning the database grows for as long as traces arrive; once its
// indexes no longer fit in memory every upsert reads index pages from disk.
// Traces without a timestamp are kept. Freed pages are reused by later
// inserts, so the file stops growing but does not shrink.
func (s *Store) PruneBefore(ctx context.Context, cutoff time.Time) (int, error) {
	// Ingested timestamps are UTC RFC3339, so text order matches time order
	// at the second granularity retention needs.
	bound := cutoff.UTC().Format(time.RFC3339)
	removed := 0
	for {
		ids, err := s.expiredTraceIDs(ctx, bound)
		if err != nil {
			return removed, err
		}
		if len(ids) == 0 {
			break
		}
		if err := s.deleteTraces(ctx, ids); err != nil {
			return removed, err
		}
		removed += len(ids)
		if len(ids) < pruneBatch {
			break
		}
	}
	if _, err := s.db.ExecContext(ctx, `
		DELETE FROM sessions
		WHERE last_updated_at <> '' AND last_updated_at < ?
		  AND NOT EXISTS (SELECT 1 FROM traces WHERE traces.session_id = sessions.id)`, bound); err != nil {
		return removed, fmt.Errorf("prune sessions: %w", err)
	}
	return removed, nil
}

func (s *Store) expiredTraceIDs(ctx context.Context, bound string) ([]any, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id FROM traces
		WHERE timestamp <> '' AND timestamp < ?
		ORDER BY timestamp
		LIMIT ?`, bound, pruneBatch)
	if err != nil {
		return nil, fmt.Errorf("find expired traces: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []any
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan expired trace: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate expired traces: %w", err)
	}
	// The store runs on one connection, so the rows must be closed first.
	return ids, rows.Close()
}

func (s *Store) deleteTraces(ctx context.Context, ids []any) (err error) {
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin prune: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	for _, statement := range []string{
		"DELETE FROM observations WHERE trace_id IN (" + placeholders + ")",
		"DELETE FROM scores WHERE trace_id IN (" + placeholders + ")",
		"DELETE FROM traces WHERE id IN (" + placeholders + ")",
	} {
		if _, err = tx.ExecContext(ctx, statement, ids...); err != nil {
			return fmt.Errorf("prune traces: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit prune: %w", err)
	}
	return nil
}
