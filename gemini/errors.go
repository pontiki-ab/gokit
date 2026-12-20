package gemini

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/pontiki-ab/gokit/v3/internal/httpbody"
	"github.com/pontiki-ab/gokit/v3/retryhttp"
)

var (
	// ErrIncomplete is returned when an interaction stops early, for example at the output token limit.
	ErrIncomplete = errors.New("gemini: interaction incomplete")
	// ErrFailed is returned when an interaction ends in a status other than completed or incomplete.
	ErrFailed = errors.New("gemini: interaction failed")
	// ErrNoImage is returned when an image interaction completes without an image.
	ErrNoImage = errors.New("gemini: no image in the answer")
)

var _ error = (*APIError)(nil)

// APIError is a non-200 answer of the API.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("gemini: status %d: %s (code %q)", e.Status, e.Message, e.Code)
}

// QuotaExhausted reports whether the account has no quota left: a 429 for the daily quota,
// or a 402 for a used-up Prepay credit balance.
func (e *APIError) QuotaExhausted() bool {
	// https://ai.google.dev/gemini-api/docs/api-errors lists the codes.
	return e.Code == "quota_exceeded" || e.Status == http.StatusPaymentRequired
}

// Retryable reports whether the same request may succeed later: true for 429 and 5xx,
// unless the quota is exhausted.
func (e *APIError) Retryable() bool {
	return !e.QuotaExhausted() && (e.Status == http.StatusTooManyRequests || e.Status >= http.StatusInternalServerError)
}

// RetryOn is a retryhttp.Policy RetryOn. It reads at most 64 KiB of a 429 body and puts them back.
// It returns false when the body reports an exhausted quota, else it returns retryhttp.DefaultRetryOn.
func RetryOn(resp *http.Response, err error) bool {
	if err == nil && resp.StatusCode == http.StatusTooManyRequests &&
		ParseAPIError(resp.StatusCode, httpbody.Peek(resp)).QuotaExhausted() {
		return false
	}
	return retryhttp.DefaultRetryOn(resp, err)
}

// ParseAPIError reads the body of a non-200 answer. A body that is not the API's JSON error becomes the Message.
func ParseAPIError(status int, body []byte) *APIError {
	var e struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	if e.Error.Message == "" {
		e.Error.Message = strings.TrimSpace(string(body))
	}
	return &APIError{Status: status, Code: e.Error.Code, Message: e.Error.Message}
}
