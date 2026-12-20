package pgstore

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"net/http"
	"time"

	migrate "github.com/rubenv/sql-migrate"
	"go.uber.org/zap"

	"github.com/pontiki-ab/gokit/v3/pglock"
)

// MigrationsDir is the directory of fsys that Migrate reads.
const MigrationsDir = "migrations"

// Migrate applies the pending sql-migrate files in the migrations directory of fsys. It holds the advisory lock
// lockKey while it runs, because sql-migrate does no locking. It needs two connections of the pool.
func Migrate(ctx context.Context, db *sql.DB, fsys fs.FS, lockKey int64, logger *zap.Logger) error {
	dir, err := fs.Sub(fsys, MigrationsDir)
	if err != nil {
		return fmt.Errorf("migrations dir: %w", err)
	}

	// A migration holds the lock for seconds, so a short poll costs little and speeds up the start.
	l, err := pglock.Acquire(ctx, db, lockKey, logger, pglock.WithPollInterval(time.Second))
	if err != nil {
		return err
	}
	defer l.Release() //nolint:contextcheck // Release unlocks with a timeout of its own, also after ctx ends.

	src := migrate.HttpFileSystemMigrationSource{FileSystem: http.FS(dir)}
	n, err := migrate.ExecContext(ctx, db, "postgres", src, migrate.Up)
	if err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	logger.Info("migrations applied", zap.Int("count", n))
	return nil
}
