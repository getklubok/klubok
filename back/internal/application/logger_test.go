package application

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"klubok/internal/domain"
)

func TestNewLogger(t *testing.T) {
	tests := []struct {
		name         string
		level        zapcore.Level
		env          domain.Environment
		wantDebug    bool
		wantSampling bool
	}{
		{
			name:         "development debug logger",
			level:        zapcore.DebugLevel,
			env:          domain.EnvironmentLocal,
			wantDebug:    true,
			wantSampling: false,
		},
		{
			name:         "production info logger",
			level:        zapcore.InfoLevel,
			env:          domain.EnvironmentProd,
			wantDebug:    false,
			wantSampling: true,
		},
		{
			name:         "local info logger",
			level:        zapcore.InfoLevel,
			env:          domain.EnvironmentLocal,
			wantDebug:    false,
			wantSampling: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger, err := NewLogger(tt.level, tt.env)
			require.NoError(t, err)
			require.NotNil(t, logger)

			assert.Equal(t, tt.wantDebug, logger.Core().Enabled(zapcore.DebugLevel))
			_, isSampling := logger.Core().(*samplingCore)
			assert.Equal(t, tt.wantSampling, isSampling)
		})
	}
}

func TestSamplingCore_SamplesInfoAndPassesWarn(t *testing.T) {
	infoCore, infoLogs := observer.New(zapcore.InfoLevel)
	warnCore, warnLogs := observer.New(zapcore.InfoLevel)

	core := &samplingCore{
		core:    warnCore,
		sampler: zapcore.NewSamplerWithOptions(infoCore, time.Second, 1, 10),
	}
	logger := zap.New(core)

	for range 20 {
		logger.Info("sampled info")
	}
	for range 3 {
		logger.Warn("warn")
	}

	assert.Equal(t, 2, infoLogs.FilterMessage("sampled info").Len())
	assert.Equal(t, 3, warnLogs.FilterMessage("warn").Len())
}

func TestSamplingCore_WithAndFields(t *testing.T) {
	core, logs := observer.New(zapcore.InfoLevel)
	s := &samplingCore{
		core:    core,
		sampler: zapcore.NewSamplerWithOptions(core, time.Second, 1, 10),
	}
	logger := zap.New(s).With(zap.String("component", "test"))

	logger.Warn("warn with field")
	logger.Info("info with field")

	entries := logs.FilterMessage("warn with field").All()
	require.Len(t, entries, 1)
	assert.Equal(t, "test", entries[0].ContextMap()["component"])

	entries = logs.FilterMessage("info with field").All()
	require.Len(t, entries, 1)
	assert.Equal(t, "test", entries[0].ContextMap()["component"])
}

func TestSamplingCore_EnabledCheckWriteSync(t *testing.T) {
	core, logs := observer.New(zapcore.WarnLevel)
	samplerCore, samplerLogs := observer.New(zapcore.WarnLevel)

	s := &samplingCore{core: core, sampler: samplerCore}

	assert.False(t, s.Enabled(zapcore.InfoLevel))
	assert.True(t, s.Enabled(zapcore.WarnLevel))

	assert.Nil(t, s.Check(zapcore.Entry{Level: zapcore.InfoLevel}, nil))

	ce := s.Check(zapcore.Entry{Level: zapcore.WarnLevel, Message: "checked warn"}, nil)
	require.NotNil(t, ce)
	ce.Write()

	require.NoError(t, s.Write(zapcore.Entry{Level: zapcore.InfoLevel, Message: "written info"}, nil))
	require.NoError(t, s.Write(zapcore.Entry{Level: zapcore.WarnLevel, Message: "written warn"}, nil))

	assert.Equal(t, 1, logs.FilterMessage("checked warn").Len())
	assert.Equal(t, 1, logs.FilterMessage("written warn").Len())
	assert.Equal(t, 1, samplerLogs.FilterMessage("written info").Len())

	require.NoError(t, s.Sync())
}
