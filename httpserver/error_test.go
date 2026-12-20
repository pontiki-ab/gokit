package httpserver_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/pontiki-ab/gokit/v3/fault"
	"github.com/pontiki-ab/gokit/v3/httpserver"
)

func TestWriteError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		err       error
		gone      bool
		wantBody  string
		wantLevel *zapcore.Level
	}{
		{
			name:     "malformed",
			err:      fault.New(fault.ErrMalformed, "x", "bad name"),
			wantBody: `{"type":"about:blank","title":"Bad Request","status":400,"detail":"bad name","instance":"/things","code":"things_failed"}`,
		},
		{
			name:     "not found",
			err:      fault.New(fault.ErrNotFound, "x", "no such thing"),
			wantBody: `{"type":"about:blank","title":"Not Found","status":404,"detail":"no such thing","instance":"/things","code":"things_failed"}`,
		},
		{
			name:     "conflict",
			err:      fault.New(fault.ErrConflict, "x", "name taken"),
			wantBody: `{"type":"about:blank","title":"Conflict","status":409,"detail":"name taken","instance":"/things","code":"things_failed"}`,
		},
		{
			name:     "too large",
			err:      &http.MaxBytesError{Limit: 5},
			wantBody: `{"type":"about:blank","title":"Request Entity Too Large","status":413,"detail":null,"instance":"/things","code":"things_failed"}`,
		},
		{
			name:      "internal hides detail and code",
			err:       fault.New(errors.New("job"), "x", "secret"),
			wantBody:  `{"type":"about:blank","title":"Internal Server Error","status":500,"detail":null,"instance":"/things","code":null}`,
			wantLevel: new(zapcore.ErrorLevel),
		},
		{
			name:      "unclassified error",
			err:       errors.New("boom"),
			wantBody:  `{"type":"about:blank","title":"Internal Server Error","status":500,"detail":null,"instance":"/things","code":null}`,
			wantLevel: new(zapcore.ErrorLevel),
		},
		{
			name:      "unavailable logs a warning",
			err:       fault.New(fault.ErrUnavailable, "x", "mail is off"),
			wantBody:  `{"type":"about:blank","title":"Service Unavailable","status":503,"detail":"mail is off","instance":"/things","code":"things_failed"}`,
			wantLevel: new(zapcore.WarnLevel),
		},
		{
			name:     "client gone",
			err:      context.Canceled,
			gone:     true,
			wantBody: `{"type":"about:blank","title":"Internal Server Error","status":500,"detail":null,"instance":"/things","code":null}`,
		},
		{
			name:      "canceled error while the client is still there",
			err:       context.Canceled,
			wantBody:  `{"type":"about:blank","title":"Internal Server Error","status":500,"detail":null,"instance":"/things","code":null}`,
			wantLevel: new(zapcore.ErrorLevel),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(context.WithValue(t.Context(), middleware.RequestIDKey, "req-1"))
			defer cancel()

			if tt.gone {
				cancel()
			}

			r := httptest.NewRequestWithContext(ctx, http.MethodPut, "/things", nil)
			rec := httptest.NewRecorder()
			core, logs := observer.New(zap.DebugLevel)

			httpserver.WriteError(rec, r, zap.New(core), tt.err, "things_failed")

			require.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
			require.JSONEq(t, tt.wantBody, rec.Body.String())

			entries := logs.All()
			if tt.wantLevel == nil {
				require.Empty(t, entries)

				return
			}

			require.Len(t, entries, 1)
			require.Equal(t, *tt.wantLevel, entries[0].Level)
			require.Equal(t, "request failed", entries[0].Message)
			require.Equal(t, "PUT", entries[0].ContextMap()["method"])
			require.Equal(t, "/things", entries[0].ContextMap()["path"])
			require.Equal(t, "req-1", entries[0].ContextMap()["request_id"])
			require.Contains(t, entries[0].ContextMap(), "error")
		})
	}
}
