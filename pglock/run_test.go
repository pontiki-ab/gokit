package pglock_test

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pontiki-ab/pgsandbox"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/pontiki-ab/gokit/v3/pglock"
	"github.com/pontiki-ab/gokit/v3/pgretry"
)

// Same major as the CloudNativePG clusters in offgrid-private.
const pgMajor = 19

const (
	testKey  int64 = 8253197440184024
	otherKey int64 = 8253197440184025
)

func newPostgres(t *testing.T) *sql.DB {
	t.Helper()

	return openDB(t, pgsandbox.New(t, pgMajor).DSN)
}

func openDB(t *testing.T, dsn string) *sql.DB {
	t.Helper()

	db, err := pgretry.Open(dsn, zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// withAppName sets the application_name that pg_stat_activity shows for each connection of dsn.
func withAppName(t *testing.T, dsn, name string) string {
	t.Helper()

	u, err := url.Parse(dsn)
	require.NoError(t, err)
	q := u.Query()
	q.Set("application_name", name)
	u.RawQuery = q.Encode()
	return u.String()
}

const thisDatabase = `(SELECT oid FROM pg_database WHERE datname = current_database())`

// holderPID returns the backend that holds an advisory lock in the database of db.
func holderPID(t *testing.T, db *sql.DB) int {
	t.Helper()

	var pid int
	require.NoError(t, db.QueryRowContext(t.Context(),
		`SELECT pid FROM pg_locks WHERE locktype = 'advisory' AND granted AND database = `+thisDatabase).Scan(&pid))
	return pid
}

// requireIdleBackend checks that backend pid runs no query, holds no transaction open and waits on no lock.
func requireIdleBackend(t *testing.T, db *sql.DB, pid int) {
	t.Helper()

	var state, waitEventType string
	var inTransaction bool
	require.NoError(t, db.QueryRowContext(t.Context(), `
		SELECT state, coalesce(wait_event_type, ''), xact_start IS NOT NULL
		FROM pg_stat_activity WHERE pid = $1`, pid).Scan(&state, &waitEventType, &inTransaction))
	require.Equal(t, "idle", state)
	require.NotEqual(t, "Lock", waitEventType)
	require.False(t, inTransaction)
}

func tryLock(t *testing.T, db *sql.DB, key int64) bool {
	t.Helper()

	conn, err := db.Conn(t.Context())
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()

	var locked bool
	require.NoError(t, conn.QueryRowContext(t.Context(), `SELECT pg_try_advisory_lock($1)`, key).Scan(&locked))
	if locked {
		_, err := conn.ExecContext(t.Context(), `SELECT pg_advisory_unlock($1)`, key)
		require.NoError(t, err)
	}
	return locked
}

// startRun runs Run on db with fn. stop cancels Run and waits for it to return.
func startRun(
	t *testing.T, db *sql.DB, logger *zap.Logger, fn func(ctx context.Context) error, opts ...pglock.Option,
) (stop func()) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		pglock.Run(ctx, db, testKey, logger, fn, opts...)
		close(done)
	}()

	stop = sync.OnceFunc(func() {
		cancel()
		<-done
	})
	t.Cleanup(stop)
	return stop
}

// reportCtx returns an fn that sends its context to ctxs and then works until that context ends.
func reportCtx(ctxs chan<- context.Context) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		select {
		case ctxs <- ctx:
		case <-ctx.Done():
		}
		<-ctx.Done()
		return nil
	}
}

func TestRun_HoldsLockUntilStopped(t *testing.T) {
	t.Parallel()

	db := newPostgres(t)
	ctxs := make(chan context.Context)
	stop := startRun(t, db, zap.NewNop(), reportCtx(ctxs))

	<-ctxs
	require.False(t, tryLock(t, db, testKey), "another session must not get the lock")
	require.True(t, tryLock(t, db, otherKey), "another key is independent")

	stop()
	require.True(t, tryLock(t, db, testKey), "the lock must be free after Run returns")
}

