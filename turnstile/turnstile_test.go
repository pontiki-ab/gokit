package turnstile_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/pontiki-ab/gokit/v3/httpclient"

	"github.com/pontiki-ab/gokit/v3/turnstile"
)

const testHost = "www.example.test"

func newServer(t *testing.T, body string, got *map[string][]string) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got != nil {
			_ = r.ParseForm()
			*got = r.PostForm
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	return srv
}

func TestVerifier_SendsTheFormAndAcceptsAToken(t *testing.T) {
	t.Parallel()

	var form map[string][]string
	srv := newServer(t, `{"success":true,"hostname":"www.example.test","action":"contact"}`, &form)

	err := turnstile.New(srv.Client(), srv.URL, "secret", testHost).Verify(t.Context(), "tok", "203.0.113.7")

	require.NoError(t, err)
	require.Equal(t, map[string][]string{
		"secret":   {"secret"},
		"response": {"tok"},
		"remoteip": {"203.0.113.7"},
	}, form)
}

func TestVerifier_LeavesOutAnEmptyRemoteIP(t *testing.T) {
	t.Parallel()

	var form map[string][]string
	srv := newServer(t, `{"success":true}`, &form)

	err := turnstile.New(srv.Client(), srv.URL, "secret", "").Verify(t.Context(), "tok", "")

	require.NoError(t, err)
	require.Equal(t, map[string][]string{"secret": {"secret"}, "response": {"tok"}}, form)
}

func TestVerifier_Fails(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		body     string
		hostname string
		actions  []string
	}{
		{"rejected", `{"success":false,"error-codes":["invalid-input-response"]}`, "", nil},
		{"wrong hostname", `{"success":true,"hostname":"example.com","action":"contact"}`, testHost, nil},
		{"wrong action", `{"success":true,"hostname":"www.example.test","action":"login"}`, testHost, []string{"contact"}},
		{"no action", `{"success":true,"hostname":"www.example.test"}`, testHost, []string{"contact"}},
		{"action not in the list", `{"success":true,"action":"login"}`, "", []string{"contact", "signup"}},
		{"action without hostname", `{"success":true,"action":"login"}`, "", []string{"contact"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := newServer(t, tt.body, nil)

			err := turnstile.New(srv.Client(), srv.URL, "secret", tt.hostname, tt.actions...).Verify(t.Context(), "tok", "")

			require.ErrorIs(t, err, turnstile.ErrFailed)
		})
	}
}

func TestVerifier_NoAnswerIsUnavailable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"connection closed", func(w http.ResponseWriter, _ *http.Request) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}
		}},
		{"server error", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"success":true}`))
		}},
		{"not json", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`not json`))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(tt.handler)
			t.Cleanup(srv.Close)

			err := turnstile.New(&http.Client{Timeout: time.Second}, srv.URL, "secret", "").Verify(t.Context(), "tok", "")

			require.ErrorIs(t, err, turnstile.ErrUnavailable)
			require.NotErrorIs(t, err, turnstile.ErrFailed)
		})
	}
}

func TestVerifier_NoSecret(t *testing.T) {
	t.Parallel()

	err := turnstile.New(http.DefaultClient, "http://127.0.0.1:0", "", "").Verify(t.Context(), "tok", "")

	require.ErrorIs(t, err, turnstile.ErrNotConfigured)
}

func TestVerifier_AcceptsAnyHostWithoutAHostname(t *testing.T) {
	t.Parallel()

	srv := newServer(t, `{"success":true,"hostname":"example.com"}`, nil)

	err := turnstile.New(srv.Client(), srv.URL, "secret", "").Verify(t.Context(), "tok", "")

	require.NoError(t, err)
}

func TestVerifier_OversizedAnswerIsUnavailable(t *testing.T) {
	t.Parallel()

	srv := newServer(t, `{"success":true,"hostname":"`+strings.Repeat("a", 64<<10)+`"}`, nil)

	err := turnstile.New(srv.Client(), srv.URL, "secret", "").Verify(t.Context(), "tok", "")

	require.ErrorIs(t, err, turnstile.ErrUnavailable)
	require.ErrorIs(t, err, httpclient.ErrTooLarge)
}

func TestVerifier_ChecksAreIndependent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		hostname string
		actions  []string
	}{
		{"host only", testHost, nil},
		{"action only", "", []string{"contact"}},
		{"one of several actions", testHost, []string{"signup", "contact"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := newServer(t, `{"success":true,"hostname":"www.example.test","action":"contact"}`, nil)

			err := turnstile.New(srv.Client(), srv.URL, "secret", tt.hostname, tt.actions...).Verify(t.Context(), "tok", "")

			require.NoError(t, err)
		})
	}
}

func TestNewForHosts_AcceptsEachListedHost(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		hostnames []string
		host      string
		wantErr   error
	}{
		{"first host", []string{testHost, "example.test"}, testHost, nil},
		{"second host", []string{testHost, "example.test"}, "example.test", nil},
		{"other host", []string{testHost, "example.test"}, "example.com", turnstile.ErrFailed},
		{"no list", nil, "example.com", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := newServer(t, `{"success":true,"hostname":"`+tt.host+`","action":"contact"}`, nil)

			err := turnstile.NewForHosts(srv.Client(), srv.URL, "secret", tt.hostnames, "contact").Verify(t.Context(), "tok", "")

			if tt.wantErr == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}
