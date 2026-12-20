package httpserver_test

import (
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/pontiki-ab/gokit/v3/httpserver"
)

func TestWriteJSON(t *testing.T) {
	t.Parallel()

	core, logs := observer.New(zap.DebugLevel)
	rec := httptest.NewRecorder()
	r := newRequest(t, http.MethodPost, "/things")

	httpserver.WriteJSON(rec, r, zap.New(core), http.StatusCreated, map[string]string{"id": "a1"})

	require.Equal(t, http.StatusCreated, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.JSONEq(t, `{"id":"a1"}`, rec.Body.String())
	require.Zero(t, logs.Len())
}

func TestWriteJSON_EncodeFailure(t *testing.T) {
	t.Parallel()

	core, logs := observer.New(zap.DebugLevel)
	rec := httptest.NewRecorder()
	r := newRequest(t, http.MethodPost, "/things")

	httpserver.WriteJSON(rec, r, zap.New(core), http.StatusOK, map[string]float64{"x": math.Inf(1)})

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
	require.JSONEq(t, `{"type":"about:blank","title":"Internal Server Error","status":500,"detail":null,"instance":"/things","code":null}`, rec.Body.String())

	entries := logs.All()
	require.Len(t, entries, 1)
	require.Equal(t, zap.ErrorLevel, entries[0].Level)
	require.Equal(t, "encode response", entries[0].Message)
	require.Equal(t, "POST", entries[0].ContextMap()["method"])
	require.Equal(t, "/things", entries[0].ContextMap()["path"])
	require.Contains(t, entries[0].ContextMap(), "error")
}
