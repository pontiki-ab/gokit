package ratelimit_test

import (
	"net"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/pontiki-ab/gokit/v3/ratelimit"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// start is 30 seconds into a minute, so a minute window has 30 seconds left.
var start = time.Date(2026, 10, 11, 12, 0, 30, 0, time.UTC)

// testTimeout is far above ratelimit.Timeout, so a busy test machine does not make the
// limiter fail open.
const testTimeout = 5 * time.Second

type env struct {
	limiter *ratelimit.Limiter
	redis   *miniredis.Miniredis
	errors  prometheus.Counter

	mu  sync.Mutex
	now time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr(), ContextTimeoutEnabled: true, MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })

	e := &env{redis: mr, errors: newCounter()}
	e.limiter = ratelimit.New(ratelimit.Config{
		Client: client, Namespace: "test", Errors: e.errors, Logger: zap.NewNop(), Timeout: testTimeout, Now: e.clock,
	})
	e.set(start)
	return e
}

func (e *env) clock() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.now
}

// set moves the limiter clock and the miniredis clock, which decides key expiry, to now.
func (e *env) set(now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now = now
	e.redis.SetTime(now)
}

//nolint:ireturn // Config takes the interface
func newCounter() prometheus.Counter {
	return prometheus.NewCounter(prometheus.CounterOpts{Name: "errors_total", Help: "Limiter errors."})
}

func ipRule(subject string) ratelimit.Rule {
	return ratelimit.Rule{Name: "ip", Subject: subject, Windows: []ratelimit.Window{ratelimit.Minute(3), ratelimit.Hour(100)}}
}

func TestLimiter_BlocksAtTheQuota(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	rule := ipRule("192.0.2.1")

	for i := range 3 {
		_, blocked := e.limiter.Allow(t.Context(), rule).Blocking()
		require.False(t, blocked, "request %d is within the quota", i+1)
	}

	blocking, blocked := e.limiter.Allow(t.Context(), rule).Blocking()
	require.True(t, blocked)
	require.Equal(t, "ip-minute", blocking.Name())
	require.Equal(t, 3, blocking.Quota)
	require.Equal(t, 30, blocking.ResetSeconds())
}

func TestLimiter_HourWindowResetsOnTheHour(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	rule := ratelimit.Rule{Name: "key", Subject: "42", Windows: []ratelimit.Window{ratelimit.Minute(10), ratelimit.Hour(2)}}

	e.set(time.Date(2026, 10, 11, 12, 58, 0, 0, time.UTC))
	e.limiter.Allow(t.Context(), rule)
	e.set(time.Date(2026, 10, 11, 12, 59, 10, 0, time.UTC))
	e.limiter.Allow(t.Context(), rule)

	e.set(time.Date(2026, 10, 11, 12, 59, 59, 0, time.UTC))
	blocking, blocked := e.limiter.Allow(t.Context(), rule).Blocking()
	require.True(t, blocked)
	require.Equal(t, "key-hour", blocking.Name())
	require.Equal(t, 1, blocking.ResetSeconds())

	e.set(time.Date(2026, 10, 11, 13, 0, 0, 0, time.UTC))
	result := e.limiter.Allow(t.Context(), rule)
	_, blocked = result.Blocking()
	require.False(t, blocked, "the hour window resets at :00")
	require.Equal(t, 1, result.Policies[1].Count)
}

func TestLimiter_CountsRequestsOverTheQuota(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	rule := ipRule("192.0.2.1")

	for range 4 {
		e.limiter.Allow(t.Context(), rule)
	}
	minute := e.limiter.Allow(t.Context(), rule).Policies[0]
	require.Equal(t, 5, minute.Count)
	require.Equal(t, 0, minute.Remaining())

	e.set(start.Add(30 * time.Second))
	minute = e.limiter.Allow(t.Context(), rule).Policies[0]
	require.Equal(t, 1, minute.Count, "the blocked requests do not carry over into the next minute")
}

