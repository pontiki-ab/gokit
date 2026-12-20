package httpserver

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"

	"go.uber.org/zap"

	"github.com/pontiki-ab/gokit/v3/fault"
)

// DecodeOption changes how DecodeJSON and ReadJSON read a body.
type DecodeOption int

// Lenient accepts unknown fields and ignores the bytes after the first JSON value, like json.Decoder does.
// Use it for a body from a sender you do not control, such as Radarr or Sonarr.
const Lenient DecodeOption = iota + 1

// DecodeJSON decodes the body of r into v. By default the body must hold one JSON value with no field that v lacks.
// Every error wraps fault.ErrMalformed. A body over an http.MaxBytesReader limit keeps its
// *http.MaxBytesError in the chain, so fault.Status answers 413 for it.
func DecodeJSON(r *http.Request, v any, opts ...DecodeOption) error {
	lenient := slices.Contains(opts, Lenient)

	dec := json.NewDecoder(r.Body)
	if !lenient {
		dec.DisallowUnknownFields()
	}

	if err := dec.Decode(v); err != nil {
		return fault.Newf(fault.ErrMalformed, "httpserver", "decode body: %w", err)
	}

	if lenient {
		return nil
	}

	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return fault.New(fault.ErrMalformed, "httpserver", "body holds more than one JSON value")
	}

	return nil
}

// ReadJSON decodes the body of r into v with DecodeJSON. On failure it answers with WriteError, with an empty
// problem code, and returns false.
func ReadJSON(w http.ResponseWriter, r *http.Request, logger *zap.Logger, v any, opts ...DecodeOption) bool {
	if err := DecodeJSON(r, v, opts...); err != nil {
		WriteError(w, r, logger, err, "")

		return false
	}

	return true
}

// ReadBody reads the whole body of r. A failure wraps fault.ErrMalformed, so a body over an
// http.MaxBytesReader limit stays a 413.
func ReadBody(r *http.Request) ([]byte, error) {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, fault.Newf(fault.ErrMalformed, "httpserver", "read body: %w", err)
	}

	return b, nil
}

// ClientIP returns the address in the Cf-Connecting-Ip header, else the host of RemoteAddr.
// Use it only behind Cloudflare. Elsewhere any client can set Cf-Connecting-Ip to any value.
// It never reads X-Forwarded-For.
func ClientIP(r *http.Request) string {
	if addr, err := netip.ParseAddr(r.Header.Get("Cf-Connecting-Ip")); err == nil {
		return addr.String()
	}

	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}

	return r.RemoteAddr
}
