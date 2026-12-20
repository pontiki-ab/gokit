// Package pglock holds Postgres session advisory locks, so one process at a time migrates a
// database or runs a worker loop.
package pglock

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/pontiki-ab/gokit/v3/internal/backoff"
)

const (
	unlockTimeout       = 5 * time.Second
	defaultPollInterval = 5 * time.Second
)

// Option changes how Acquire and Run wait for the lock.
type Option func(*contender)

// WithPollInterval sets how long a waiting process sleeps between two tries to take the lock. The default is 5 s.
func WithPollInterval(d time.Duration) Option {
	return func(c *contender) { c.pollInterval = d }
}

// Lock is a session advisory lock on a connection of its own.
type Lock struct {
	conn   *sql.Conn
	key    int64
	logger *zap.Logger
}

// Acquire waits until this session holds the advisory lock key, or ctx ends. It holds a connection of its own.
func Acquire(ctx context.Context, db *sql.DB, key int64, logger *zap.Logger, opts ...Option) (*Lock, error) {
	l, _, err := newContender(db, key, logger, opts).acquire(ctx)
	return l, err
}

// contender is one process that queues for the advisory lock key.
type contender struct {
	db           *sql.DB
	key          int64
	logger       *zap.Logger
	pollInterval time.Duration
}

func newContender(db *sql.DB, key int64, logger *zap.Logger, opts []Option) contender {
	c := contender{db: db, key: key, logger: logger.With(zap.Int64("key", key)), pollInterval: defaultPollInterval}
	for _, opt := range opts {
		opt(&c)
	}
	return c
}

// acquire reports reached when Postgres answered on the new connection, so that Run can tell
// an outage from a failure after Postgres answered.
func (c contender) acquire(ctx context.Context) (l *Lock, reached bool, err error) {
	conn, err := c.db.Conn(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("open lock connection: %w", err)
	}
	if err := conn.PingContext(ctx); err != nil {
		_ = conn.Close()
		return nil, false, fmt.Errorf("open lock connection: %w", err)
	}

	// A blocking pg_advisory_lock keeps the backend active in one transaction and waiting on a lock
	// for as long as the holder lives. Postgres monitoring reports that as a stuck backend.
	// Between two tries the backend is idle.
	for waiting := false; ; waiting = true {
		var locked bool
		err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, c.key).Scan(&locked)
		if err != nil {
			_ = conn.Close()
			return nil, true, fmt.Errorf("take advisory lock: %w", err)
		}
		if locked {
			break
		}
		if !waiting {
			c.logger.Info("waiting for advisory lock")
		}
		if err := backoff.Sleep(ctx, c.pollInterval); err != nil {
			_ = conn.Close()
			return nil, true, fmt.Errorf("wait for advisory lock: %w", err)
		}
	}
	c.logger.Info("holding advisory lock")
	return &Lock{conn: conn, key: c.key, logger: c.logger}, true, nil
}

// Release unlocks within 5 s and returns the connection.
func (l *Lock) Release() {
	// conn.Close returns the session to the pool, so the lock must be released by hand. A
	// connection that broke is already gone, and Postgres released its lock.
	ctx, cancel := context.WithTimeout(context.Background(), unlockTimeout)
	defer cancel()
	_, err := l.conn.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, l.key)
	if err != nil && !errors.Is(err, sql.ErrConnDone) {
		l.logger.Warn("release advisory lock", zap.Error(err))
	}
	_ = l.conn.Close()
}
