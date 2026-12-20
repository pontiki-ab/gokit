package ratelimit_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/pontiki-ab/gokit/v3/ratelimit"
	"github.com/stretchr/testify/require"
)

func policy(rule, window string, quota, count int, reset time.Duration) ratelimit.Policy {
	return ratelimit.Policy{Rule: rule, Window: window, Quota: quota, Seconds: 60, Count: count, Reset: reset}
}

func TestResult_SetHeaders(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		policies   []ratelimit.Policy
		wantPolicy string
		wantLimit  string
	}{
		{
			name:       "fewest remaining wins",
			policies:   []ratelimit.Policy{policy("key", "minute", 180, 168, 26300*time.Millisecond), policy("key", "hour", 2000, 1900, time.Hour)},
			wantPolicy: `"key-minute";q=180;w=60, "key-hour";q=2000;w=60`,
			wantLimit:  `"key-minute";r=12;t=27`,
		},
		{
			name:       "a tie goes to the later reset",
			policies:   []ratelimit.Policy{policy("a", "minute", 10, 5, time.Second), policy("b", "minute", 10, 5, 2*time.Second)},
			wantPolicy: `"a-minute";q=10;w=60, "b-minute";q=10;w=60`,
			wantLimit:  `"b-minute";r=5;t=2`,
		},
		{
			name:       "an exceeded policy wins",
			policies:   []ratelimit.Policy{policy("a", "minute", 10, 11, time.Second), policy("b", "minute", 10, 20, 2*time.Second), policy("c", "minute", 10, 12, time.Second)},
			wantPolicy: `"a-minute";q=10;w=60, "b-minute";q=10;w=60, "c-minute";q=10;w=60`,
			wantLimit:  `"b-minute";r=0;t=2`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := http.Header{}

			ratelimit.Result{Policies: tt.policies}.SetHeaders(h)

			require.Equal(t, tt.wantPolicy, h.Get("Ratelimit-Policy"))
			require.Equal(t, tt.wantLimit, h.Get("Ratelimit"))
		})
	}
}

func TestResult_EmptyWritesNoHeaders(t *testing.T) {
	t.Parallel()
	h := http.Header{}

	ratelimit.Result{}.SetHeaders(h)

	require.Empty(t, h)
}

func TestResult_MergeKeepsBothAndLeavesTheReceiver(t *testing.T) {
	t.Parallel()
	a := ratelimit.Result{Policies: []ratelimit.Policy{policy("a", "minute", 1, 1, time.Second)}}
	b := ratelimit.Result{Policies: []ratelimit.Policy{policy("b", "minute", 1, 2, time.Second)}}

	merged := a.Merge(b)

	require.Len(t, merged.Policies, 2)
	require.Len(t, a.Policies, 1)
	blocking, ok := merged.Blocking()
	require.True(t, ok)
	require.Equal(t, "b-minute", blocking.Name())
}
