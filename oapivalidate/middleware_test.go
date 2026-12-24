package oapivalidate_test

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/pontiki-ab/gokit/v3/httpserver"
	"github.com/pontiki-ab/gokit/v3/oapivalidate"
)

const spec = `
openapi: 3.0.3
info: {title: test, version: "1"}
servers:
  - url: https://api.example.com
security:
  - bearer: []
components:
  securitySchemes:
    bearer: {type: http, scheme: bearer}
paths:
  /items:
    post:
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              additionalProperties: false
              required: [name]
              properties:
                name: {type: string, pattern: "^[a-z]+$"}
                size: {type: integer, minimum: 1}
                color: {type: string, enum: [red, blue], default: red}
      responses:
        "204": {description: created}
  /items/{id}:
    get:
      parameters:
        - {name: id, in: path, required: true, schema: {type: integer}}
      responses:
        "204": {description: found}
`

func TestMiddleware(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
		wantDetail string
	}{
		{name: "valid body", method: http.MethodPost, path: "/api/items", body: `{"name":"abc","size":2}`, wantStatus: http.StatusNoContent},
		{name: "valid parameter", method: http.MethodGet, path: "/api/items/7", wantStatus: http.StatusNoContent},
		{name: "unknown path", method: http.MethodGet, path: "/api/nothing", wantStatus: http.StatusNotFound, wantDetail: "no such route"},
		{name: "wrong method", method: http.MethodDelete, path: "/api/items", wantStatus: http.StatusMethodNotAllowed, wantDetail: "method not allowed on this route"},
		{name: "body over limit", method: http.MethodPost, path: "/api/items", body: `{"name":"` + strings.Repeat("a", 100) + `"}`, wantStatus: http.StatusRequestEntityTooLarge},
		{name: "broken JSON", method: http.MethodPost, path: "/api/items", body: `{"name":`, wantStatus: http.StatusBadRequest},
		{name: "missing property", method: http.MethodPost, path: "/api/items", body: `{"size":2}`, wantStatus: http.StatusBadRequest},
		{name: "wrong type", method: http.MethodPost, path: "/api/items", body: `{"name":1}`, wantStatus: http.StatusBadRequest},
		{name: "bad parameter", method: http.MethodGet, path: "/api/items/x", wantStatus: http.StatusBadRequest},
		{name: "pattern", method: http.MethodPost, path: "/api/items", body: `{"name":"ABC"}`, wantStatus: http.StatusUnprocessableEntity},
		{name: "minimum", method: http.MethodPost, path: "/api/items", body: `{"name":"abc","size":0}`, wantStatus: http.StatusUnprocessableEntity},
		{name: "enum", method: http.MethodPost, path: "/api/items", body: `{"name":"abc","color":"green"}`, wantStatus: http.StatusUnprocessableEntity},
		{name: "unknown property", method: http.MethodPost, path: "/api/items", body: `{"name":"abc","x":1}`, wantStatus: http.StatusUnprocessableEntity},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			newHandler(t).ServeHTTP(rec, newRequest(t, tt.method, tt.path, tt.body))

			require.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())

			if tt.wantStatus == http.StatusNoContent {
				return
			}

			require.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))

			var p httpserver.Problem
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &p))
			require.Equal(t, "about:blank", p.Type)
			require.Equal(t, http.StatusText(tt.wantStatus), p.Title)
			require.Equal(t, tt.wantStatus, p.Status)
			require.Equal(t, tt.path, p.Instance)
			require.NotContains(t, p.Detail, "\n")

			if tt.wantDetail != "" {
				require.Equal(t, tt.wantDetail, p.Detail)
			} else {
				require.NotEmpty(t, p.Detail)
			}
		})
	}
}

func TestMiddleware_KeepsBody(t *testing.T) {
	t.Parallel()

	const body = `{"name":"abc"}`

	var (
		gotPath string
		gotBody []byte
	)

	h := newMiddleware(t, zap.NewNop())(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNoContent)
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newRequest(t, http.MethodPost, "/api/items", body))

	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Equal(t, "/api/items", gotPath)
	require.JSONEq(t, body, string(gotBody), "the color default must not reach the handler")
}

// The validator reads the body for the security rules first, so it takes the broken connection for a failure of its own.
func TestMiddleware_BrokenConnection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		stop func(conn *net.TCPConn) error
	}{
		{name: "body ends too early", stop: (*net.TCPConn).CloseWrite},
		{name: "body never ends", stop: func(*net.TCPConn) error { return nil }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			core, logs := observer.New(zap.DebugLevel)
			server := httptest.NewUnstartedServer(newMiddleware(t, zap.New(core))(http.NotFoundHandler()))
			server.Config.ReadTimeout = 200 * time.Millisecond
			server.Start()
			t.Cleanup(server.Close)

			conn, err := new(net.Dialer).DialContext(t.Context(), "tcp", server.Listener.Addr().String())
			require.NoError(t, err)
			t.Cleanup(func() { _ = conn.Close() })

			_, err = io.WriteString(conn, "POST /api/items HTTP/1.1\r\nHost: test\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{")
			require.NoError(t, err)

			tcp, ok := conn.(*net.TCPConn)
			require.True(t, ok)
			require.NoError(t, tt.stop(tcp))

			res, err := http.ReadResponse(bufio.NewReader(conn), nil)
			require.NoError(t, err)

			defer res.Body.Close()

			require.Equal(t, http.StatusInternalServerError, res.StatusCode)
			require.Empty(t, logs.All())
		})
	}
}

func newHandler(t *testing.T) http.Handler {
	t.Helper()

	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	validate := newMiddleware(t, zap.NewNop())(next)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 64)
		validate.ServeHTTP(w, r)
	})
}

func newMiddleware(t *testing.T, logger *zap.Logger) func(http.Handler) http.Handler {
	t.Helper()

	doc, err := openapi3.NewLoader().LoadFromData([]byte(spec))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(t.Context()))

	return oapivalidate.Middleware(doc, oapivalidate.Options{Prefix: "/api", Logger: logger})
}

func newRequest(t *testing.T, method, path, body string) *http.Request {
	t.Helper()

	r := httptest.NewRequestWithContext(t.Context(), method, "http://localhost"+path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}

	return r
}
