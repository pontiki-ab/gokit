package ratelimit_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pontiki-ab/gokit/v3/httpserver"
	"github.com/pontiki-ab/gokit/v3/ratelimit"
	"github.com/stretchr/testify/require"
)

func serve(t *testing.T, h http.Handler, method, ip string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, "/things", nil)
	req.Header.Set("Cf-Connecting-Ip", ip)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestMiddleware_AnswersTooManyRequestsOverTheQuota(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	calls := 0
	h := ratelimit.Middleware(e.limiter, "ip", httpserver.ClientIP, ratelimit.Minute(2), ratelimit.Hour(100))(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls++; w.WriteHeader(http.StatusNoContent) }))

	first := serve(t, h, http.MethodGet, "192.0.2.1")
	require.Equal(t, http.StatusNoContent, first.Code)
	require.Equal(t, `"ip-minute";q=2;w=60, "ip-hour";q=100;w=3600`, first.Header().Get("Ratelimit-Policy"))
	require.Equal(t, `"ip-minute";r=1;t=30`, first.Header().Get("Ratelimit"))
	require.Equal(t, http.StatusNoContent, serve(t, h, http.MethodGet, "192.0.2.1").Code)

	blocked := serve(t, h, http.MethodGet, "192.0.2.1")

	require.Equal(t, http.StatusTooManyRequests, blocked.Code)
	require.Equal(t, 2, calls)
	require.Equal(t, "30", blocked.Header().Get("Retry-After"))
	require.Equal(t, `"ip-minute";r=0;t=30`, blocked.Header().Get("Ratelimit"))
	require.Equal(t, "application/problem+json", blocked.Header().Get("Content-Type"))
	var body map[string]any
	require.NoError(t, json.Unmarshal(blocked.Body.Bytes(), &body))
	require.Equal(t, ratelimit.ProblemCode, body["code"])
	require.Equal(t, "/things", body["instance"])
	require.Equal(t, "more than 2 requests per minute. The limit resets at 2026-10-11T12:01:00Z", body["detail"])

	require.Equal(t, http.StatusNoContent, serve(t, h, http.MethodGet, "192.0.2.2").Code, "another subject has its own counter")
}

func TestMiddleware_SkipsWhatItCannotCount(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	h := ratelimit.Middleware(e.limiter, "ip", httpserver.ClientIP, ratelimit.Minute(1))(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))

	for range 3 {
		require.Equal(t, http.StatusNoContent, serve(t, h, http.MethodOptions, "192.0.2.1").Code)
	}
	empty := ratelimit.Middleware(e.limiter, "key", func(*http.Request) string { return "" }, ratelimit.Minute(1))(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for range 3 {
		rec := serve(t, empty, http.MethodGet, "192.0.2.1")
		require.Equal(t, http.StatusNoContent, rec.Code)
		require.Empty(t, rec.Header().Get("Ratelimit"))
	}
	require.Empty(t, e.redis.Keys())
}

func TestMiddleware_ResetsWhenTheWindowEnds(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	h := ratelimit.Middleware(e.limiter, "ip", httpserver.ClientIP, ratelimit.Minute(1))(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))

	require.Equal(t, http.StatusNoContent, serve(t, h, http.MethodGet, "192.0.2.1").Code)
	require.Equal(t, http.StatusTooManyRequests, serve(t, h, http.MethodGet, "192.0.2.1").Code)

	e.set(start.Add(30 * time.Second))

	require.Equal(t, http.StatusNoContent, serve(t, h, http.MethodGet, "192.0.2.1").Code)
}
