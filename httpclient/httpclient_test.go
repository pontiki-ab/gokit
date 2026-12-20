package httpclient_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pontiki-ab/gokit/v3/httpclient"
)

func send(t *testing.T, h http.HandlerFunc, limit int64) ([]byte, error) {
	t.Helper()

	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
	require.NoError(t, err)

	return httpclient.Send(srv.Client(), req, limit)
}

func TestSend_ReturnsA2xxBody(t *testing.T) {
	t.Parallel()

	for _, status := range []int{http.StatusOK, http.StatusCreated, http.StatusNoContent} {
		b, err := send(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			if status != http.StatusNoContent {
				_, _ = w.Write([]byte("abc"))
			}
		}, 3)

		require.NoError(t, err)
		if status != http.StatusNoContent {
			require.Equal(t, "abc", string(b))
		}
	}
}

func TestSend_AnswerOverTheLimit(t *testing.T) {
	t.Parallel()

	_, err := send(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("abcd"))
	}, 3)

	require.ErrorIs(t, err, httpclient.ErrTooLarge)
}

func TestSend_StatusError(t *testing.T) {
	t.Parallel()

	_, err := send(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(strings.Repeat("x", 10)))
	}, 4)

	var se *httpclient.StatusError
	require.ErrorAs(t, err, &se)
	require.Equal(t, http.StatusTooManyRequests, se.Status)
	require.Equal(t, "7", se.Header.Get("Retry-After"))
	require.Equal(t, "xxxx", string(se.Body))
	require.EqualError(t, err, "status 429: xxxx")
}

func TestSend_RedirectIsAStatusError(t *testing.T) {
	t.Parallel()

	_, err := send(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotModified)
	}, 4)

	var se *httpclient.StatusError
	require.ErrorAs(t, err, &se)
	require.Equal(t, http.StatusNotModified, se.Status)
}

func TestSend_TransportError(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.NotFoundHandler())
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
	require.NoError(t, err)
	srv.Close()

	_, err = httpclient.Send(http.DefaultClient, req, 4)

	require.Error(t, err)
	var se *httpclient.StatusError
	require.NotErrorAs(t, err, &se)
}
