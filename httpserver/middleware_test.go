package httpserver_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/pontiki-ab/gokit/v3/httpserver"
)

func newRouter(logger *zap.Logger) *chi.Mux {
	r := chi.NewRouter()
	r.Use(httpserver.Middleware(logger)...)
	r.Get("/hello", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Seen-Id", middleware.GetReqID(r.Context()))
		_, _ = w.Write([]byte("hello"))
	})
	r.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })

	return r
}

func TestMiddleware_LogsRequest(t *testing.T) {
	t.Parallel()

	core, logs := observer.New(zap.InfoLevel)
	rec := httptest.NewRecorder()
	req := newRequest(t, http.MethodGet, "/hello")
	req.Header.Set("X-Request-ID", "req-1")

	newRouter(zap.New(core)).ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "req-1", rec.Header().Get("X-Seen-Id"))

	entries := logs.All()
	require.Len(t, entries, 1)
	require.Equal(t, "request", entries[0].Message)

	fields := entries[0].ContextMap()
	require.Equal(t, "GET", fields["method"])
	require.Equal(t, "/hello", fields["path"])
	require.EqualValues(t, 200, fields["status"])
	require.EqualValues(t, 5, fields["bytes"])
	require.Equal(t, "req-1", fields["request_id"])
	require.Contains(t, fields, "duration")
}

func TestRequestLogger_LogsRoutePattern(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		path string
		want string
	}{
		{name: "matched route", path: "/v1/brands/123", want: "/v1/brands/{id}"},
		{name: "unknown path", path: "/nope", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			core, logs := observer.New(zap.InfoLevel)
			r := chi.NewRouter()
			r.Use(httpserver.Middleware(zap.New(core))...)
			r.Get("/v1/brands/{id}", func(http.ResponseWriter, *http.Request) {})

			r.ServeHTTP(httptest.NewRecorder(), newRequest(t, http.MethodGet, tt.path))

			entries := logs.All()
			require.Len(t, entries, 1)
			require.Equal(t, tt.want, entries[0].ContextMap()["route"])
		})
	}
}

type innerKey struct{}

func TestAddLogFields(t *testing.T) {
	t.Parallel()

	core, logs := observer.New(zap.InfoLevel)
	r := chi.NewRouter()
	r.Use(httpserver.Middleware(zap.New(core))...)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			httpserver.AddLogFields(r.Context(), zap.Int("api_key_id", 7))
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), innerKey{}, "inner")))
		})
	})
	r.Get("/hello", func(_ http.ResponseWriter, r *http.Request) {
		httpserver.AddLogFields(r.Context(), zap.String("plan", "full"))
	})

	r.ServeHTTP(httptest.NewRecorder(), newRequest(t, http.MethodGet, "/hello"))

	entries := logs.All()
	require.Len(t, entries, 1)
	fields := entries[0].ContextMap()
	require.EqualValues(t, 7, fields["api_key_id"])
	require.Equal(t, "full", fields["plan"])
	require.Equal(t, "/hello", fields["path"])
}

func TestAddLogFields_OutsideMiddleware(t *testing.T) {
	t.Parallel()

	require.NotPanics(t, func() { httpserver.AddLogFields(t.Context(), zap.Int("api_key_id", 7)) })
}

func TestMiddleware_GeneratesRequestID(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	newRouter(zap.NewNop()).ServeHTTP(rec, newRequest(t, http.MethodGet, "/hello"))

	require.NotEmpty(t, rec.Header().Get("X-Seen-Id"))
}

func TestMiddleware_RecoversPanic(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		upgrade  bool
		wantBody string
	}{
		{name: "plain request", wantBody: `{"type":"about:blank","title":"Internal Server Error","status":500,"detail":null,"instance":"/boom","code":null}` + "\n"},
		{name: "upgrade request gets no problem", upgrade: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			core, logs := observer.New(zap.InfoLevel)
			rec := httptest.NewRecorder()
			req := newRequest(t, http.MethodGet, "/boom")
			req.Header.Set("X-Request-ID", "req-1")
			if tt.upgrade {
				req.Header.Set("Connection", "Upgrade")
			}

			newRouter(zap.New(core)).ServeHTTP(rec, req)

			require.Equal(t, tt.wantBody, rec.Body.String())

			entries := logs.All()
			require.Len(t, entries, 2)

			require.Equal(t, zap.ErrorLevel, entries[0].Level)
			require.Equal(t, "panic", entries[0].Message)
			fields := entries[0].ContextMap()
			require.Equal(t, "boom", fields["panic"])
			require.Equal(t, "req-1", fields["request_id"])
			require.Equal(t, "/boom", fields["path"])
			require.Contains(t, fields["stack"], "middleware_test.go")

			require.Equal(t, "request", entries[1].Message)
			if !tt.upgrade {
				require.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
				require.EqualValues(t, 500, entries[1].ContextMap()["status"])
			}
		})
	}
}

func TestMiddleware_RepanicsAbortHandler(t *testing.T) {
	t.Parallel()

	r := chi.NewRouter()
	r.Use(httpserver.Middleware(zap.NewNop())...)
	r.Get("/abort", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })

	require.PanicsWithValue(t, http.ErrAbortHandler, func() {
		r.ServeHTTP(httptest.NewRecorder(), newRequest(t, http.MethodGet, "/abort"))
	})
}
