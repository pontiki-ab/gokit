// Package crawlhttp builds the HTTP client of a crawler that reads public web pages. The client sends the headers
// of desktop Chrome on Windows, retries, and can space the requests to one host.
package crawlhttp

import (
	"net/http"
	"time"

	"github.com/pontiki-ab/gokit/v3/retryhttp"
)

// Options configures New.
type Options struct {
	AttemptTimeout time.Duration   // bound on the wait for the response headers of one attempt
	RetryDelays    []time.Duration // wait before each retry, so empty means one attempt
	HostInterval   time.Duration   // least time between the starts of two requests to one host, 0 for no wait
}

// New returns a client that sends browser headers, retries a transport error, a 429 and a 5xx after each of
// o.RetryDelays, and starts two requests to one host at least o.HostInterval apart. Its Timeout allows every
// attempt its full AttemptTimeout plus the waits between them. It follows redirects like http.Client, so a caller
// with another redirect rule sets CheckRedirect.
func New(o Options) *http.Client {
	base := http.DefaultTransport.(*http.Transport).Clone() //nolint:forcetypeassert // the standard library sets it to an *http.Transport
	base.ResponseHeaderTimeout = o.AttemptTimeout

	var next http.RoundTripper = base
	if o.HostInterval > 0 {
		next = &hostGate{next: base, interval: o.HostInterval, free: map[string]time.Time{}}
	}
	timeout := time.Duration(len(o.RetryDelays)+1) * o.AttemptTimeout
	for _, d := range o.RetryDelays {
		timeout += d
	}
	retrying := retryhttp.New(next, retryhttp.WithDefaultPolicy(retryhttp.Policy{Delays: o.RetryDelays, RetryOn: retryOn}))
	return &http.Client{Timeout: timeout, Transport: Transport(retrying)}
}

// retryOn also retries the timeout of one attempt, which retryhttp.DefaultRetryOn reads as the end of the request
// context. The Transport stops by itself once the request context really ends.
func retryOn(resp *http.Response, err error) bool {
	return err != nil || resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests
}
