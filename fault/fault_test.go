package fault_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pontiki-ab/gokit/v3/fault"
)

func TestNew(t *testing.T) {
	t.Parallel()

	err := fault.New(fault.ErrConflict, "store", "name taken")

	require.ErrorIs(t, err, fault.ErrConflict)
	require.EqualError(t, err, "store: name taken")
	require.Equal(t, "name taken", fault.Detail(err))
}

func TestNewf(t *testing.T) {
	t.Parallel()

	cause := &http.MaxBytesError{Limit: 10}
	err := fault.Newf(fault.ErrMalformed, "api", "decode body: %w", cause)

	require.ErrorIs(t, err, fault.ErrMalformed)
	require.ErrorIs(t, err, cause)
	require.EqualError(t, err, "api: decode body: http: request body too large")
	require.Equal(t, "decode body: http: request body too large", fault.Detail(err))
}

func TestDetail(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "no fault error", err: errors.New("boom"), want: ""},
		{name: "bare class", err: fault.ErrNotFound, want: ""},
		{name: "wrapped", err: fmt.Errorf("load user 7: %w", fault.New(fault.ErrNotFound, "store", "no such user")), want: "no such user"},
		{name: "first in chain", err: fault.Newf(fault.ErrInvalid, "api", "check: %w", fault.New(fault.ErrNotFound, "store", "gone")), want: "check: store: gone"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, fault.Detail(tt.err))
		})
	}
}

func TestStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "malformed", err: fault.New(fault.ErrMalformed, "api", "x"), want: http.StatusBadRequest},
		{name: "unauthenticated", err: fault.New(fault.ErrUnauthenticated, "api", "x"), want: http.StatusUnauthorized},
		{name: "forbidden", err: fault.New(fault.ErrForbidden, "api", "x"), want: http.StatusForbidden},
		{name: "not found", err: fault.New(fault.ErrNotFound, "api", "x"), want: http.StatusNotFound},
		{name: "conflict", err: fault.New(fault.ErrConflict, "api", "x"), want: http.StatusConflict},
		{name: "invalid", err: fault.New(fault.ErrInvalid, "api", "x"), want: http.StatusUnprocessableEntity},
		{name: "too large", err: fault.New(fault.ErrTooLarge, "api", "x"), want: http.StatusRequestEntityTooLarge},
		{name: "rate limited", err: fault.New(fault.ErrRateLimited, "api", "x"), want: http.StatusTooManyRequests},
		{name: "unavailable", err: fault.New(fault.ErrUnavailable, "api", "x"), want: http.StatusServiceUnavailable},
		{name: "bare class", err: fault.ErrConflict, want: http.StatusConflict},
		{name: "wrapped class", err: fmt.Errorf("save: %w", fault.New(fault.ErrNotFound, "store", "x")), want: http.StatusNotFound},
		{name: "max bytes", err: &http.MaxBytesError{Limit: 1}, want: http.StatusRequestEntityTooLarge},
		{name: "max bytes under malformed", err: fault.Newf(fault.ErrMalformed, "api", "decode: %w", &http.MaxBytesError{Limit: 1}), want: http.StatusRequestEntityTooLarge},
		{name: "other class", err: fault.New(errors.New("permanent"), "worker", "x"), want: http.StatusInternalServerError},
		{name: "plain error", err: errors.New("boom"), want: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, fault.Status(tt.err))
		})
	}
}
