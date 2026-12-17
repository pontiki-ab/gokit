package httpserver

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"
	"go.uber.org/zap"
)

// WriteJSON writes v as application/json with status. It encodes v in full
// before it writes, so a value that fails to encode never sends a cut-off answer.
// On an encode failure it logs ERROR "encode response" and answers a 500 problem.
// A failed write to the client is dropped, because the client is gone.
func WriteJSON(w http.ResponseWriter, r *http.Request, logger *zap.Logger, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		logger.Error("encode response", requestFields(r, err)...)
		WriteProblem(w, Problem{Status: http.StatusInternalServerError, Instance: r.URL.Path})

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func requestFields(r *http.Request, err error) []zap.Field {
	return []zap.Field{
		zap.String("method", r.Method),
		zap.String("path", r.URL.Path),
		zap.String("request_id", middleware.GetReqID(r.Context())),
		zap.Error(err),
	}
}
