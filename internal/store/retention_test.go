package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestPruneBeforeRemovesOnlyExpiredData(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "retention.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	old := now.Add(-10 * 24 * time.Hour).Format(time.RFC3339Nano)
	fresh := now.Add(-time.Hour).Format(time.RFC3339Nano)
	records := []IngestRecord{
		// "old" lives only in an expired session; "shared" also has a fresh trace.
		{Type: RecordTrace, Trace: &Trace{ID: "old", Name: "old", SessionID: "gone", Timestamp: old}},
		{Type: RecordObservation, Observation: &Observation{ID: "old-span", TraceID: "old", StartTime: old}},
		{Type: RecordScore, Score: &Score{ID: "old-score", TraceID: "old", Name: "q", Timestamp: old}},
		{Type: RecordTrace, Trace: &Trace{ID: "old-shared", SessionID: "shared", Timestamp: old}},
		{Type: RecordTrace, Trace: &Trace{ID: "new", SessionID: "shared", Timestamp: fresh}},
		{Type: RecordObservation, Observation: &Observation{ID: "new-span", TraceID: "new", StartTime: fresh}},
		{Type: RecordTrace, Trace: &Trace{ID: "no-time"}},
	}
	if _, err := st.Ingest(ctx, records); err != nil {
		t.Fatal(err)
	}

	removed, err := st.PruneBefore(ctx, now.Add(-7*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if removed != 2 {
		t.Errorf("removed = %d, want 2", removed)
	}
	checks := []struct {
		table, id string
		kept      bool
	}{
		{"traces", "old", false},
		{"observations", "old-span", false},
		{"scores", "old-score", false},
		{"traces", "old-shared", false},
		{"sessions", "gone", false},
		{"traces", "new", true},
		{"observations", "new-span", true},
		{"sessions", "shared", true},
		{"traces", "no-time", true},
	}
	for _, check := range checks {
		var id string
		err := st.DB().QueryRowContext(ctx, "SELECT id FROM "+check.table+" WHERE id = ?", check.id).Scan(&id)
		kept := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
		if kept != check.kept {
			t.Errorf("%s %q kept = %v, want %v", check.table, check.id, kept, check.kept)
		}
	}
}

func TestPruneBeforeDeletesInBatches(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "batches.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	total := pruneBatch*2 + 7
	records := make([]IngestRecord, 0, total)
	for i := range total {
		records = append(records, IngestRecord{Type: RecordTrace, Trace: &Trace{
			ID:        "t" + time.Duration(i).String(),
			Timestamp: old.Add(time.Duration(i) * time.Second).Format(time.RFC3339),
		}})
	}
	if _, err := st.Ingest(ctx, records); err != nil {
		t.Fatal(err)
	}
	removed, err := st.PruneBefore(ctx, old.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if removed != total {
		t.Errorf("removed = %d, want %d", removed, total)
	}
}
