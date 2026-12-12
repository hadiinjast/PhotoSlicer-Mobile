package main

import (
	"sync/atomic"
	"testing"
)

func TestShowWindowOnlyRevealsOnce(t *testing.T) {
	host := &wailsHost{} // no window context: nothing to show, and nothing may panic
	host.ShowWindow(true)
	host.ShowWindow(false)
	if atomic.LoadInt32(&host.shown) != 0 {
		t.Fatal("without a window the reveal must not be marked as done")
	}

	atomic.StoreInt32(&host.shown, 1)
	host.ShowWindow(false) // already revealed: must be a no-op
}