func TestRun_TwoCallsNeverOverlap(t *testing.T) {
	t.Parallel()

	db := newPostgres(t)
	var mu sync.Mutex
	inside, maxInside := 0, 0
	entered := make(chan int)
	fn := func(id int) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			mu.Lock()
			inside++
			maxInside = max(maxInside, inside)
			mu.Unlock()

			entered <- id
			<-ctx.Done()

			mu.Lock()
			inside--
			mu.Unlock()
			return nil
		}
	}
	poll := pglock.WithPollInterval(100 * time.Millisecond)
	stops := []func(){
		startRun(t, db, zap.NewNop(), fn(0), poll),
		startRun(t, db, zap.NewNop(), fn(1), poll),
	}

	first := <-entered
	select {
	case id := <-entered:
		t.Fatalf("run %d entered while run %d holds the lock", id, first)
	case <-time.After(500 * time.Millisecond):
	}

	stops[first]()
	second := <-entered
	require.NotEqual(t, first, second)
	stops[second]()

	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, 1, maxInside)
}

func TestRun_WaiterStaysIdle(t *testing.T) {
	t.Parallel()

	dsn := pgsandbox.New(t, pgMajor).DSN
	db := openDB(t, dsn)
	leaderCtxs := make(chan context.Context)
	startRun(t, db, zap.NewNop(), reportCtx(leaderCtxs))
	<-leaderCtxs

	const waiterApp = "pglock-waiter"
	core, logs := observer.New(zapcore.InfoLevel)
	startRun(t, openDB(t, withAppName(t, dsn, waiterApp)), zap.New(core), reportCtx(make(chan context.Context)),
		pglock.WithPollInterval(time.Hour))
	require.Eventually(t, func() bool { return logs.FilterMessage(waitMessage).Len() == 1 },
		10*time.Second, 10*time.Millisecond)

	requireIdleBackend(t, db, holderPID(t, db))
	var waiterPID int
	require.NoError(t, db.QueryRowContext(t.Context(),
		`SELECT pid FROM pg_stat_activity WHERE application_name = $1`, waiterApp).Scan(&waiterPID))
	requireIdleBackend(t, db, waiterPID)
	var waiting int
	require.NoError(t, db.QueryRowContext(t.Context(),
		`SELECT count(*) FROM pg_locks WHERE NOT granted AND database = `+thisDatabase).Scan(&waiting))
	require.Zero(t, waiting, "no backend may wait on a lock")
}

func TestRun_WaiterTakesLockWithinOnePoll(t *testing.T) {
	t.Parallel()

	const poll = 2 * time.Second
	tests := []struct {
		name string
		// end makes the leader lose the lock.
		end func(t *testing.T, db *sql.DB, stopLeader func())
	}{
		{
			name: "leader stops",
			end:  func(_ *testing.T, _ *sql.DB, stopLeader func()) { stopLeader() },
		},
		{
			name: "leader connection dies",
			end: func(t *testing.T, db *sql.DB, _ func()) {
				t.Helper()
				_, err := db.ExecContext(t.Context(), `SELECT pg_terminate_backend($1)`, holderPID(t, db))
				require.NoError(t, err)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dsn := pgsandbox.New(t, pgMajor).DSN
			db := openDB(t, dsn)
			leaderCtxs := make(chan context.Context)
			stopLeader := startRun(t, openDB(t, dsn), zap.NewNop(), reportCtx(leaderCtxs))
			leader := <-leaderCtxs

			core, logs := observer.New(zapcore.InfoLevel)
			waiterCtxs := make(chan context.Context)
			startRun(t, openDB(t, dsn), zap.New(core), reportCtx(waiterCtxs), pglock.WithPollInterval(poll))
			require.Eventually(t, func() bool { return logs.FilterMessage(waitMessage).Len() == 1 },
				10*time.Second, 10*time.Millisecond)

			tt.end(t, db, stopLeader)
			select {
			case <-waiterCtxs:
			case <-time.After(poll + time.Second):
				t.Fatal("the waiter did not take the lock within one poll interval")
			}

			select {
			case <-leader.Done():
			case <-time.After(15 * time.Second):
				t.Fatal("the leader kept working after it lost the lock")
			}
		})
	}
}

func requireNoCall(t *testing.T, ctxs <-chan context.Context) {
	t.Helper()

	synctest.Wait()
	select {
	case <-ctxs:
		t.Fatal("called fn without the lock")
	default:
	}
}

const (
	retryMessage = "advisory lock unavailable, retrying"
	waitMessage  = "waiting for advisory lock"
)

