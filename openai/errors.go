package openai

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
	// ErrRefused is returned when the model refuses to answer.
	ErrRefused = errors.New("openai: model refused")
	// ErrIncomplete is returned when a response stops early, for example at MaxOutputTokens.
	ErrIncomplete = errors.New("openai: response incomplete")
	// ErrFailed is returned when a response ends in a status other than completed or incomplete.
	ErrFailed = errors.New("openai: response failed")
	// ErrInvalidRequest is returned before any call when a Request is inconsistent.
	ErrInvalidRequest = errors.New("openai: invalid request")
	// ErrImageCount is returned when the API returns another number of images than requested.
	ErrImageCount = errors.New("openai: unexpected image count")
)

var _ error = (*APIError)(nil)

// APIError is a non-200 answer of the API.
type APIError struct {
	Status  int
	Type    string
	Code    string
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("openai: status %d: %s (type %q, code %q)", e.Status, e.Message, e.Type, e.Code)
}

// QuotaExhausted reports whether the quota, a spend limit or the credit balance is used up.
// OpenAI reports each as a 429.
func (e *APIError) QuotaExhausted() bool {
	// https://developers.openai.com/api/docs/guides/error-codes and
	// https://developers.openai.com/api/docs/guides/spend-limits list the codes.
	switch e.Code {
	case "insufficient_quota", "project_spend_limit_exceeded", "organization_spend_limit_exceeded",
		"organization_usage_limit_exceeded", "credit_balance_exhausted":
		return true
	}
	return e.Type == "insufficient_quota"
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
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	if e.Error.Message == "" {
		e.Error.Message = strings.TrimSpace(string(body))
	}
	return &APIError{Status: status, Type: e.Error.Type, Code: e.Error.Code, Message: e.Error.Message}
}
