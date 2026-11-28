package metrics

import (
	"net/http"
	"slices"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestMetrics_HTTPRequestsTotalInc(t *testing.T) {
	tests := []struct {
		name   string
		m      *Metrics
		method string
		path   string
		status string
	}{
		{
			name:   "Normal counter",
			m:      New(zap.NewNop(), nil, nil, nil),
			method: http.MethodGet,
			path:   "/api/users",
			status: "200",
		},
		{
			name:   "Nil counter does not panic",
			m:      &Metrics{log: zap.NewNop()},
			method: http.MethodPost,
			path:   "/api/users",
			status: "201",
		},
		{
			name:   "Different methods and statuses",
			m:      New(zap.NewNop(), nil, nil, nil),
			method: http.MethodDelete,
			path:   "/api/users/:id",
			status: "204",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NotPanics(t, func() {
				tt.m.HTTPRequestsTotalInc(tt.method, tt.path, tt.status)
			})
		})
	}
}

func TestMetrics_HTTPRequestsCurrentInc(t *testing.T) {
	tests := []struct {
		name string
		m    *Metrics
	}{
		{
			name: "Normal gauge",
			m:    New(zap.NewNop(), nil, nil, nil),
		},
		{
			name: "Nil gauge does not panic",
			m:    &Metrics{log: zap.NewNop()},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NotPanics(t, func() {
				tt.m.HTTPRequestsCurrentInc()
			})
		})
	}
}

func TestMetrics_HTTPRequestsCurrentDec(t *testing.T) {
	tests := []struct {
		name string
		m    *Metrics
	}{
		{
			name: "Normal gauge",
			m:    New(zap.NewNop(), nil, nil, nil),
		},
		{
			name: "Nil gauge does not panic",
			m:    &Metrics{log: zap.NewNop()},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NotPanics(t, func() {
				tt.m.HTTPRequestsCurrentDec()
			})
		})
	}
}

func TestMetrics_HTTPRequestDurationSecondsObserve(t *testing.T) {
	tests := []struct {
		name    string
		m       *Metrics
		method  string
		path    string
		elapsed float64
	}{
		{
			name:    "Normal histogram",
			m:       New(zap.NewNop(), nil, nil, nil),
			method:  http.MethodGet,
			path:    "/api/users",
			elapsed: 0.123,
		},
		{
			name:    "Nil histogram does not panic",
			m:       &Metrics{log: zap.NewNop()},
			method:  http.MethodGet,
			path:    "/api/users",
			elapsed: 0.5,
		},
		{
			name:    "Zero duration",
			m:       New(zap.NewNop(), nil, nil, nil),
			method:  http.MethodPost,
			path:    "/api/data",
			elapsed: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NotPanics(t, func() {
				tt.m.HTTPRequestDurationSecondsObserve(tt.method, tt.path, tt.elapsed)
			})
		})
	}
}

func TestMetrics_HTTPRequestsTotal_CountsPerLabels(t *testing.T) {
	m := New(zap.NewNop(), nil, nil, nil)

	m.HTTPRequestsTotalInc("GET", "/api/users", "200")
	m.HTTPRequestsTotalInc("GET", "/api/users", "200")
	m.HTTPRequestsTotalInc("POST", "/api/users", "201")

	assert.InDelta(t, 2.0,
		gatherCounterValue(t, m.HTTPRequestsTotal, "GET", "/api/users", "200"), 0)
	assert.InDelta(t, 1.0,
		gatherCounterValue(t, m.HTTPRequestsTotal, "POST", "/api/users", "201"), 0)
}

func TestMetrics_HTTPRequestsCurrent_IncDec(t *testing.T) {
	m := New(zap.NewNop(), nil, nil, nil)

	m.HTTPRequestsCurrentInc()
	m.HTTPRequestsCurrentInc()
	_, v := gatherGauge(t, m.HTTPRequestsCurrent)
	assert.InDelta(t, 2.0, v, 0)

	m.HTTPRequestsCurrentDec()
	_, v = gatherGauge(t, m.HTTPRequestsCurrent)
	assert.InDelta(t, 1.0, v, 0)
}

func TestMetrics_HTTPRequestDurationSecondsObserve_Records(t *testing.T) {
	m := New(zap.NewNop(), nil, nil, nil)

	m.HTTPRequestDurationSecondsObserve("GET", "/api/users", 0.5)

	count, sum := gatherHistogram(t, m.HTTPRequestDurationSeconds)
	assert.Equal(t, uint64(1), count)
	assert.InDelta(t, 0.5, sum, 0.0001)
}

