package pgstore_test

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pontiki-ab/gokit/v3/pgstore"
)

func TestIsConflict_UniqueViolation(t *testing.T) {
	t.Parallel()

	db := newDB(t)
	insertItems(t, db, "a")
	_, err := db.ExecContext(t.Context(), `
		INSERT INTO bookings (id, item_id, during) VALUES (1, 1, '[2026-01-01 10:00Z, 2026-01-01 11:00Z)')`)
	require.NoError(t, err)

	tests := []struct {
		name           string
		query          string
		wantConflict   bool
		wantConstraint string
	}{
		{
			name:           "unique",
			query:          `INSERT INTO items (id, name) VALUES (2, 'a')`,
			wantConflict:   true,
			wantConstraint: "items_name_key",
		},
		{
			name:         "foreign key",
			query:        `INSERT INTO bookings (id, item_id, during) VALUES (2, 9, '[2026-01-02 10:00Z, 2026-01-02 11:00Z)')`,
			wantConflict: true,
		},
		{
			name:         "exclusion",
			query:        `INSERT INTO bookings (id, item_id, during) VALUES (2, 1, '[2026-01-01 10:30Z, 2026-01-01 12:00Z)')`,
			wantConflict: true,
		},
		{
			name:  "not null",
			query: `INSERT INTO items (id) VALUES (3)`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := db.ExecContext(t.Context(), tt.query)
			require.Error(t, err)
			require.Equal(t, tt.wantConflict, pgstore.IsConflict(err))

			constraint, ok := pgstore.UniqueViolation(err)
			require.Equal(t, tt.wantConstraint != "", ok)
			require.Equal(t, tt.wantConstraint, constraint)
		})
	}
}

func TestIsConflict_OtherErrors(t *testing.T) {
	t.Parallel()

	require.False(t, pgstore.IsConflict(sql.ErrNoRows))
	_, ok := pgstore.UniqueViolation(sql.ErrNoRows)
	require.False(t, ok)
}