func TestRun_ReacquiresLockAfterSwitchover(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		pg := &fakePostgres{}
		db := sql.OpenDB(pg)
		defer func() { _ = db.Close() }()
		core, logs := observer.New(zapcore.InfoLevel)
		ctxs := make(chan context.Context)
		stop := startRun(t, db, zap.New(core), reportCtx(ctxs))

		first := <-ctxs
		pg.stop()
		<-first.Done()

		time.Sleep(2 * time.Minute)
		requireNoCall(t, ctxs)

		pg.start()
		second := <-ctxs
		require.NoError(t, second.Err())
		require.True(t, pg.locked())

		stop()
		require.False(t, pg.locked())

		entries := logs.FilterMessage(retryMessage).All()
		require.NotEmpty(t, entries)
		require.Equal(t, zapcore.InfoLevel, entries[0].Level)
		require.Equal(t, zapcore.ErrorLevel, entries[len(entries)-1].Level)
		for _, e := range entries {
			unavailable, ok := e.ContextMap()["unavailableFor"].(time.Duration)
			require.True(t, ok)
			require.Equal(t, unavailable >= time.Minute, e.Level == zapcore.ErrorLevel, "%s after %s", e.Level, unavailable)
		}
	})
}

func TestRun_WaitsWhileAnotherProcessHoldsTheLock(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		pg := &fakePostgres{}
		db := sql.OpenDB(pg)
		defer func() { _ = db.Close() }()
		core, logs := observer.New(zapcore.InfoLevel)
		ctxs := make(chan context.Context)
		stop := startRun(t, db, zap.New(core), reportCtx(ctxs))

		first := <-ctxs
		pg.stop()
		<-first.Done()
		pg.start()

		other := sql.OpenDB(pg)
		defer func() { _ = other.Close() }()
		conn, err := other.Conn(t.Context())
		require.NoError(t, err)
		defer func() { _ = conn.Close() }()
		var locked bool
		require.NoError(t, conn.QueryRowContext(t.Context(), `SELECT pg_try_advisory_lock($1)`, testKey).Scan(&locked))
		require.True(t, locked)

		time.Sleep(2 * time.Minute)
		requireNoCall(t, ctxs)
		require.Equal(t, 1, logs.FilterMessage(retryMessage).Len(), "waiting for the lock is no failure")
		require.Equal(t, 1, logs.FilterMessage(waitMessage).Len(), "Run logs the wait once, not on every poll")

		_, err = conn.ExecContext(t.Context(), `SELECT pg_advisory_unlock($1)`, testKey)
		require.NoError(t, err)
		unlocked := time.Now()
		second := <-ctxs
		require.NoError(t, second.Err())
		require.LessOrEqual(t, time.Since(unlocked), 5*time.Second, "Run takes the lock within one poll interval")

		stop()
	})
}

func TestRun_QueuesAgainWhenFnReturns(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		pg := &fakePostgres{}
		db := sql.OpenDB(pg)
		defer func() { _ = db.Close() }()
		core, logs := observer.New(zapcore.WarnLevel)
		errRecover := errors.New("recover interrupted jobs")
		calls := make(chan context.Context)
		holder := reportCtx(calls)
		first := true
		stop := startRun(t, db, zap.New(core), func(ctx context.Context) error {
			if first {
				first = false
				return errRecover
			}
			return holder(ctx)
		})

		synctest.Wait()
		require.False(t, pg.locked(), "Run releases the lock when fn returns")
		require.Equal(t, 1, logs.Len())
		entry := logs.All()[0]
		require.Equal(t, retryMessage, entry.Message)
		require.Equal(t, zapcore.WarnLevel, entry.Level)
		require.Equal(t, time.Second, entry.ContextMap()["retryIn"])
		require.Equal(t, errRecover.Error(), entry.ContextMap()["error"])

		time.Sleep(time.Second - time.Nanosecond)
		requireNoCall(t, calls)
		time.Sleep(time.Nanosecond)
		<-calls
		require.True(t, pg.locked())

		stop()
	})
}

func TestAcquire(t *testing.T) {
	t.Parallel()

	db := newPostgres(t)
	l, err := pglock.Acquire(t.Context(), db, testKey, zap.NewNop())
	require.NoError(t, err)
	require.False(t, tryLock(t, db, testKey))

	l.Release()
	require.True(t, tryLock(t, db, testKey))
}

func TestAcquire_StopsWhenContextEnds(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		db := sql.OpenDB(&fakePostgres{})
		defer func() { _ = db.Close() }()
		held, err := pglock.Acquire(t.Context(), db, testKey, zap.NewNop())
		require.NoError(t, err)
		defer held.Release()

		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		_, err = pglock.Acquire(ctx, db, testKey, zap.NewNop())
		require.ErrorIs(t, err, context.DeadlineExceeded)
	})
}
