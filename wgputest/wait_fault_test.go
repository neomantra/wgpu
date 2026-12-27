// Copyright 2026 The GoGPU Authors
// SPDX-License-Identifier: MIT

//go:build !rust && !(js && wasm)

package wgputest_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/gogpu/wgpu"
	"github.com/gogpu/wgpu/wgputest"
)

// TestWaitIdleFault proves the wait fault reaches both blocking waits: the
// one Device.WaitIdle returns and the one inside Device.Poll(PollWait). A
// fault that is not a device loss does not lose the device.
func TestWaitIdleFault(t *testing.T) {
	waitErr := errors.New("wait refused")
	device, _, cleanup, err := wgputest.NewNoopDevice(wgputest.WithFaults(wgputest.Faults{WaitIdle: waitErr}))
	if err != nil {
		t.Fatalf("NewNoopDevice: %v", err)
	}
	defer cleanup()

	if err := device.WaitIdle(); !errors.Is(err, waitErr) {
		t.Errorf("WaitIdle error = %v, want %v", err, waitErr)
	}
	if device.Poll(wgpu.PollWait) {
		t.Error("Poll(PollWait) = true after a failed wait with no pending map")
	}
	if info, lost := device.LostInfo(); lost {
		t.Errorf("device lost (%+v) by a wait failure that is not a device loss", info)
	}
}

// newPendingMap returns a buffer with a map request that no poll has resolved.
func newPendingMap(t *testing.T, device *wgpu.Device) (*wgpu.Buffer, *wgpu.MapPending) {
	t.Helper()
	buffer, err := device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "wait-fault",
		Size:  16,
		Usage: wgpu.BufferUsageMapRead | wgpu.BufferUsageCopyDst,
	})
	if err != nil {
		t.Fatalf("CreateBuffer: %v", err)
	}
	pending, err := buffer.MapAsync(wgpu.MapModeRead, 0, 16)
	if err != nil {
		buffer.Release()
		t.Fatalf("MapAsync: %v", err)
	}
	if ready, _ := pending.Status(); ready {
		t.Fatal("the map resolved without a poll; the test needs a pending map")
	}
	return buffer, pending
}

