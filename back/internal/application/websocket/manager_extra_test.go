package websocket

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestManager_DefaultValues(t *testing.T) {
	assert.Equal(t, 10*time.Minute, defaultCacheTTL)
	assert.Equal(t, 3*time.Second, defaultStopTimeout)
	assert.Equal(t, 120*time.Second, defaultKeepaliveTime)

	wm := newTestManager()
	wm.setupEngine()

	assert.Equal(t, defaultKeepaliveTime, wm.engine.KeepaliveTime)
	assert.True(t, wm.engine.ReleaseWebsocketPayload)
}

func TestManager_StartError(t *testing.T) {
	wm := newTestManager()
	wm.port = -1
	wm.setupEngine()

	err := wm.Start()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nbio.Start failed")
	assert.False(t, wm.started.Load())

	wm.Stop()
}

func TestManager_StartStop(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)

	wm := newTestManager()
	wm.log = zap.New(core)
	wm.port = 0
	wm.setupEngine()

	require.NoError(t, wm.Start())
	assert.True(t, wm.started.Load())

	wm.Stop()
	assert.True(t, wm.started.Load())
	assert.Empty(t, logs.FilterMessage("Shutdown failed").All())
}
