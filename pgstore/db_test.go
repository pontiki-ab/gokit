package pgstore_test

import (
	"database/sql"
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pontiki-ab/gokit/v3/pgstore"
	"github.com/pontiki-ab/gokit/v3/pgstoretest"
)

// Same major as the CloudNativePG clusters in offgrid-private.
const pgMajor = 19

// newDB returns a database migrated from testdata/migrations: table items with a unique name, and table bookings
// with a foreign key to items and an exclusion constraint on its time range.
func newDB(t *testing.T) *sql.DB {
	t.Helper()
	return pgstoretest.NewDB(t, pgMajor, os.DirFS("testdata"))
}

func insertItems(t *testing.T, db *sql.DB, names ...string) {
	t.Helper()

	for i, name := range names {
		_, err := db.ExecContext(t.Context(), `INSERT INTO items (id, name) VALUES ($1, $2)`, i+1, name)
		require.NoError(t, err)
	}
}

type item struct {
	ID   int
	Name string
}

func scanItem(s pgstore.Scanner) (item, error) {
	var it item
	if err := s.Scan(&it.ID, &it.Name); err != nil {
		return item{}, fmt.Errorf("scan item: %w", err)
	}
	return it, nil
}
