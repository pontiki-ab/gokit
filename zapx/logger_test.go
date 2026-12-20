package zapx_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/pontiki-ab/gokit/v3/zapx"
)

type syncBuffer struct {
	bytes.Buffer
}

func (*syncBuffer) Sync() error { return nil }

func TestNew_WritesRedactedJSON(t *testing.T) {
	t.Parallel()

	var out syncBuffer
	l := zapx.NewLogger(zapx.Options{Level: zapcore.InfoLevel}, &out)
	l.Debug("dropped")
	l.With(zap.String("api_key", "k")).Info("hello", zap.String("Password", "p"), zap.String("user", "ann"))

	var line map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &line))
	_, err := time.Parse("2006-01-02T15:04:05.000Z0700", line["ts"].(string))
	require.NoError(t, err)
	require.Equal(t, "info", line["level"])
	require.Equal(t, "hello", line["msg"])
	require.Equal(t, redacted, line["api_key"])
	require.Equal(t, redacted, line["Password"])
	require.Equal(t, "ann", line["user"])
	require.NotEmpty(t, line["caller"])
}

func TestNew_StacktraceOnError(t *testing.T) {
	t.Parallel()

	var out syncBuffer
	zapx.NewLogger(zapx.Options{}, &out).Error("bad")

	var line map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &line))
	require.NotEmpty(t, line["stacktrace"])
}

func TestNew_DefaultsToStdout(t *testing.T) {
	t.Parallel()

	l := zapx.New(zapx.Options{Level: zapcore.FatalLevel})
	require.False(t, l.Core().Enabled(zapcore.InfoLevel))
}

func TestWithSink(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		keys       []string
		wantFields map[string]any
	}{
		{
			name:       "default keys",
			wantFields: map[string]any{"ssn": "1", "token": redacted, "user": "ann"},
		},
		{
			name:       "custom keys",
			keys:       []string{"ssn"},
			wantFields: map[string]any{"ssn": redacted, "token": "t", "user": "ann"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var out syncBuffer
			sink := &fakeSink{}
			l := zapx.WithSink(zapx.NewLogger(zapx.Options{Level: zapcore.InfoLevel}, &out), sink, zapcore.WarnLevel, tt.keys...)
			l.Info("stdout only")
			l.Warn("both", zap.String("ssn", "1"), zap.String("token", "t"), zap.String("user", "ann"))

			got := sink.all()
			require.Len(t, got, 1)
			require.Equal(t, "both", got[0].Message)
			require.NotEmpty(t, got[0].Caller)
			require.Equal(t, tt.wantFields, got[0].Fields)

			lines := bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n"))
			require.Len(t, lines, 2)
			var line map[string]any
			require.NoError(t, json.Unmarshal(lines[1], &line))
			require.Equal(t, redacted, line["token"])
			require.Equal(t, "1", line["ssn"])
		})
	}
}

func TestWithSink_SinkBelowLoggerLevel(t *testing.T) {
	t.Parallel()

	var out syncBuffer
	sink := &fakeSink{}
	l := zapx.WithSink(zapx.NewLogger(zapx.Options{Level: zapcore.WarnLevel}, &out), sink, zapcore.InfoLevel)
	l.Info("sink only")

	require.Empty(t, out.String())
	require.Len(t, sink.all(), 1)
}

func TestWithSink_LeavesLoggerUnchanged(t *testing.T) {
	t.Parallel()

	var out syncBuffer
	sink := &fakeSink{}
	base := zapx.NewLogger(zapx.Options{Level: zapcore.InfoLevel}, &out)
	zapx.WithSink(base, sink, zapcore.InfoLevel)
	base.Info("m")

	require.Empty(t, sink.all())
	require.NotEmpty(t, out.String())
}