func TestMetrics_EmailChannelSize(t *testing.T) {
	tests := []struct {
		name string
		size func() int
		want float64
	}{
		{
			name: "Empty channel",
			size: func() int { return 0 },
			want: 0,
		},
		{
			name: "Non-empty channel",
			size: func() int { return 42 },
			want: 42,
		},
		{
			name: "Nil size func",
			size: nil,
			want: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := New(zap.NewNop(), tt.size, nil, nil)

			name, got := gatherGauge(t, m.EmailChannelSize)
			assert.Equal(t, "klubok_email_channel_size", name)
			assert.InDelta(t, tt.want, got, 0)
		})
	}
}

func TestMetrics_WSConnectionsCurrent(t *testing.T) {
	tests := []struct {
		name        string
		connections func() int
		want        float64
	}{
		{
			name:        "No connections",
			connections: func() int { return 0 },
			want:        0,
		},
		{
			name:        "Active connections",
			connections: func() int { return 3 },
			want:        3,
		},
		{
			name:        "Nil connections func",
			connections: nil,
			want:        0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := New(zap.NewNop(), nil, tt.connections, nil)

			name, got := gatherGauge(t, m.WSConnectionsCurrent)
			assert.Equal(t, "klubok_ws_connections_current", name)
			assert.InDelta(t, tt.want, got, 0)
		})
	}
}

func TestMetrics_WSUniqueUsersCurrent(t *testing.T) {
	tests := []struct {
		name  string
		users func() int
		want  float64
	}{
		{
			name:  "No users",
			users: func() int { return 0 },
			want:  0,
		},
		{
			name:  "Connected users",
			users: func() int { return 5 },
			want:  5,
		},
		{
			name:  "Nil users func",
			users: nil,
			want:  0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := New(zap.NewNop(), nil, nil, tt.users)

			name, got := gatherGauge(t, m.WSUniqueUsersCurrent)
			assert.Equal(t, "klubok_ws_unique_users_current", name)
			assert.InDelta(t, tt.want, got, 0)
		})
	}
}

func gatherGauge(t *testing.T, gauge prometheus.Collector) (string, float64) {
	t.Helper()

	reg := prometheus.NewRegistry()
	reg.MustRegister(gauge)

	mfs, err := reg.Gather()
	require.NoError(t, err)
	require.Len(t, mfs, 1)
	require.Len(t, mfs[0].GetMetric(), 1)

	return mfs[0].GetName(), mfs[0].GetMetric()[0].GetGauge().GetValue()
}

func gatherHistogram(t *testing.T, h prometheus.Collector) (uint64, float64) {
	t.Helper()

	reg := prometheus.NewRegistry()
	reg.MustRegister(h)

	mfs, err := reg.Gather()
	require.NoError(t, err)
	require.Len(t, mfs, 1)
	require.Len(t, mfs[0].GetMetric(), 1)

	hist := mfs[0].GetMetric()[0].GetHistogram()

	return hist.GetSampleCount(), hist.GetSampleSum()
}

// gatherCounterValue возвращает значение counter'а vec с заданными метками.
func gatherCounterValue(t *testing.T, vec *prometheus.CounterVec, labelValues ...string) float64 {
	t.Helper()

	reg := prometheus.NewRegistry()
	reg.MustRegister(vec)

	mfs, err := reg.Gather()
	require.NoError(t, err)
	require.Len(t, mfs, 1)

	for _, metric := range mfs[0].GetMetric() {
		values := make([]string, 0, len(metric.GetLabel()))
		for _, l := range metric.GetLabel() {
			values = append(values, l.GetValue())
		}

		if slices.Equal(values, labelValues) {
			return metric.GetCounter().GetValue()
		}
	}

	t.Fatalf("counter with labels %v not found", labelValues)

	return 0
}

func TestMetrics_HTTPRequestsCurrentIncDec(t *testing.T) {
	m := New(zap.NewNop(), nil, nil, nil)

	assert.NotPanics(t, func() {
		m.HTTPRequestsCurrentInc()
		m.HTTPRequestsCurrentInc()
		m.HTTPRequestsCurrentDec()
	})
}
