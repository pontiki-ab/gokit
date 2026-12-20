package linktoken_test

import (
	"strings"
	"testing"

	"github.com/pontiki-ab/gokit/v3/linktoken"
	"github.com/stretchr/testify/require"
)

type claims struct {
	Purpose string `json:"p"`
	ID      int64  `json:"a"`
}

func newSigner(t *testing.T, fill string) linktoken.Signer {
	t.Helper()
	s, err := linktoken.New([]byte(strings.Repeat(fill, linktoken.MinSecretLength)))
	require.NoError(t, err)
	return s
}

func TestSignParse(t *testing.T) {
	t.Parallel()
	s := newSigner(t, "k")
	want := claims{Purpose: "confirm", ID: 7}

	var got claims
	require.NoError(t, s.Parse(s.Sign(want), &got))

	require.Equal(t, want, got)
}

func TestParse_RejectsBadTokens(t *testing.T) {
	t.Parallel()
	s := newSigner(t, "k")
	token := s.Sign(claims{Purpose: "confirm", ID: 7})
	payload, sig, _ := strings.Cut(token, ".")
	forgedPayload, _, _ := strings.Cut(s.Sign(claims{Purpose: "confirm", ID: 8}), ".")

	tests := []struct {
		name   string
		signer linktoken.Signer
		token  string
	}{
		{"other secret", newSigner(t, "x"), token},
		{"payload swapped", s, forgedPayload + "." + sig},
		{"mac changed", s, payload + "." + strings.Repeat("A", len(sig))},
		{"no signature", s, payload},
		{"empty", s, ""},
		{"not base64", s, payload + ".!!!"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got claims
			require.ErrorIs(t, tt.signer.Parse(tt.token, &got), linktoken.ErrInvalid)
			require.Zero(t, got)
		})
	}
}

func TestParse_RejectsNonJSONPayload(t *testing.T) {
	t.Parallel()
	s := newSigner(t, "k")
	token := s.Sign("not an object")

	var got claims
	require.ErrorIs(t, s.Parse(token, &got), linktoken.ErrInvalid)
}

func TestNew_RejectsShortSecret(t *testing.T) {
	t.Parallel()
	_, err := linktoken.New([]byte("short"))
	require.Error(t, err)
}
