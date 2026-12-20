package pgstoretest_test

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"

	"github.com/pontiki-ab/gokit/v3/pgstoretest"
)

// Same major as the CloudNativePG clusters in offgrid-private.
const pgMajor = 19

func TestNewDB_MigratesAndIsolates(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{
		"migrations/001_notes.sql": {Data: []byte("-- +migrate Up\nCREATE TABLE notes (id integer);\n-- +migrate Down\nDROP TABLE notes;\n")},
	}
	a := pgstoretest.NewDB(t, pgMajor, fsys)
	b := pgstoretest.NewDB(t, pgMajor, fsys)

	_, err := a.ExecContext(t.Context(), `INSERT INTO notes (id) VALUES (1)`)
	require.NoError(t, err)

	var applied, notes int
	require.NoError(t, b.QueryRowContext(t.Context(), `SELECT count(*) FROM gorp_migrations`).Scan(&applied))
	require.NoError(t, b.QueryRowContext(t.Context(), `SELECT count(*) FROM notes`).Scan(&notes))
	require.Equal(t, 1, applied)
	require.Zero(t, notes)
}
