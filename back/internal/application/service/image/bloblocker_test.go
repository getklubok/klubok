package image

import (
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestBlobLocker_SameHashIsSerialized(t *testing.T) {
	// Один P: после выхода второй горутины с close(started) она гарантированно
	// либо заблокируется на entry.mu, либо дойдёт до close(acquired), поэтому
	// негативная проверка не зависит от задержки планировщика.
	prevProcs := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(prevProcs)

	locker := newBlobLocker()

	release := locker.lock("hash")

	started := make(chan struct{})
	acquired := make(chan struct{})

	go func() {
		close(started)
		unlock := locker.lock("hash")
		close(acquired)
		unlock()
	}()

	<-started
	runtime.Gosched()

	select {
	case <-acquired:
		t.Fatal("second lock acquired before first was released")
	default:
	}

	release()

	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatal("second lock was not acquired after release")
	}
}

func TestBlobLocker_DifferentHashesAreIndependent(t *testing.T) {
	locker := newBlobLocker()

	release := locker.lock("a")
	defer release()

	acquired := make(chan struct{})

	go func() {
		unlock := locker.lock("b")
		close(acquired)
		unlock()
	}()

	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatal("lock on another hash waited for an unrelated blob")
	}
}

func TestBlobLocker_RemovesReleasedEntry(t *testing.T) {
	locker := newBlobLocker()

	unlock := locker.lock("hash")

	locker.mu.Lock()
	_, ok := locker.entries["hash"]
	locker.mu.Unlock()

	assert.True(t, ok)

	unlock()

	locker.mu.Lock()
	_, ok = locker.entries["hash"]
	locker.mu.Unlock()

	assert.False(t, ok)
}
