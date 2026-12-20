package ratelimit

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/pontiki-ab/gokit/v3/httpserver"
)

// ProblemCode is the code member of the 429 problem.
const ProblemCode = "rate_limited"

// Middleware counts each request against one rule named name, with the subject that key
// returns. A request with an empty subject and every OPTIONS request pass uncounted. It sets
// the rate limit headers on a request it lets through. It answers 429 with a problem and a
// Retry-After header when a window is over its quota.
func Middleware(l *Limiter, name string, key func(*http.Request) string, windows ...Window) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			subject := key(r)
			if r.Method == http.MethodOptions || subject == "" {
				next.ServeHTTP(w, r)
				return
			}

			result := l.Allow(r.Context(), Rule{Name: name, Subject: subject, Windows: windows})
			if blocking, blocked := result.Blocking(); blocked {
				writeTooManyRequests(w, r, result, blocking)
				return
			}

			result.SetHeaders(w.Header())
			next.ServeHTTP(w, r)
		})
	}
}

func writeTooManyRequests(w http.ResponseWriter, r *http.Request, result Result, blocking Policy) {
	result.SetHeaders(w.Header())
	w.Header().Set("Retry-After", strconv.Itoa(blocking.ResetSeconds()))
	httpserver.WriteProblem(w, httpserver.Problem{
		Status: http.StatusTooManyRequests,
		Detail: fmt.Sprintf("more than %d requests per %s. The limit resets at %s",
			blocking.Quota, blocking.Window, blocking.ResetAt.UTC().Format(time.RFC3339)),
		Instance: r.URL.Path,
		Code:     ProblemCode,
	})
}
