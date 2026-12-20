// Package turnstile checks the tokens of Cloudflare Turnstile, a bot check for web forms.
package turnstile

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/pontiki-ab/gokit/v3/httpclient"
)

// VerifyURL is the siteverify endpoint of Cloudflare.
const VerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

const maxAnswer = 64 << 10

type siteverifyResponse struct {
	Success    bool     `json:"success"`
	ErrorCodes []string `json:"error-codes"` //nolint:tagliatelle // Cloudflare spells the field in kebab-case
	Hostname   string   `json:"hostname"`
	Action     string   `json:"action"`
}

// Verifier checks tokens with Cloudflare.
type Verifier struct {
	client    *http.Client
	verifyURL string
	secret    string
	hostnames []string
	actions   []string
}

// New returns a Verifier. A non-empty hostname makes the token's host match it. Any actions make the token's
// action match one of them. An empty hostname and no actions turn off the checks, which a local run needs because
// the test secret key answers the host example.com and no action.
func New(hc *http.Client, verifyURL, secret, hostname string, actions ...string) *Verifier {
	var hostnames []string
	if hostname != "" {
		hostnames = []string{hostname}
	}
	return NewForHosts(hc, verifyURL, secret, hostnames, actions...)
}

// NewForHosts returns a Verifier for a widget that several sites share. The token's host must match one of
// hostnames. Empty hostnames turn off the host check. The actions work as in New.
func NewForHosts(hc *http.Client, verifyURL, secret string, hostnames []string, actions ...string) *Verifier {
	return &Verifier{client: hc, verifyURL: verifyURL, secret: secret, hostnames: hostnames, actions: actions}
}

// Verify returns nil when Cloudflare accepts token. remoteIP may be empty. Cloudflare accepts a token once.
// It returns ErrNotConfigured without a secret, ErrFailed when Cloudflare rejects the token and ErrUnavailable
// when the check did not finish.
func (v *Verifier) Verify(ctx context.Context, token, remoteIP string) error {
	if v.secret == "" {
		return ErrNotConfigured
	}

	got, err := v.siteverify(ctx, token, remoteIP)
	if err != nil {
		return err
	}
	if !got.Success {
		return fmt.Errorf("%w: codes %v", ErrFailed, got.ErrorCodes)
	}
	if len(v.hostnames) > 0 && !slices.Contains(v.hostnames, got.Hostname) {
		return fmt.Errorf("%w: token for host %q", ErrFailed, got.Hostname)
	}
	if len(v.actions) > 0 && !slices.Contains(v.actions, got.Action) {
		return fmt.Errorf("%w: token for action %q", ErrFailed, got.Action)
	}

	return nil
}

func (v *Verifier) siteverify(ctx context.Context, token, remoteIP string) (siteverifyResponse, error) {
	form := url.Values{"secret": {v.secret}, "response": {token}}
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.verifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return siteverifyResponse{}, fmt.Errorf("build siteverify request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	b, err := httpclient.Send(v.client, req, maxAnswer)
	if err != nil {
		return siteverifyResponse{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}

	var got siteverifyResponse
	if err := json.Unmarshal(b, &got); err != nil {
		return siteverifyResponse{}, fmt.Errorf("%w: decode answer: %w", ErrUnavailable, err)
	}
	return got, nil
}
