package crawlhttp_test

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/pontiki-ab/gokit/v3/crawlhttp"
)

func testOptions() crawlhttp.Options {
	return crawlhttp.Options{AttemptTimeout: 5 * time.Second, RetryDelays: []time.Duration{0, 0}}
}

// send returns the status of the answer.
func send(t *testing.T, hc *http.Client, method, url string, header http.Header) int {
	t.Helper()

	var body io.Reader
	if method == http.MethodPost {
		body = strings.NewReader("{}")
	}
	req, err := http.NewRequestWithContext(t.Context(), method, url, body)
	require.NoError(t, err)
	maps.Copy(req.Header, header)
	resp, err := hc.Do(req)
	require.NoError(t, err)
	_, _ = io.Copy(io.Discard, resp.Body)
	require.NoError(t, resp.Body.Close())
	return resp.StatusCode
}

func TestNew_SendsBrowserHeaders(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		method string
		header http.Header
		want   map[string]string
	}{
		{
			name:   "page",
			method: http.MethodGet,
			want: map[string]string{
				"Accept":             "text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.9,application/json",
				"Accept-Encoding":    "gzip",
				"Accept-Language":    "sv-SE,sv;q=0.9,en-US;q=0.8,en;q=0.7",
				"Sec-Ch-Ua-Mobile":   "?0",
				"Sec-Ch-Ua-Platform": `"Windows"`,
				"Sec-Fetch-Dest":     "document",
				"Sec-Fetch-Mode":     "navigate",
				"Sec-Fetch-Site":     "none",
				"Sec-Fetch-User":     "?1",
			},
		},
		{
			name:   "post",
			method: http.MethodPost,
			want: map[string]string{
				"Accept":         "application/json,text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
				"Sec-Fetch-Mode": "",
			},
		},
		{
			name:   "request header wins",
			method: http.MethodGet,
			header: http.Header{"accept": {"*/*"}, "X-Api-Key": {"k"}},
			want:   map[string]string{"Accept": "*/*", "X-Api-Key": "k"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got http.Header
			srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Header }))
			t.Cleanup(srv.Close)

			send(t, crawlhttp.New(testOptions()), tt.method, srv.URL, tt.header)

			for k, v := range tt.want {
				require.Equal(t, v, got.Get(k), k)
			}
			require.Regexp(t, `^Mozilla/5\.0 \(Windows NT 10\.0; Win64; x64\) .* Chrome/1\d\d\.0\.0\.0 Safari/537\.36$`, got.Get("User-Agent"))
			require.Regexp(t, `^"Chromium";v="1\d\d", "Google Chrome";v="1\d\d", "Not_A Brand";v="99"$`, got.Get("Sec-Ch-Ua"))
		})
	}
}

func TestNew_Retries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		statuses   []int
		wantStatus int
		wantCalls  int32
	}{
		{name: "client error is not retried", statuses: []int{http.StatusForbidden}, wantStatus: http.StatusForbidden, wantCalls: 1},
		{name: "server error is retried", statuses: []int{http.StatusBadGateway}, wantStatus: http.StatusBadGateway, wantCalls: 3},
		{name: "too many requests is retried", statuses: []int{http.StatusTooManyRequests}, wantStatus: http.StatusTooManyRequests, wantCalls: 3},
		{name: "retry succeeds", statuses: []int{http.StatusServiceUnavailable, http.StatusOK}, wantStatus: http.StatusOK, wantCalls: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				n := int(calls.Add(1))
				w.WriteHeader(tt.statuses[min(n, len(tt.statuses))-1])
			}))
			t.Cleanup(srv.Close)

			status := send(t, crawlhttp.New(testOptions()), http.MethodPost, srv.URL, nil)

			require.Equal(t, tt.wantStatus, status)
			require.Equal(t, tt.wantCalls, calls.Load())
		})
	}
}

func TestNew_RetriesAnAttemptThatTimesOut(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			<-r.Context().Done()
		}
	}))
	t.Cleanup(srv.Close)

	status := send(t, crawlhttp.New(crawlhttp.Options{AttemptTimeout: 100 * time.Millisecond, RetryDelays: []time.Duration{0}}), http.MethodGet, srv.URL, nil)

	require.Equal(t, http.StatusOK, status)
	require.Equal(t, int32(2), calls.Load())
}

func TestNew_TimeoutCoversEveryAttempt(t *testing.T) {
	t.Parallel()

	hc := crawlhttp.New(crawlhttp.Options{AttemptTimeout: 2 * time.Second, RetryDelays: []time.Duration{time.Second, 3 * time.Second}})

	require.Equal(t, 10*time.Second, hc.Timeout)
}

func TestNew_WaitsBetweenRequestsToOneHost(t *testing.T) {
	t.Parallel()

	var (
		mu     sync.Mutex
		starts []time.Time
	)
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		mu.Lock()
		starts = append(starts, time.Now())
		mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	o := testOptions()
	o.HostInterval = 200 * time.Millisecond
	hc := crawlhttp.New(o)
	// The first request pays for the dial, which can take longer than the margin below.
	send(t, hc, http.MethodGet, srv.URL, nil)
	mu.Lock()
	starts = nil
	mu.Unlock()

	for range 3 {
		send(t, hc, http.MethodGet, srv.URL, nil)
	}

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, starts, 3)
	require.GreaterOrEqual(t, starts[1].Sub(starts[0]), 190*time.Millisecond)
	require.GreaterOrEqual(t, starts[2].Sub(starts[1]), 190*time.Millisecond)
}

func TestNew_GateEndsWithTheContext(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)
	hc := crawlhttp.New(crawlhttp.Options{AttemptTimeout: 5 * time.Second, HostInterval: time.Hour})
	send(t, hc, http.MethodGet, srv.URL, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	require.NoError(t, err)

	_, err = hc.Do(req) //nolint:bodyclose // Do fails, so there is no body

	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestTransport_AddsHeadersAndSendsThroughNext(t *testing.T) {
	t.Parallel()

	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Header }))
	t.Cleanup(srv.Close)
	var sent atomic.Int32
	next := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		sent.Add(1)
		return http.DefaultTransport.RoundTrip(r)
	})
	hc := &http.Client{Transport: crawlhttp.Transport(next)}

	send(t, hc, http.MethodGet, srv.URL, http.Header{"User-Agent": {"tales-ingest/1"}, "Sec-Ch-Ua": nil})

	require.Equal(t, int32(1), sent.Load())
	require.Equal(t, "tales-ingest/1", got.Get("User-Agent"))
	require.NotContains(t, got, "Sec-Ch-Ua", "a nil value drops the header")
	require.Equal(t, "navigate", got.Get("Sec-Fetch-Mode"))
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
