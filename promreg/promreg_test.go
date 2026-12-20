package promreg_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pontiki-ab/gokit/v3/promreg"
)

func TestNew(t *testing.T) {
	t.Parallel()

	families, err := promreg.New().Gather()

	require.NoError(t, err)
	names := map[string]bool{}
	for _, f := range families {
		names[f.GetName()] = true
	}
	require.True(t, names["go_goroutines"])
	require.True(t, names["go_build_info"])
}
