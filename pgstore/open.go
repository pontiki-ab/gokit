// Package pgstore holds the Postgres code that every service store shares: open, migrate, transactions, query
// helpers, constraint errors and paged lists.
package pgstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/stdlib"
	"go.uber.org/zap"

	"github.com/pontiki-ab/gokit/v3/pgretry"
)

const (
	// The window outlasts a CloudNativePG switchover, which leaves the cluster without a primary for about 10 s.
	pingWindow     = 30 * time.Second
	pingRetryFirst = time.Second
	pingRetryMax   = 10 * time.Second
)

// Open opens dsn through pgretry and pings it for up to 30 s. It caps the pool at maxConns, since all processes
// share max_connections. Every timestamptz it scans carries the UTC location.
func Open(ctx context.Context, dsn string, maxConns int, logger *zap.Logger) (*sql.DB, error) {
	db, err := pgretry.Open(dsn, logger, stdlib.OptionAfterConnect(scanTimestamptzInUTC))
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	db.SetMaxOpenConns(maxConns)
	db.SetMaxIdleConns(maxConns)
	db.SetConnMaxLifetime(time.Hour)

	if err := pingUntilUp(ctx, db, logger); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func scanTimestamptzInUTC(_ context.Context, conn *pgx.Conn) error {
	conn.TypeMap().RegisterType(&pgtype.Type{
		Name:  "timestamptz",
		OID:   pgtype.TimestamptzOID,
		Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC},
	})
	return nil
}

func pingUntilUp(ctx context.Context, db *sql.DB, logger *zap.Logger) error {
	ctx, cancel := context.WithTimeout(ctx, pingWindow)
	defer cancel()

	delay := pingRetryFirst
	for attempt := 1; ; attempt++ {
		err := db.PingContext(ctx)
		if err == nil {
			return nil
		}
		logger.Warn("ping postgres", zap.Int("attempt", attempt), zap.Error(err))

		select {
		case <-ctx.Done():
			return fmt.Errorf("ping postgres %d times: %w", attempt, err)
		case <-time.After(delay):
		}
		delay = min(delay*2, pingRetryMax)
	}
}