func TestLimiter_ExpiresCountersAtTheWindowEnd(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	e.limiter.Allow(t.Context(), ipRule("192.0.2.1"))

	keys := e.redis.Keys()
	require.Len(t, keys, 2)
	ttls := map[time.Duration]bool{}
	for _, k := range keys {
		ttls[e.redis.TTL(k)] = true
	}
	require.Equal(t, map[time.Duration]bool{30 * time.Second: true, 59*time.Minute + 30*time.Second: true}, ttls)
}

func TestLimiter_PolicyState(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	result := e.limiter.Allow(t.Context(),
		ratelimit.Rule{Name: "key", Subject: "42", Windows: []ratelimit.Window{ratelimit.Minute(180), ratelimit.Hour(2000)}},
		ratelimit.Rule{Name: "route", Subject: "42", Windows: []ratelimit.Window{ratelimit.Minute(10)}},
	)

	minuteEnd := time.Date(2026, 10, 11, 12, 1, 0, 0, time.UTC)
	hourEnd := time.Date(2026, 10, 11, 13, 0, 0, 0, time.UTC)
	require.Equal(t, []ratelimit.Policy{
		{Rule: "key", Window: "minute", Quota: 180, Seconds: 60, Count: 1, Reset: 30 * time.Second, ResetAt: minuteEnd},
		{Rule: "key", Window: "hour", Quota: 2000, Seconds: 3600, Count: 1, Reset: 59*time.Minute + 30*time.Second, ResetAt: hourEnd},
		{Rule: "route", Window: "minute", Quota: 10, Seconds: 60, Count: 1, Reset: 30 * time.Second, ResetAt: minuteEnd},
	}, result.Policies)
}

func TestLimiter_KeepsSubjectsAndNamespacesApart(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	e.limiter.Allow(t.Context(), ipRule("192.0.2.1"))
	require.Equal(t, 1, e.limiter.Allow(t.Context(), ipRule("192.0.2.2")).Policies[0].Count)

	client := redis.NewClient(&redis.Options{Addr: e.redis.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	other := ratelimit.New(ratelimit.Config{
		Client: client, Namespace: "other", Errors: newCounter(), Logger: zap.NewNop(), Timeout: testTimeout, Now: e.clock,
	})
	require.Equal(t, 1, other.Allow(t.Context(), ipRule("192.0.2.1")).Policies[0].Count)
}

func TestLimiter_NoWindowsCountsNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)

	result := e.limiter.Allow(t.Context(), ratelimit.Rule{Name: "ip", Subject: "192.0.2.1"})

	require.Empty(t, result.Policies)
	require.Empty(t, e.redis.Keys())
}

func TestLimiter_FailsOpen(t *testing.T) {
	t.Parallel()

	hang, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	accepted := make(chan net.Conn, 10)
	t.Cleanup(func() {
		_ = hang.Close()
		for conn := range accepted {
			_ = conn.Close()
		}
	})
	go func() {
		defer close(accepted)
		for {
			conn, err := hang.Accept()
			if err != nil {
				return
			}
			accepted <- conn
		}
	}()

	tests := []struct {
		name string
		addr func(t *testing.T) string
	}{
		{"redis down", func(t *testing.T) string {
			t.Helper()
			mr := miniredis.RunT(t)
			addr := mr.Addr()
			mr.Close()
			return addr
		}},
		{"redis does not answer within 50 ms", func(*testing.T) string { return hang.Addr().String() }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client, err := ratelimit.NewClient(t.Context(), "redis://"+tt.addr(t)+"/0", zap.NewNop())
			require.NoError(t, err)
			t.Cleanup(func() { _ = client.Close() })
			errs := newCounter()
			limiter := ratelimit.New(ratelimit.Config{Client: client, Namespace: "test", Errors: errs, Logger: zap.NewNop()})

			begin := time.Now()
			result := limiter.Allow(t.Context(), ipRule("192.0.2.1"))

			require.Less(t, time.Since(begin), time.Second)
			require.Empty(t, result.Policies)
			_, blocked := result.Blocking()
			require.False(t, blocked)
			require.InDelta(t, 1.0, testutil.ToFloat64(errs), 0)
		})
	}
}

func TestNewClient_RejectsABadURL(t *testing.T) {
	t.Parallel()

	_, err := ratelimit.NewClient(t.Context(), "http://localhost", zap.NewNop())

	require.Error(t, err)
}
