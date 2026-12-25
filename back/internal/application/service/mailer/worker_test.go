package mailer

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/wneessen/go-mail"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"klubok/internal/application/service/mailer/mocks"
)

// testTimeout is the maximum time we wait for async operations in tests.
const testTimeout = 5 * time.Second

// newTestMailer creates a *Mailer backed by the given mock client.
func newTestMailer(client *mocks.MailClientMock) *Mailer {
	return &Mailer{
		from:   "Test <test@example.com>",
		client: client,
	}
}

// newTestWorker creates a Worker with a buffered channel, a mock mailer,
// a no-op logger, and the given interval.
func newTestWorker(client *mocks.MailClientMock, ch chan EmailTask, interval time.Duration) *Worker {
	return NewWorker(
		newTestMailer(client),
		ch,
		interval,
		zap.NewNop(),
	)
}

// mustSendTask sends a task on ch and fails the test if it blocks.
func mustSendTask(t *testing.T, ch chan<- EmailTask, task EmailTask) {
	t.Helper()
	select {
	case ch <- task:
	case <-time.After(testTimeout):
		t.Fatal("timed out sending task to channel")
	}
}

// await receives from ch or waits for it to close and fails the test on timeout.
func await[T any](t *testing.T, ch <-chan T, msg string) T {
	t.Helper()

	var zero T

	select {
	case v := <-ch:
		return v
	case <-time.After(testTimeout):
		t.Fatal(msg)

		return zero
	}
}

// ---------------------------------------------------------------------------
// TestWorker_NewWorker
// ---------------------------------------------------------------------------

func TestWorker_NewWorker(t *testing.T) {
	client := mocks.NewMailClientMock(t)
	ch := make(chan EmailTask, 1)
	worker := NewWorker(newTestMailer(client), ch, time.Second, zap.NewNop())

	require.NotNil(t, worker)
	assert.Equal(t, newTestMailer(client), worker.emailSvc)
	assert.Equal(t, (<-chan EmailTask)(ch), worker.ch)
	assert.Equal(t, time.Second, worker.interval)
	assert.NotNil(t, worker.log)
	assert.Nil(t, worker.cancel)
}

// ---------------------------------------------------------------------------
// TestWorker_SendsEmail
// ---------------------------------------------------------------------------

func TestWorker_SendsEmail(t *testing.T) {
	client := mocks.NewMailClientMock(t)
	ch := make(chan EmailTask, 1)

	sent := make(chan struct{})
	client.EXPECT().
		DialAndSendWithContext(mock.Anything, mock.Anything).
		Run(func(_ context.Context, _ ...*mail.Msg) {
			close(sent)
		}).
		Return(nil).
		Once()

	worker := newTestWorker(client, ch, time.Microsecond)
	worker.Start(t.Context())
	defer worker.Stop()

	mustSendTask(t, ch, EmailTask{
		Recipients: []string{"user@example.com"},
		Subject:    "Test",
		Template:   TemplateAuthCode,
		Data:       map[string]any{"code": "123456", "timeString": "5 минут"},
	})

	await(t, sent, "timed out waiting for email to be sent")
}

// ---------------------------------------------------------------------------
// TestWorker_RespectsInterval
// ---------------------------------------------------------------------------

func TestWorker_RespectsInterval(t *testing.T) {
	client := mocks.NewMailClientMock(t)
	ch := make(chan EmailTask, 2)

	var (
		callCount     atomic.Int64
		firstCallTime atomic.Value // time.Time
		secondCallCh  = make(chan struct{})
	)

	// First call: record start time.
	client.EXPECT().
		DialAndSendWithContext(mock.Anything, mock.Anything).
		Run(func(_ context.Context, _ ...*mail.Msg) {
			callCount.Add(1)
			firstCallTime.Store(time.Now())
		}).
		Return(nil).
		Once()

	// Second call: record time and signal completion.
	client.EXPECT().
		DialAndSendWithContext(mock.Anything, mock.Anything).
		Run(func(_ context.Context, _ ...*mail.Msg) {
			callCount.Add(1)
			close(secondCallCh)
		}).
		Return(nil).
		Once()

	interval := 50 * time.Millisecond
	worker := newTestWorker(client, ch, interval)
	worker.Start(t.Context())
	defer worker.Stop()

	mustSendTask(t, ch, EmailTask{
		Recipients: []string{"a@example.com"},
		Subject:    "First",
		Template:   TemplateAuthCode,
		Data:       map[string]any{"code": "111", "timeString": "5 минут"},
	})
	mustSendTask(t, ch, EmailTask{
		Recipients: []string{"b@example.com"},
		Subject:    "Second",
		Template:   TemplateAuthCode,
		Data:       map[string]any{"code": "222", "timeString": "5 минут"},
	})

	// Wait for the second call.
	await(t, secondCallCh, "timed out waiting for second email call")

	firstTime, ok := firstCallTime.Load().(time.Time)
	require.True(t, ok, "first call timestamp should be set")
	elapsed := time.Since(firstTime)
	assert.GreaterOrEqual(t, elapsed, interval,
		"worker did not respect interval between sends")
}

