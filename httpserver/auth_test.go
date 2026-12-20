package httpserver_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pontiki-ab/gokit/v3/httpserver"
)

func TestBearerAuth(t *testing.T) {
	t.Parallel()

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	unauthorized := `{"type":"about:blank","title":"Unauthorized","status":401,"detail":"missing or invalid bearer token","instance":null,"code":null}` + "\n"

	tests := []struct {
		name       string
		token      string
		header     string
		wantStatus int
		wantBody   string
	}{
		{name: "valid token", token: "s3cret", header: "Bearer s3cret", wantStatus: 200, wantBody: "ok"},
		{name: "wrong token", token: "s3cret", header: "Bearer nope", wantStatus: 401, wantBody: unauthorized},
		{name: "longer token", token: "s3cret", header: "Bearer s3cret-and-more", wantStatus: 401, wantBody: unauthorized},
		{name: "missing header", token: "s3cret", wantStatus: 401, wantBody: unauthorized},
		{name: "wrong scheme", token: "s3cret", header: "Basic s3cret", wantStatus: 401, wantBody: unauthorized},
		{name: "empty token rejects empty header", token: "", wantStatus: 401, wantBody: unauthorized},
		{name: "empty token rejects bare Bearer", token: "", header: "Bearer ", wantStatus: 401, wantBody: unauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := newRequest(t, http.MethodGet, "/x")
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}

			rec := httptest.NewRecorder()
			httpserver.BearerAuth(tt.token)(ok).ServeHTTP(rec, req)

			require.Equal(t, tt.wantStatus, rec.Code)
			require.Equal(t, tt.wantBody, rec.Body.String())

			if tt.wantStatus == http.StatusUnauthorized {
				require.Equal(t, "Bearer", rec.Header().Get("WWW-Authenticate"))
				require.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
			}
		})
	}
}

func TestBearerToken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		header    string
		wantToken string
		wantOK    bool
	}{
		{name: "token", header: "Bearer s3cret", wantToken: "s3cret", wantOK: true},
		{name: "missing header"},
		{name: "empty token", header: "Bearer "},
		{name: "bare scheme", header: "Bearer"},
		{name: "other scheme", header: "Basic s3cret"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := newRequest(t, http.MethodGet, "/x")
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}

			token, ok := httpserver.BearerToken(req)

			require.Equal(t, tt.wantOK, ok)
			if ok {
				require.Equal(t, tt.wantToken, token)
			}
		})
	}
}
