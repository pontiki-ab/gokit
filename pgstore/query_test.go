package pgstore_test

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pontiki-ab/gokit/v3/pgstore"
)

func TestWithTx(t *testing.T) {
	t.Parallel()

	errStop := errors.New("stop")
	tests := []struct {
		name      string
		fnErr     error
		wantItems []item
	}{
		{name: "commits when fn returns nil", wantItems: []item{{ID: 1, Name: "a"}}},
		{name: "rolls back when fn fails", fnErr: errStop},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			db := newDB(t)
			err := pgstore.WithTx(t.Context(), db, func(tx *sql.Tx) error {
				if _, err := tx.ExecContext(t.Context(), `INSERT INTO items (id, name) VALUES (1, 'a')`); err != nil {
					return fmt.Errorf("insert item: %w", err)
				}
				return tt.fnErr
			})
			require.ErrorIs(t, err, tt.fnErr)

			got, err := pgstore.Query(t.Context(), db, scanItem, `SELECT id, name FROM items`)
			require.NoError(t, err)
			require.Equal(t, tt.wantItems, got)
		})
	}
}

func TestQuery(t *testing.T) {
	t.Parallel()

	db := newDB(t)
	insertItems(t, db, "a", "b", "c")

	got, err := pgstore.Query(t.Context(), db, scanItem, `SELECT id, name FROM items WHERE id >= $1 ORDER BY id`, 2)
	require.NoError(t, err)
	require.Equal(t, []item{{ID: 2, Name: "b"}, {ID: 3, Name: "c"}}, got)

	_, err = pgstore.Query(t.Context(), db, scanItem, `SELECT id, name FROM missing`)
	require.Error(t, err)

	errScan := errors.New("scan")
	_, err = pgstore.Query(t.Context(), db, func(pgstore.Scanner) (item, error) { return item{}, errScan },
		`SELECT id, name FROM items`)
	require.ErrorIs(t, err, errScan)
}

type itemID int

func (id itemID) String() string { return string(rune('a' + id)) }

func TestStrings(t *testing.T) {
	t.Parallel()

	require.Equal(t, []string{"a", "c"}, pgstore.Strings([]itemID{0, 2}))
	require.Equal(t, []string{}, pgstore.Strings[itemID](nil))
}
