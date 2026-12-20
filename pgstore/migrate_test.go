package pgstore_test

import (
	"os"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/pontiki-ab/pgsandbox"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/pontiki-ab/gokit/v3/pgstore"
)

const lockKey int64 = 5_118_276_640_931_209

func TestMigrate_AppliesPendingFilesOnce(t *testing.T) {
	t.Parallel()

	db, err := pgstore.Open(t.Context(), pgsandbox.New(t, pgMajor).DSN, 2, zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	for _, want := range []int64{2, 0} {
		core, logs := observer.New(zapcore.InfoLevel)
		require.NoError(t, pgstore.Migrate(t.Context(), db, os.DirFS("testdata"), lockKey, zap.New(core)))

		applied := logs.FilterMessage("migrations applied").All()
		require.Len(t, applied, 1)
		require.Equal(t, want, applied[0].ContextMap()["count"])
	}

	rows, err := db.QueryContext(t.Context(), `SELECT id FROM gorp_migrations ORDER BY id`)
	require.NoError(t, err)
	ids, err := pgstore.Collect(rows, func(s pgstore.Scanner) (string, error) {
		var id string
		return id, s.Scan(&id)
	})
	require.NoError(t, err)
	require.Equal(t, []string{"001_items.sql", "002_bookings.sql"}, ids)
}

func TestMigrate_ParallelCallsApplyEachFileOnce(t *testing.T) {
	t.Parallel()

	dsn := pgsandbox.New(t, pgMajor).DSN
	core, logs := observer.New(zapcore.InfoLevel)

	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			db, err := pgstore.Open(t.Context(), dsn, 2, zap.NewNop())
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = db.Close() }()
			if err := pgstore.Migrate(t.Context(), db, os.DirFS("testdata"), lockKey, zap.New(core)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()

	var total int64
	for _, e := range logs.FilterMessage("migrations applied").All() {
		n, ok := e.ContextMap()["count"].(int64)
		require.True(t, ok)
		total += n
	}
	require.Equal(t, int64(2), total)
}

func TestMigrate_FailsWithoutMigrationsDir(t *testing.T) {
	t.Parallel()

	db, err := pgstore.Open(t.Context(), pgsandbox.New(t, pgMajor).DSN, 2, zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	err = pgstore.Migrate(t.Context(), db, fstest.MapFS{}, lockKey, zap.NewNop())
	require.Error(t, err)
}