// ---------------------------------------------------------------------------
// TestWorker_StopViaContextCancellation
// ---------------------------------------------------------------------------

func TestWorker_StopViaContextCancellation(t *testing.T) {
	client := mocks.NewMailClientMock(t)
	ch := make(chan EmailTask, 4)

	// Strict mock without EXPECT: any DialAndSendWithContext call fails the test.
	worker := newTestWorker(client, ch, time.Microsecond)
	ctx, cancel := context.WithCancel(t.Context())
	worker.Start(ctx)
	cancel()

	// The goroutine must notice the parent context cancellation and exit.
	await(t, worker.done, "worker did not exit after context cancellation")

	// The goroutine has exited: tasks pushed into the buffer must stay
	// unconsumed and no email must be sent.
	for i := range 3 {
		mustSendTask(t, ch, EmailTask{
			Recipients: []string{"user@example.com"},
			Subject:    fmt.Sprintf("Should not send %d", i),
			Template:   TemplateAuthCode,
			Data:       map[string]any{"code": "000", "timeString": "5 минут"},
		})
	}

	assert.Len(t, ch, 3, "exited worker must not consume tasks")
	assert.Empty(t, client.Calls, "exited worker must not send emails")
}

// ---------------------------------------------------------------------------
// TestWorker_StopViaStop
// ---------------------------------------------------------------------------

func TestWorker_StopViaStop(t *testing.T) {
	client := mocks.NewMailClientMock(t)
	ch := make(chan EmailTask, 1)

	done := make(chan struct{})
	client.EXPECT().
		DialAndSendWithContext(mock.Anything, mock.Anything).
		Run(func(_ context.Context, _ ...*mail.Msg) {
			close(done)
		}).
		Return(nil).
		Once()

	worker := newTestWorker(client, ch, time.Microsecond)
	worker.Start(t.Context())

	mustSendTask(t, ch, EmailTask{
		Recipients: []string{"user@example.com"},
		Subject:    "Test",
		Template:   TemplateAuthCode,
		Data:       map[string]any{"code": "123", "timeString": "5 минут"},
	})

	// Wait for the send to complete.
	await(t, done, "timed out waiting for send")

	// Stop must block until the worker goroutine has exited.
	worker.Stop()

	// The goroutine has exited: a pushed task must stay unconsumed and
	// no second email must be sent (the mock allows only one call).
	mustSendTask(t, ch, EmailTask{
		Recipients: []string{"user@example.com"},
		Subject:    "Should not send after stop",
		Template:   TemplateAuthCode,
		Data:       map[string]any{"code": "000", "timeString": "5 минут"},
	})

	assert.Len(t, ch, 1, "exited worker must not consume tasks")
	assert.Len(t, client.Calls, 1, "exited worker must not send emails")
}

// ---------------------------------------------------------------------------
// TestWorker_ChannelClosed
// ---------------------------------------------------------------------------

