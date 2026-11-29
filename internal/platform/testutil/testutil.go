// Package testutil provides a migrated, clean test database for integration tests.
package testutil

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/librechair/librechair/internal/platform/db"
)

var migrateOnce sync.Once

// DB returns a pool on TEST_DATABASE_URL (default: local librechair_test) with all app tables truncated.
// Tests using it must not run in parallel with each other across packages; go test runs packages
// in parallel, so each call takes an advisory lock held until the test ends.
func DB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://localhost:5432/librechair_test?sslmode=disable"
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Skipf("test database unavailable: %v", err)
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock(424242)"); err != nil {
		t.Fatal(err)
	}
	migrateOnce.Do(func() {
		if err := db.Migrate(ctx, pool); err != nil {
			t.Fatalf("migrate: %v", err)
		}
	})
	if _, err := pool.Exec(ctx, `DO $$ DECLARE r record; BEGIN
		FOR r IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename NOT LIKE 'goose%' AND tablename NOT LIKE 'river_migration%'
		LOOP EXECUTE 'TRUNCATE TABLE ' || quote_ident(r.tablename) || ' CASCADE'; END LOOP; END $$`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(ctx, "SELECT pg_advisory_unlock(424242)")
		conn.Release()
		pool.Close()
	})
	return pool
}
