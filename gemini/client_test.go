package gemini

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/pontiki-ab/gokit/v3/fakehttp"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return b
}

func testPrices() PriceTable {
	return PriceTable{
		"gemini-nano-banana-2.1": {Input: 1.5, Output: 7.5, ImageOutput: 30},
	}
}

// newTestClient serves every request with status and body.
func newTestClient(t *testing.T, status int, body []byte) (*Client, *fakehttp.Server) {
	t.Helper()
	srv := fakehttp.New(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	return NewClient(srv.URL+"/v1beta/", "gm-test", srv.Client(), testPrices(), zap.NewNop()), srv
}

func TestClient_GenerateImage(t *testing.T) {
	t.Parallel()
	c, srv := newTestClient(t, http.StatusOK, fixture(t, "image_completed.json"))

	got, err := c.GenerateImage(context.Background(), ImageRequest{
		Model:         "gemini-nano-banana-2.1",
		Prompt:        "A chart of the policy rate.",
		References:    []InlineImage{{MimeType: "image/png", Data: []byte("logo")}},
		AspectRatio:   "16:9",
		ImageSize:     "2K",
		ThinkingLevel: "high",
	})
	require.NoError(t, err)

	req := srv.Requests()[0]
	require.Equal(t, http.MethodPost, req.Method)
	require.Equal(t, "/v1beta/interactions", req.Path)
	require.Equal(t, "gm-test", req.Header.Get("X-Goog-Api-Key"))
	require.Equal(t, "application/json", req.Header.Get("Content-Type"))
	require.JSONEq(t, `{
		"model": "gemini-nano-banana-2.1",
		"input": [
			{"type": "text", "text": "A chart of the policy rate."},
			{"type": "image", "mime_type": "image/png", "data": "bG9nbw=="}
		],
		"response_format": {"type": "image", "mime_type": "image/jpeg", "aspect_ratio": "16:9", "image_size": "2K"},
		"generation_config": {"thinking_level": "high"},
		"store": false
	}`, string(req.Body))

	usage := Usage{
		InputTokens: 2340, InputImageTokens: 2240, OutputTokens: 1700, OutputImageTokens: 1680, ThoughtTokens: 400,
	}
	require.Equal(t, ImageResult{
		ID:       "v1_image",
		Model:    "gemini-nano-banana-2.1",
		Image:    []byte("\xff\xd8\xfffinal"),
		MimeType: "image/jpeg",
		Usage:    usage,
		CostUSD:  (2340*1.5 + 420*7.5 + 1680*30) / 1e6,
	}, got)
}

func TestClient_GenerateImageUnpricedModel(t *testing.T) {
	t.Parallel()
	c, _ := newTestClient(t, http.StatusOK, fixture(t, "image_completed.json"))

	got, err := c.GenerateImage(context.Background(), ImageRequest{Model: "gemini-unknown", Prompt: "x"})

	require.NoError(t, err)
	require.NotEmpty(t, got.Image)
	require.Zero(t, got.CostUSD)
}

func TestClient_GenerateImageWithoutOptions(t *testing.T) {
	t.Parallel()
	c, srv := newTestClient(t, http.StatusOK, fixture(t, "image_completed.json"))

	_, err := c.GenerateImage(context.Background(), ImageRequest{Model: "gemini-nano-banana-2.1", Prompt: "A cat."})
	require.NoError(t, err)

	require.JSONEq(t, `{
		"model": "gemini-nano-banana-2.1",
		"input": [{"type": "text", "text": "A cat."}],
		"response_format": {"type": "image", "mime_type": "image/jpeg"},
		"store": false
	}`, string(srv.Requests()[0].Body))
}

func TestClient_GenerateImageFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		fixture string
		wantErr error
		wantMsg string
	}{
		{
			fixture: "image_blocked.json",
			wantErr: ErrFailed,
			wantMsg: `gemini: interaction failed: status "failed": image_safety: Safety violations blocked image generation.`,
		},
		{
			fixture: "image_incomplete.json",
			wantErr: ErrIncomplete,
			wantMsg: "gemini: interaction incomplete: max_tokens: The output reached the token limit.",
		},
		{fixture: "image_none.json", wantErr: ErrNoImage, wantMsg: "gemini: no image in the answer"},
		{fixture: "image_bad_base64.json", wantMsg: "gemini: decode image: illegal base64 data at input byte 3"},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			t.Parallel()
			c, _ := newTestClient(t, http.StatusOK, fixture(t, tt.fixture))

			got, err := c.GenerateImage(context.Background(), ImageRequest{Model: "gemini-nano-banana-2.1", Prompt: "x"})

			require.EqualError(t, err, tt.wantMsg)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			}
			require.Nil(t, got.Image)
			require.NotZero(t, got.CostUSD)
		})
	}
}

func TestClient_APIErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		fixture   string
		status    int
		want      APIError
		retryable bool
	}{
		{
			fixture:   "error_rate_limit_exceeded.json",
			status:    http.StatusTooManyRequests,
			want:      APIError{Status: 429, Code: "rate_limit_exceeded", Message: "You have exceeded the per-minute request limit."},
			retryable: true,
		},
		{
			fixture: "error_quota_exceeded.json",
			status:  http.StatusTooManyRequests,
			want:    APIError{Status: 429, Code: "quota_exceeded", Message: "You have exceeded your daily quota."},
		},
		{
			fixture: "error_payment_required.json",
			status:  http.StatusPaymentRequired,
			want:    APIError{Status: 402, Code: "payment_required", Message: "Your Prepay credit balance is depleted."},
		},
		{
			fixture:   "error_service_unavailable.json",
			status:    http.StatusServiceUnavailable,
			want:      APIError{Status: 503, Code: "service_unavailable", Message: "The service is temporarily overloaded."},
			retryable: true,
		},
		{
			fixture: "error_invalid_request.json",
			status:  http.StatusBadRequest,
			want: APIError{
				Status: 400, Code: "invalid_request", Message: "The value 'x' is not supported for 'type' at 'input[0]'.",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			t.Parallel()
			c, _ := newTestClient(t, tt.status, fixture(t, tt.fixture))

			_, err := c.GenerateImage(context.Background(), ImageRequest{Model: "gemini-nano-banana-2.1", Prompt: "x"})

			var apiErr *APIError
			require.ErrorAs(t, err, &apiErr)
			require.Equal(t, tt.want, *apiErr)
			require.Equal(t, tt.retryable, apiErr.Retryable())
		})
	}
}

func TestClient_APIErrorWithoutJSON(t *testing.T) {
	t.Parallel()
	c, _ := newTestClient(t, http.StatusBadGateway, []byte("upstream connect error\n"))

	_, err := c.GenerateImage(context.Background(), ImageRequest{Model: "gemini-nano-banana-2.1", Prompt: "x"})

	require.EqualError(t, err, `gemini: status 502: upstream connect error (code "")`)
	var apiErr *APIError
	require.ErrorAs(t, err, &apiErr)
	require.True(t, apiErr.Retryable())
}
