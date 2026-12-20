package httpserver_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pontiki-ab/gokit/v3/httpserver"
)

func TestWriteProblem(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   httpserver.Problem
		want httpserver.Problem
	}{
		{
			name: "defaults",
			in:   httpserver.Problem{Status: http.StatusNotFound},
			want: httpserver.Problem{Type: "about:blank", Title: "Not Found", Status: http.StatusNotFound},
		},
		{
			name: "all fields",
			in: httpserver.Problem{
				Type: "https://example.com/probs/out-of-credit", Title: "Out of credit", Status: http.StatusForbidden,
				Detail: "balance is 30", Instance: "/account/12345", Code: "out_of_credit",
			},
			want: httpserver.Problem{
				Type: "https://example.com/probs/out-of-credit", Title: "Out of credit", Status: http.StatusForbidden,
				Detail: "balance is 30", Instance: "/account/12345", Code: "out_of_credit",
			},
		},
		{
			name: "zero status",
			in:   httpserver.Problem{},
			want: httpserver.Problem{Type: "about:blank", Title: "Internal Server Error", Status: http.StatusInternalServerError},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			httpserver.WriteProblem(rec, tt.in)

			require.Equal(t, tt.want.Status, rec.Code)
			require.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))

			var got httpserver.Problem
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
			require.Equal(t, tt.want, got)
		})
	}
}

func TestWriteProblem_Body(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   httpserver.Problem
		want string
	}{
		{
			name: "empty members are null",
			in:   httpserver.Problem{Status: http.StatusBadRequest},
			want: `{"type":"about:blank","title":"Bad Request","status":400,"detail":null,"instance":null,"code":null}`,
		},
		{
			name: "set members keep their values",
			in:   httpserver.Problem{Status: http.StatusConflict, Detail: "name taken", Instance: "/v1/brands", Code: "name_taken"},
			want: `{"type":"about:blank","title":"Conflict","status":409,"detail":"name taken","instance":"/v1/brands","code":"name_taken"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			httpserver.WriteProblem(rec, tt.in)

			require.JSONEq(t, tt.want, rec.Body.String())
		})
	}
}

func TestRouteProblems(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		write func(http.ResponseWriter, *http.Request)
		want  string
	}{
		{
			name:  "not found",
			write: httpserver.NotFound,
			want:  `{"type":"about:blank","title":"Not Found","status":404,"detail":"no such route","instance":"/v1/x","code":null}`,
		},
		{
			name:  "method not allowed",
			write: httpserver.MethodNotAllowed,
			want:  `{"type":"about:blank","title":"Method Not Allowed","status":405,"detail":"method not allowed on this route","instance":"/v1/x","code":null}`,
		},
		{
			name: "bad parameter",
			write: func(w http.ResponseWriter, r *http.Request) {
				httpserver.BadParameter(w, r, errors.New(`invalid format for parameter id`))
			},
			want: `{"type":"about:blank","title":"Bad Request","status":400,"detail":"invalid format for parameter id","instance":"/v1/x","code":null}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			tt.write(rec, newRequest(t, http.MethodGet, "/v1/x"))

			require.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
			require.JSONEq(t, tt.want, rec.Body.String())
		})
	}
}
