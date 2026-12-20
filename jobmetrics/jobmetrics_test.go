package jobmetrics_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"

	"github.com/pontiki-ab/gokit/v3/jobmetrics"
)

func TestObserve(t *testing.T) {
	t.Parallel()

	reg := prometheus.NewRegistry()
	poll := jobmetrics.New(reg, "alerts", "grafana_poll")
	scan := jobmetrics.New(reg, "alerts", "scan")

	poll.Observe(time.Now().Add(-time.Second), nil)
	poll.Observe(time.Now(), errors.New("boom"))
	scan.Observe(time.Now(), errors.New("boom"))

	require.NoError(t, testutil.GatherAndCompare(reg, strings.NewReader(`
# HELP alerts_job_runs_total Runs of a background job by result: success or error.
# TYPE alerts_job_runs_total counter
alerts_job_runs_total{result="error",task="grafana_poll"} 1
alerts_job_runs_total{result="success",task="grafana_poll"} 1
alerts_job_runs_total{result="error",task="scan"} 1
alerts_job_runs_total{result="success",task="scan"} 0
`), "alerts_job_runs_total"))

	families, err := reg.Gather()
	require.NoError(t, err)
	last := map[string]float64{}
	for _, f := range families {
		if f.GetName() != "alerts_job_last_success_timestamp_seconds" {
			continue
		}
		for _, m := range f.GetMetric() {
			last[m.GetLabel()[0].GetValue()] = m.GetGauge().GetValue()
		}
	}
	require.InDelta(t, float64(time.Now().Unix()), last["grafana_poll"], 5)
	require.InDelta(t, 0, last["scan"], 0)
}
