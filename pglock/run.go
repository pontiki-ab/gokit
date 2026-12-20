package pglock

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/pontiki-ab/gokit/v3/internal/backoff"
)

const (
	pingInterval = 5 * time.Second
	retryFirst   = time.Second
	retryMax     = 10 * time.Second
	// A CloudNativePG switchover leaves the cluster without a primary for about 10 s.
	// An outage longer than this is no switchover, so it logs at error level.
	errorAfter = time.Minute
)

var (
	errReturned = errors.New("lock holder returned")
	errConnLost = errors.New("advisory lock connection lost")
)

// Run calls fn while this process holds key, until ctx ends. While another process holds key, Run tries
// again every poll interval. It pings the lock connection every 5 s, cancels fn's context when a ping fails,
// and queues again with backoff from 1 s to 10 s.
// When fn returns before ctx ends, Run releases the lock, logs fn's error and queues again after 1 s.
func Run(
	ctx context.Context, db *sql.DB, key int64, logger *zap.Logger, fn func(ctx context.Context) error, opts ...Option,
) {
	c := newContender(db, key, logger, opts)
	var failingSince time.Time
	attempt := 0
	for {
		reached, err := c.runLocked(ctx, fn)
		if ctx.Err() != nil {
			return
		}

		// A failure after Postgres answered starts a new outage.
		now := time.Now()
		if reached || failingSince.IsZero() {
			failingSince, attempt = now, 0
		}
		attempt++
		delay := backoff.Ceiling(retryFirst, retryMax, attempt)
		// A lost connection is a switchover until errorAfter. A failure of fn itself is a warning.
		log := c.logger.Info
		switch {
		case now.Sub(failingSince) >= errorAfter:
			log = c.logger.Error
		case reached && !errors.Is(err, errConnLost):
			log = c.logger.Warn
		}
		log("advisory lock unavailable, retrying",
			zap.Duration("unavailableFor", now.Sub(failingSince)), zap.Duration("retryIn", delay), zap.Error(err))

		if backoff.Sleep(ctx, delay) != nil {
			return
		}
	}
}

func (c contender) runLocked(ctx context.Context, fn func(ctx context.Context) error) (reached bool, err error) {
	l, reached, err := c.acquire(ctx)
	if err != nil {
		return reached, err
	}
	defer l.Release() //nolint:contextcheck // the unlock must run after ctx ends

	fnCtx, cancel := context.WithCancelCause(ctx)
	var wg sync.WaitGroup
	wg.Go(func() { l.watch(fnCtx, cancel) })
	err = fn(fnCtx)
	cancel(errReturned)
	wg.Wait()

	if cause := context.Cause(fnCtx); !errors.Is(cause, errReturned) {
		return true, fmt.Errorf("lock holder stopped: %w", cause)
	}
	if err != nil {
		return true, err
	}
	return true, errReturned
}

func (l *Lock) watch(ctx context.Context, cancel context.CancelCauseFunc) {
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		// A cancelled ctx would make pgx close the connection mid-ping, and Release would then fail.
		pingCtx, cancelPing := context.WithTimeout(context.WithoutCancel(ctx), unlockTimeout)
		err := l.conn.PingContext(pingCtx)
		cancelPing()
		if err != nil {
			cancel(fmt.Errorf("%w: %w", errConnLost, err))
			return
		}
	}
}
