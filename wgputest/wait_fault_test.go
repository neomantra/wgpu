// Copyright 2026 The GoGPU Authors
// SPDX-License-Identifier: MIT

//go:build !rust && !(js && wasm)

package wgputest_test

import (
	"errors"
	"testing"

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
