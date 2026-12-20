package httpserver

import (
	"context"
	"errors"
	"net/http"

	"go.uber.org/zap"

	"github.com/pontiki-ab/gokit/v3/fault"
)

// WriteError answers err as a problem with the status of fault.Status(err), the client-safe fault.Detail(err)
// and code, the problem code of the API. Instance is the request path.
//
// A 500 logs err at ERROR "request failed" and sends no detail and no code. Another 5xx logs at WARN
// and sends both. A 4xx logs nothing. Nothing is logged when the client hung up, which is a
// context.Canceled error on an ended request context.
func WriteError(w http.ResponseWriter, r *http.Request, logger *zap.Logger, err error, code string) {
	status := fault.Status(err)
	clientGone := r.Context().Err() != nil && errors.Is(err, context.Canceled)

	switch {
	case status == http.StatusInternalServerError:
		if !clientGone {
			logger.Error("request failed", requestFields(r, err)...)
		}

		WriteProblem(w, Problem{Status: status, Instance: r.URL.Path})

		return
	case status > http.StatusInternalServerError && !clientGone:
		logger.Warn("request failed", requestFields(r, err)...)
	}

	WriteProblem(w, Problem{Status: status, Detail: fault.Detail(err), Code: code, Instance: r.URL.Path})
}