func TestWorker_ChannelClosed(t *testing.T) {
	client := mocks.NewMailClientMock(t)
	ch := make(chan EmailTask, 1)

	done := make(chan struct{})
	client.EXPECT().
		DialAndSendWithContext(mock.Anything, mock.Anything).
		Run(func(_ context.Context, _ ...*mail.Msg) {
			close(done)
		}).
		Return(nil).
		Once()

	worker := newTestWorker(client, ch, time.Microsecond)
	worker.Start(t.Context())

	mustSendTask(t, ch, EmailTask{
		Recipients: []string{"user@example.com"},
		Subject:    "Last task",
		Template:   TemplateAuthCode,
		Data:       map[string]any{"code": "000", "timeString": "5 минут"},
	})

	// Wait for the call.
	await(t, done, "timed out waiting for send")

	// Close the channel – the worker must exit its loop on the closed channel
	// without any explicit cancellation.
	close(ch)

	await(t, worker.done, "worker did not exit after the channel was closed")

	worker.Stop() // must return immediately: the goroutine has already exited

	assert.Len(t, client.Calls, 1, "worker must send exactly one email before exit")
}

// ---------------------------------------------------------------------------
// TestWorker_SendError_DoesNotCrash
// ---------------------------------------------------------------------------

func TestWorker_SendError_DoesNotCrash(t *testing.T) {
	client := mocks.NewMailClientMock(t)
	ch := make(chan EmailTask, 2)

	var callCount atomic.Int64
	done := make(chan struct{})

	sendErr := errors.New("smtp connection refused")
	client.EXPECT().
		DialAndSendWithContext(mock.Anything, mock.Anything).
		Run(func(_ context.Context, _ ...*mail.Msg) {
			callCount.Add(1)
		}).
		Return(sendErr).
		Once()

	client.EXPECT().
		DialAndSendWithContext(mock.Anything, mock.Anything).
		Run(func(_ context.Context, _ ...*mail.Msg) {
			callCount.Add(1)
			close(done)
		}).
		Return(nil).
		Once()

	worker := newTestWorker(client, ch, time.Microsecond)
	worker.Start(t.Context())
	defer worker.Stop()

	mustSendTask(t, ch, EmailTask{
		Recipients: []string{"user@example.com"},
		Subject:    "Error test",
		Template:   TemplateAuthCode,
		Data:       map[string]any{"code": "err", "timeString": "5 минут"},
	})

	// Wait for the first call (error case).
	require.Eventually(t, func() bool {
		return callCount.Load() >= 1
	}, testTimeout, 5*time.Millisecond, "expected first DialAndSendWithContext call")

	// The worker should still be alive and accept another task.
	mustSendTask(t, ch, EmailTask{
		Recipients: []string{"user2@example.com"},
		Subject:    "Second attempt",
		Template:   TemplateAuthCode,
		Data:       map[string]any{"code": "ok", "timeString": "5 минут"},
	})

	// Wait for the second call.
	await(t, done, "timed out waiting for second call")
}

func TestWorker_SendErrorLogsFailure(t *testing.T) {
	client := mocks.NewMailClientMock(t)
	ch := make(chan EmailTask, 1)

	client.EXPECT().
		DialAndSendWithContext(mock.Anything, mock.Anything).
		Return(errors.New("smtp connection refused")).
		Once()

	core, logs := observer.New(zapcore.DebugLevel)
	worker := NewWorker(newTestMailer(client), ch, time.Microsecond, zap.New(core))
	worker.Start(t.Context())
	defer worker.Stop()

	mustSendTask(t, ch, EmailTask{
		Recipients: []string{"user@example.com"},
		Subject:    "Error log test",
		Template:   TemplateAuthCode,
		Data:       map[string]any{"code": "err", "timeString": "5 минут"},
	})

	require.Eventually(t, func() bool {
		return logs.FilterMessage("Failed to send email").Len() == 1
	}, testTimeout, 5*time.Millisecond)

	entry := logs.FilterMessage("Failed to send email").All()[0]
	assert.Equal(t, zapcore.ErrorLevel, entry.Level)

	fields := entry.ContextMap()
	assert.Equal(t, "Error log test", fields["subject"])
	assert.Contains(t, fields, "recipients")
	assert.Contains(t, fields, "error")
}

// ---------------------------------------------------------------------------
// TestWorker_SendWithTimeout_RespectsDeadline
// ---------------------------------------------------------------------------

