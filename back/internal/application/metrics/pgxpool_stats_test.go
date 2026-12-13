package metrics

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPgxpoolStatsCollector_CollectNonNilPool(t *testing.T) {
	cfg, err := pgxpool.ParseConfig("postgres://user:pass@127.0.0.1:1/testdb?sslmode=disable")
	require.NoError(t, err)
	cfg.MaxConns = 7

	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	collector := newPgxpoolStatsCollector(pool, "testdb")
	reg := prometheus.NewRegistry()
	require.NoError(t, reg.Register(collector))

	mfs, err := reg.Gather()
	require.NoError(t, err)

	values := make(map[string]float64, len(mfs))
	for _, mf := range mfs {
		require.Len(t, mf.GetMetric(), 1)
		metric := mf.GetMetric()[0]
		require.Len(t, metric.GetLabel(), 1)
		assert.Equal(t, "db_name", metric.GetLabel()[0].GetName())
		assert.Equal(t, "testdb", metric.GetLabel()[0].GetValue())

		if metric.GetGauge() != nil {
			values[mf.GetName()] = metric.GetGauge().GetValue()
		} else if metric.GetCounter() != nil {
			values[mf.GetName()] = metric.GetCounter().GetValue()
		}
	}

	stat := pool.Stat()
	assert.InDelta(t, float64(stat.MaxConns()), values["go_sql_max_open_connections"], 0)
	assert.InDelta(t, float64(stat.TotalConns()), values["go_sql_open_connections"], 0)
	assert.InDelta(t, float64(stat.AcquiredConns()), values["go_sql_in_use_connections"], 0)
	assert.InDelta(t, float64(stat.IdleConns()), values["go_sql_idle_connections"], 0)
	assert.InDelta(t, float64(stat.EmptyAcquireCount()), values["go_sql_wait_count_total"], 0)
	assert.InDelta(t, stat.EmptyAcquireWaitTime().Seconds(), values["go_sql_wait_duration_seconds_total"], 0)
	assert.InDelta(t, float64(stat.MaxIdleDestroyCount()), values["go_sql_max_idle_closed_total"], 0)
	assert.InDelta(t, float64(stat.MaxLifetimeDestroyCount()), values["go_sql_max_lifetime_closed_total"], 0)
}

func TestPgxpoolStatsCollector_Describe(t *testing.T) {
	collector := newPgxpoolStatsCollector(nil, "testdb")
	ch := make(chan *prometheus.Desc, 8)

	collector.Describe(ch)
	close(ch)

	count := 0
	for range ch {
		count++
	}
	assert.Equal(t, 8, count)
}
