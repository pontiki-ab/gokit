// Package pgstoretest hands a test its own Postgres database, migrated with pgstore.Migrate. It is for tests only.
package pgstoretest

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pontiki-ab/pgsandbox"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/pontiki-ab/gokit/v3/pgstore"
)

// The blueprint database belongs to one pgsandbox build, and advisory locks are per database, so any key works.
const blueprintLockKey int64 = 1

// NewDB returns a database on Postgres major, migrated from the migrations directory of fsys, that only this test
// sees. pgsandbox drops it when the test ends. The pool holds up to 4 connections.
func NewDB(tb testing.TB, major int, fsys fs.FS) *sql.DB {
	tb.Helper()

	migrateBlueprint := func(ctx context.Context, conn *pgx.Conn) error {
		return migrateDSN(ctx, conn.Config().ConnString(), fsys)
	}
	sandbox := pgsandbox.New(tb, major, pgsandbox.Migrate(migrationsKey(tb, fsys), migrateBlueprint))

	db, err := pgstore.Open(tb.Context(), sandbox.DSN, 4, zap.NewNop())
	require.NoError(tb, err)
	tb.Cleanup(func() { _ = db.Close() })
	return db
}

// migrateDSN runs pgstore.Migrate rather than pgsandbox.Migrations, so every clone carries the sql-migrate
// bookkeeping table as production does.
func migrateDSN(ctx context.Context, dsn string, fsys fs.FS) error {
	db, err := pgstore.Open(ctx, dsn, 2, zap.NewNop())
	if err != nil {
		return fmt.Errorf("open blueprint: %w", err)
	}
	defer func() { _ = db.Close() }()

	if err := pgstore.Migrate(ctx, db, fsys, blueprintLockKey, zap.NewNop()); err != nil {
		return fmt.Errorf("migrate blueprint: %w", err)
	}
	return nil
}

// migrationsKey changes whenever a migration file changes, so pgsandbox never reuses a stale blueprint.
func migrationsKey(tb testing.TB, fsys fs.FS) string {
	tb.Helper()

	h := sha256.New()
	err := fs.WalkDir(fsys, pgstore.MigrationsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(fsys, path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		h.Write([]byte(path))
		h.Write(body)
		return nil
	})
	require.NoError(tb, err)
	return hex.EncodeToString(h.Sum(nil))[:16]
}