func TestWorker_SendWithTimeout_RespectsDeadline(t *testing.T) {
	client := mocks.NewMailClientMock(t)
	ch := make(chan EmailTask, 1)

	// Capture the send deadline and call time via a Run callback.
	type callInfo struct {
		deadline    time.Time
		hasDeadline bool
		when        time.Time
	}

	callCh := make(chan callInfo, 1)
	client.EXPECT().
		DialAndSendWithContext(mock.Anything, mock.Anything).
		Run(func(ctx context.Context, _ ...*mail.Msg) {
			deadline, hasDeadline := ctx.Deadline()

			select {
			case callCh <- callInfo{deadline: deadline, hasDeadline: hasDeadline, when: time.Now()}:
			default:
			}
		}).
		Return(nil).
		Once()

	worker := newTestWorker(client, ch, time.Microsecond)
	worker.Start(t.Context())
	defer worker.Stop()

	mustSendTask(t, ch, EmailTask{
		Recipients: []string{"user@example.com"},
		Subject:    "Timeout test",
		Template:   TemplateAuthCode,
		Data:       map[string]any{"code": "slow", "timeString": "5 минут"},
	})

	// Receive the call info from the callback.
	var info callInfo
	select {
	case info = <-callCh:
	case <-time.After(testTimeout):
		t.Fatal("timed out waiting for DialAndSendWithContext call")
	}

	require.True(t, info.hasDeadline, "expected a deadline on the context passed to Send")

	// The deadline is set as callStart + defaultTimeout; anything noticeably
	// shorter or longer means the send timeout is wrong.
	sendTimeout := info.deadline.Sub(info.when)
	assert.GreaterOrEqual(t, sendTimeout, time.Duration(0),
		"deadline must not be in the past relative to the send call")
	assert.LessOrEqual(t, sendTimeout, defaultTimeout,
		"send deadline must not exceed %s", defaultTimeout)
	assert.GreaterOrEqual(t, sendTimeout, defaultTimeout-100*time.Millisecond,
		"send deadline must be close to %s", defaultTimeout)
}

// ---------------------------------------------------------------------------
// TestWorker_DoubleStartStop
// ---------------------------------------------------------------------------

func TestWorker_DoubleStartStop(t *testing.T) {
	client := mocks.NewMailClientMock(t)
	ch := make(chan EmailTask, 10)

	// Strict mock without EXPECT: no email must be sent, since no task is
	// ever pushed into the channel.
	worker := newTestWorker(client, ch, time.Microsecond)

	// The second Start must stop the first goroutine (no leak), and both
	// Stop calls must complete without panic or deadlock.
	worker.Start(t.Context())
	worker.Start(t.Context())

	worker.Stop()
	worker.Stop() // second stop is a no-op

	select {
	case <-worker.done:
	default:
		t.Fatal("worker goroutine has not exited after Stop")
	}

	assert.Empty(t, client.Calls, "worker must not send emails")
}

// ---------------------------------------------------------------------------
// TestWorker_IntervalCancellation
// ---------------------------------------------------------------------------

func TestWorker_IntervalCancellation(t *testing.T) {
	client := mocks.NewMailClientMock(t)
	ch := make(chan EmailTask, 1)

	done := make(chan struct{})
	client.EXPECT().
		DialAndSendWithContext(mock.Anything, mock.Anything).
		Run(func(_ context.Context, _ ...*mail.Msg) {
			close(done)
		}).
		Return(nil).
		Once()

	interval := time.Hour // very long interval
	worker := newTestWorker(client, ch, interval)
	worker.Start(t.Context())

	mustSendTask(t, ch, EmailTask{
		Recipients: []string{"user@example.com"},
		Subject:    "Cancel during interval",
		Template:   TemplateAuthCode,
		Data:       map[string]any{"code": "cancel", "timeString": "5 минут"},
	})

	// Wait for the send to happen (it should happen despite the long interval
	// because the interval is only between sends, not before the first).
	await(t, done, "expected first send to complete")

	// Now stop – this must interrupt the interval wait: Stop blocks until the
	// goroutine exits, so if the worker ignored ctx.Done() while waiting for
	// the interval, Stop would hang for the whole interval.
	stopped := make(chan struct{})
	go func() {
		worker.Stop()
		close(stopped)
	}()

	await(t, stopped, "Stop did not return promptly: the interval wait was not interrupted by context cancellation")

	assert.Len(t, client.Calls, 1, "worker must send exactly one email")
}
