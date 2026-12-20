package httpserver_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/cors"
	"github.com/stretchr/testify/require"

	"github.com/pontiki-ab/gokit/v3/httpserver"
)

func TestCORS(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		method        string
		origin        string
		requestMethod string
		wantStatus    int
		wantAllow     string
		wantNext      bool
	}{
		{name: "preflight from allowed origin", method: "OPTIONS", origin: "https://app.example", requestMethod: "POST", wantStatus: 204, wantAllow: "https://app.example"},
		{name: "preflight from other origin", method: "OPTIONS", origin: "https://evil.example", requestMethod: "POST", wantStatus: 204},
		{name: "actual request from allowed origin", method: "GET", origin: "https://app.example", wantStatus: 200, wantAllow: "https://app.example", wantNext: true},
		{name: "actual request from other origin", method: "GET", origin: "https://evil.example", wantStatus: 200, wantNext: true},
		{name: "OPTIONS without request method", method: "OPTIONS", origin: "https://app.example", wantStatus: 200, wantAllow: "https://app.example", wantNext: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var nextCalled bool
			next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { nextCalled = true })
			h := httpserver.CORS(cors.Options{
				AllowedOrigins: []string{"https://app.example"},
				AllowedMethods: []string{http.MethodGet, http.MethodPost},
			})(next)

			req := newRequest(t, tt.method, "/x")
			req.Header.Set("Origin", tt.origin)
			if tt.requestMethod != "" {
				req.Header.Set("Access-Control-Request-Method", tt.requestMethod)
			}

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			require.Equal(t, tt.wantStatus, rec.Code)
			require.Equal(t, tt.wantAllow, rec.Header().Get("Access-Control-Allow-Origin"))
			require.Equal(t, tt.wantNext, nextCalled)
		})
	}
}

func TestCORSOrigins(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		origins   []string
		wantAllow string
	}{
		{name: "nil list allows no origin"},
		{name: "empty list allows no origin", origins: []string{}},
		{name: "star allows every origin", origins: []string{"*"}, wantAllow: "*"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
			h := httpserver.CORS(cors.Options{AllowedOrigins: tt.origins})(next)

			req := newRequest(t, http.MethodGet, "/x")
			req.Header.Set("Origin", "https://any.example")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			require.Equal(t, tt.wantAllow, rec.Header().Get("Access-Control-Allow-Origin"))
		})
	}
}
