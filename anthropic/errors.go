package anthropic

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
	// ErrIncomplete is returned when an answer stops early, for example at max_tokens.
	ErrIncomplete = errors.New("anthropic: answer incomplete")
	// ErrRefused is returned when the model declines the request.
	ErrRefused = errors.New("anthropic: model refused the request")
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
	return fmt.Sprintf("anthropic: status %d: %s (type %q, code %q)", e.Status, e.Message, e.Type, e.Code)
}

// QuotaExhausted reports whether a spend cap or spend limit is reached, or the credit is used up.
// Claude reports the tier spend cap and the contract spend limit as a 429, the linked organization's limit as a 402.
func (e *APIError) QuotaExhausted() bool {
	// https://platform.claude.com/docs/en/api/messages lists the codes under Errors.
	switch e.Code {
	case "enforced_spend_limit_reached", "contract_spend_limit_reached", "linked_organization_spend_limit_reached":
		return true
	}
	return false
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
			Type    string `json:"type"`
			Message string `json:"message"`
			Details struct {
				ErrorCode string `json:"error_code"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	if e.Error.Message == "" {
		e.Error.Message = strings.TrimSpace(string(body))
	}
	return &APIError{Status: status, Type: e.Error.Type, Code: e.Error.Details.ErrorCode, Message: e.Error.Message}
}
