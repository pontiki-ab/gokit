package flagenv_test

import (
	"flag"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zapcore"

	"github.com/pontiki-ab/gokit/v3/flagenv"
)

type settings struct {
	DatabaseURL string
	Listen      string
	Lease       time.Duration
	LogLevel    zapcore.Level
	Emails      flagenv.List
}

func newFlags(s *settings) *flag.FlagSet {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.StringVar(&s.DatabaseURL, "database-url", "", "database")
	fs.StringVar(&s.Listen, "listen", ":8080", "listen address")
	fs.DurationVar(&s.Lease, "claim-lease", 20*time.Minute, "lease")
	fs.TextVar(&s.LogLevel, "log-level", zapcore.InfoLevel, "debug, info, warn or error")
	fs.Var(&s.Emails, "emails", "comma-separated emails")
	return fs
}

func lookupFrom(env map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := env[k]; return v, ok }
}

func TestParse_EnvThenFlags(t *testing.T) {
	t.Parallel()

	e := flagenv.Env{
		Prefix: "APP_",
		Rename: map[string]string{"database-url": "DATABASE_URL"},
		Lookup: lookupFrom(map[string]string{
			"DATABASE_URL":    "postgres://env",
			"APP_LISTEN":      ":9000",
			"APP_LOG_LEVEL":   "warn",
			"APP_CLAIM_LEASE": "5m",
			"APP_EMAILS":      " anna@example.com, ,bob@example.com ",
			"APP_UNRELATED":   "x",
		}),
	}
	var got settings
	fs := newFlags(&got)

	require.NoError(t, e.Parse(fs, []string{"--listen", ":7000"}))

	require.Equal(t, settings{
		DatabaseURL: "postgres://env",
		Listen:      ":7000",
		Lease:       5 * time.Minute,
		LogLevel:    zapcore.WarnLevel,
		Emails:      flagenv.List{"anna@example.com", "bob@example.com"},
	}, got)
	require.Contains(t, fs.Lookup("listen").Usage, "(env APP_LISTEN)")
	require.Contains(t, fs.Lookup("database-url").Usage, "(env DATABASE_URL)")
}

func TestName(t *testing.T) {
	t.Parallel()

	e := flagenv.Env{Prefix: "APP_", Rename: map[string]string{"database-url": "DATABASE_URL"}}
	tests := []struct{ flag, want string }{
		{"listen", "APP_LISTEN"},
		{"claim-lease", "APP_CLAIM_LEASE"},
		{"database-url", "DATABASE_URL"},
	}
	for _, tt := range tests {
		require.Equal(t, tt.want, e.Name(tt.flag))
	}
}

func TestParse_Defaults(t *testing.T) {
	t.Parallel()

	var got settings
	e := flagenv.Env{Prefix: "APP_", Lookup: lookupFrom(nil)}

	require.NoError(t, e.Parse(newFlags(&got), nil))

	require.Equal(t, settings{Listen: ":8080", Lease: 20 * time.Minute, LogLevel: zapcore.InfoLevel}, got)
}

func TestParse_BadEnvValue(t *testing.T) {
	t.Parallel()

	var got settings
	e := flagenv.Env{
		Prefix: "APP_",
		Lookup: lookupFrom(map[string]string{"APP_LOG_LEVEL": "loud", "APP_CLAIM_LEASE": "soon"}),
	}

	err := e.Parse(newFlags(&got), nil)

	require.ErrorContains(t, err, "env APP_LOG_LEVEL")
	require.ErrorContains(t, err, "env APP_CLAIM_LEASE")
}

func TestParse_BadFlag(t *testing.T) {
	t.Parallel()

	var got settings
	e := flagenv.Env{Prefix: "APP_", Lookup: lookupFrom(nil)}

	require.ErrorContains(t, e.Parse(newFlags(&got), []string{"--log-level", "loud"}), "parse flags")
}

func TestList_Set(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want flagenv.List
	}{
		{"", nil},
		{" a, ,b ,", flagenv.List{"a", "b"}},
		{"one", flagenv.List{"one"}},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			l := flagenv.List{"old"}
			require.NoError(t, l.Set(tt.in))
			require.Equal(t, tt.want, l)
		})
	}
}
