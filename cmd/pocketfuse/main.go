package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/open-ai-sdk/pocketfuse/internal/server"
	"github.com/open-ai-sdk/pocketfuse/internal/store"
)

func main() {
	dbPath := env("POCKETFUSE_DB_PATH", "./pocketfuse.db")
	if dbPath != ":memory:" {
		if parent := filepath.Dir(dbPath); parent != "." && parent != "" {
			if err := os.MkdirAll(parent, 0o755); err != nil {
				log.Fatalf("create database directory: %v", err)
			}
		}
	}
	ctx := context.Background()
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		log.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()
	retentionDays, err := strconv.Atoi(env("POCKETFUSE_RETENTION_DAYS", "7"))
	if err != nil || retentionDays < 0 {
		log.Fatalf("POCKETFUSE_RETENTION_DAYS must be a whole number of days, 0 to keep everything")
	}

	address := env("POCKETFUSE_HOST", "127.0.0.1") + ":" + env("POCKETFUSE_PORT", "7625")
	httpServer := &http.Server{Addr: address, Handler: server.New(db).Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 45 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 60 * time.Second}
	shutdownCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	if retentionDays > 0 {
		go pruneLoop(shutdownCtx, db, time.Duration(retentionDays)*24*time.Hour)
	}
	go func() {
		<-shutdownCtx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdown)
	}()
	log.Printf("pocketfuse listening on http://%s (db=%s)", address, dbPath)
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// pruneLoop removes data older than retention at startup and then hourly, so
// the database stays small enough for its indexes to stay in memory.
func pruneLoop(ctx context.Context, db *store.Store, retention time.Duration) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		removed, err := db.PruneBefore(ctx, time.Now().Add(-retention))
		switch {
		case err != nil && ctx.Err() == nil:
			log.Printf("prune traces older than %s: %v", retention, err)
		case removed > 0:
			log.Printf("pruned %d traces older than %s", removed, retention)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