// TestPollWaitDeviceLostRejectsPendingMaps: when the blocking wait of
// Poll(PollWait) loses the device, no later poll can resolve the pending maps,
// so they are rejected with ErrMapDeviceLost. Before the fix they stayed
// pending and MapPending.Wait blocked until its context ended.
func TestPollWaitDeviceLostRejectsPendingMaps(t *testing.T) {
	device, _, cleanup, err := wgputest.NewNoopDevice(wgputest.WithFaults(wgputest.Faults{
		WaitIdle: fmt.Errorf("simulated loss: %w", wgpu.ErrDeviceLost),
	}))
	if err != nil {
		t.Fatalf("NewNoopDevice: %v", err)
	}
	defer cleanup()
	buffer, pending := newPendingMap(t, device)
	defer buffer.Release()
	defer pending.Release()

	if !device.Poll(wgpu.PollWait) {
		t.Error("Poll(PollWait) = false, want true: it resolved a pending map, with an error")
	}
	if ready, err := pending.Status(); !ready || !errors.Is(err, wgpu.ErrMapDeviceLost) {
		t.Fatalf("Status = (%t, %v), want (true, %v)", ready, err, wgpu.ErrMapDeviceLost)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := pending.Wait(ctx); !errors.Is(err, wgpu.ErrMapDeviceLost) {
		t.Errorf("Wait error = %v, want %v", err, wgpu.ErrMapDeviceLost)
	}
	if _, lost := device.LostInfo(); !lost {
		t.Error("the device is not lost after its wait reported a device loss")
	}

	// Nothing is left to resolve, and the buffer is back to unmapped.
	if device.Poll(wgpu.PollWait) {
		t.Error("second Poll(PollWait) = true with no pending map")
	}
	if err := buffer.Unmap(); !errors.Is(err, wgpu.ErrMapNotMapped) {
		t.Errorf("Unmap after a rejected map = %v, want %v", err, wgpu.ErrMapNotMapped)
	}
}

// TestPollWaitOtherFailureLeavesMapsPending: a wait that fails without losing
// the device may succeed next time, so its pending maps stay pending.
func TestPollWaitOtherFailureLeavesMapsPending(t *testing.T) {
	device, _, cleanup, err := wgputest.NewNoopDevice(wgputest.WithFaults(wgputest.Faults{
		WaitIdle: errors.New("wait refused"),
	}))
	if err != nil {
		t.Fatalf("NewNoopDevice: %v", err)
	}
	defer cleanup()
	buffer, pending := newPendingMap(t, device)
	defer buffer.Release()
	defer pending.Release()

	if device.Poll(wgpu.PollWait) {
		t.Error("Poll(PollWait) = true after a failed wait")
	}
	if ready, err := pending.Status(); ready {
		t.Errorf("Status = (true, %v), want the map still pending", err)
	}
	if info, lost := device.LostInfo(); lost {
		t.Errorf("device lost (%+v) by a wait failure that is not a device loss", info)
	}
}

// newLostWaitDevice returns a noop device whose blocking wait reports a device
// loss.
func newLostWaitDevice(t *testing.T) *wgpu.Device {
	t.Helper()
	device, _, cleanup, err := wgputest.NewNoopDevice(wgputest.WithFaults(wgputest.Faults{
		WaitIdle: fmt.Errorf("simulated loss: %w", wgpu.ErrDeviceLost),
	}))
	if err != nil {
		t.Fatalf("NewNoopDevice: %v", err)
	}
	t.Cleanup(cleanup)
	return device
}

// TestPollWaitDeviceLostAfterCanceledMap: Unmap cancels a pending map but
// leaves its entry in the device's tracker, so a buffer mapped again is
// tracked twice. The loss must reject the live request once, with
// ErrMapDeviceLost, and the stale entry must not signal it again.
func TestPollWaitDeviceLostAfterCanceledMap(t *testing.T) {
	device := newLostWaitDevice(t)
	buffer, canceled := newPendingMap(t, device)
	defer buffer.Release()
	if err := buffer.Unmap(); err != nil {
		t.Fatalf("Unmap of a pending map: %v", err)
	}
	canceled.Release()
	pending, err := buffer.MapAsync(wgpu.MapModeRead, 0, 16)
	if err != nil {
		t.Fatalf("second MapAsync: %v", err)
	}
	defer pending.Release()

	if !device.Poll(wgpu.PollWait) {
		t.Error("Poll(PollWait) = false, want true: it rejected the live map")
	}
	if ready, err := pending.Status(); !ready || !errors.Is(err, wgpu.ErrMapDeviceLost) {
		t.Fatalf("Status = (%t, %v), want (true, %v)", ready, err, wgpu.ErrMapDeviceLost)
	}
}

// TestPollWaitDeviceLostWithOnlyCanceledMap: a tracker that holds nothing but
// an already canceled request has no pending map to reject, so Poll reports
// that it resolved none.
func TestPollWaitDeviceLostWithOnlyCanceledMap(t *testing.T) {
	device := newLostWaitDevice(t)
	buffer, canceled := newPendingMap(t, device)
	defer buffer.Release()
	if err := buffer.Unmap(); err != nil {
		t.Fatalf("Unmap of a pending map: %v", err)
	}
	defer canceled.Release()

	if device.Poll(wgpu.PollWait) {
		t.Error("Poll(PollWait) = true with no pending map")
	}
	if ready, err := canceled.Status(); !ready || !errors.Is(err, wgpu.ErrMapCanceled) {
		t.Errorf("canceled map Status = (%t, %v), want (true, %v)", ready, err, wgpu.ErrMapCanceled)
	}
}
