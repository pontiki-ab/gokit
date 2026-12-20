package httpserver

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"go.uber.org/zap"
)

// Middleware returns the standard API middleware: request ID, request logger, panic recovery.
// The logger sits outside the recoverer so it records the 500 a panic produces.
func Middleware(logger *zap.Logger) []func(http.Handler) http.Handler {
	return []func(http.Handler) http.Handler{
		middleware.RequestID,
		requestLogger(logger),
		recoverer(logger),
	}
}

// recoverer logs a panic and answers a 500 problem. It re-panics http.ErrAbortHandler,
// which net/http uses to abort a response on purpose.
func recoverer(logger *zap.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reqID := middleware.GetReqID(r.Context())

			defer func() {
				rvr := recover()
				if rvr == nil {
					return
				}

				if err, ok := rvr.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(rvr)
				}

				logger.Error("panic",
					zap.Any("panic", rvr),
					zap.Stack("stack"),
					zap.String("method", r.Method),
					zap.String("path", r.URL.Path),
					zap.String("request_id", reqID),
				)

				// A hijacked connection, such as a WebSocket, takes no status line.
				if r.Header.Get("Connection") != "Upgrade" {
					WriteProblem(w, Problem{Status: http.StatusInternalServerError, Instance: r.URL.Path})
				}
			}()

			next.ServeHTTP(w, r)
		})
	}
}

type logFieldsContextKey struct{}

// AddLogFields adds fields to the request log line of Middleware. Middleware and handlers inside
// Middleware call it, for example with the ID of the caller that auth verified. Outside
// Middleware it does nothing.
func AddLogFields(ctx context.Context, fields ...zap.Field) {
	if extra, ok := ctx.Value(logFieldsContextKey{}).(*[]zap.Field); ok {
		*extra = append(*extra, fields...)
	}
}

func requestLogger(logger *zap.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			var extra []zap.Field

			next.ServeHTTP(ww, r.WithContext(context.WithValue(r.Context(), logFieldsContextKey{}, &extra)))

			var route string
			if rctx := chi.RouteContext(r.Context()); rctx != nil {
				route = rctx.RoutePattern()
			}

			logger.Info("request", append([]zap.Field{
				zap.String("method", r.Method),
				zap.String("path", r.URL.Path),
				zap.String("route", route),
				zap.Int("status", ww.Status()),
				zap.Int("bytes", ww.BytesWritten()),
				zap.Duration("duration", time.Since(start)),
				zap.String("request_id", middleware.GetReqID(r.Context())),
			}, extra...)...)
		})
	}
}
