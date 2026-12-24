// Package oapivalidate checks each request against an OpenAPI spec and answers a request that breaks the spec
// with an RFC 9457 problem. It is a package of its own, so only its callers pull in kin-openapi.
package oapivalidate

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	middleware "github.com/oapi-codegen/nethttp-middleware"
	"go.uber.org/zap"

	"github.com/pontiki-ab/gokit/v3/httpserver"
)

// Options configures Middleware.
type Options struct {
	// Prefix is the path prefix that the paths of the spec leave out, such as "/api".
	Prefix string
	// Logger logs a validator failure that answers 500, unless the client hung up.
	Logger *zap.Logger
}

// Middleware returns a middleware that checks each request against spec. A body value that breaks a schema rule,
// such as a pattern or a minimum, answers 422. Any other break answers 400. It skips the security requirements of
// spec and never writes schema defaults into the request. It sets spec.Servers to nil and panics when it cannot
// build a router from spec.
func Middleware(spec *openapi3.T, opts Options) func(http.Handler) http.Handler {
	return middleware.OapiRequestValidatorWithOptions(spec, &middleware.Options{
		Options: openapi3filter.Options{
			AuthenticationFunc:  openapi3filter.NoopAuthenticationFunc,
			SkipSettingDefaults: true,
		},
		DoNotValidateServers: true,
		Prefix:               opts.Prefix,
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, r *http.Request, eo middleware.ErrorHandlerOpts) {
			writeProblem(w, r, err, eo.StatusCode, opts.Logger)
		},
	})
}

// writeProblem answers err. status is the answer that the validator suggests.
func writeProblem(w http.ResponseWriter, r *http.Request, err error, status int, logger *zap.Logger) {
	// The first line names the parameter or field. The rest dumps the schema.
	detail, _, _ := strings.Cut(err.Error(), "\n")
	_, maxBytes := errors.AsType[*http.MaxBytesError](err)

	switch {
	case maxBytes:
		httpserver.WriteProblem(w, httpserver.Problem{Status: http.StatusRequestEntityTooLarge, Detail: err.Error(), Instance: r.URL.Path})
	case errors.Is(err, routers.ErrMethodNotAllowed):
		httpserver.MethodNotAllowed(w, r)
	case status == http.StatusNotFound:
		httpserver.NotFound(w, r)
	case brokenBodyRule(err):
		httpserver.WriteProblem(w, httpserver.Problem{Status: http.StatusUnprocessableEntity, Detail: detail, Instance: r.URL.Path})
	case status == http.StatusBadRequest:
		httpserver.WriteProblem(w, httpserver.Problem{Status: http.StatusBadRequest, Detail: detail, Instance: r.URL.Path})
	default:
		// net/http ends the context when it cannot read the rest of the body.
		if r.Context().Err() == nil {
			logger.Error("validate request", zap.String("path", r.URL.Path), zap.Error(err))
		}

		httpserver.WriteProblem(w, httpserver.Problem{Status: http.StatusInternalServerError, Instance: r.URL.Path})
	}
}

// brokenBodyRule reports whether err is a body value that breaks a rule of its schema. A missing property or a
// value of the wrong type breaks the shape of the body instead.
func brokenBodyRule(err error) bool {
	re, ok := errors.AsType[*openapi3filter.RequestError](err)
	if !ok || re.RequestBody == nil {
		return false
	}

	se, ok := errors.AsType[*openapi3.SchemaError](re.Err)

	return ok && se.SchemaField != "required" && se.SchemaField != "type"
}
