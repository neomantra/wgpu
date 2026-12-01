// Copyright 2025 The GoGPU Authors
// SPDX-License-Identifier: MIT

//go:build darwin && !(js && wasm)

package metal

import (
	"testing"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu/internal/hal"
)

func TestSurfaceTextureCreateView(t *testing.T) {
	if err := Init(); err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	pool := NewAutoreleasePool()
	defer pool.Drain()

	layer := MsgSend(ID(GetClass("CAMetalLayer")), Sel("new"))
	if layer == 0 {
		t.Fatal("CAMetalLayer new returned nil")
	}
	defer Release(layer)

	backend := Backend{}
	inst, err := backend.CreateInstance(&hal.InstanceDescriptor{
		Backends: gputypes.Backends(1 << gputypes.BackendMetal),
	})
	if err != nil {
		t.Fatalf("CreateInstance failed: %v", err)
	}
	instance := inst.(*Instance)

	surface, err := instance.CreateSurface(hal.SurfaceTarget{
		Kind:         hal.SurfaceTargetMetalLayer,
		WindowHandle: uintptr(layer),
	})
	if err != nil {
		t.Fatalf("CreateSurface failed: %v", err)
	}
	defer surface.Destroy()

	adapters := instance.EnumerateAdapters(surface)
	if len(adapters) == 0 {
		skipWithoutMetal(t, "no Metal adapters available")
	}
	adapter := adapters[0].Adapter
	defer adapter.Destroy()

	open, err := adapter.Open(gputypes.Features(0), gputypes.DefaultLimits())
	if err != nil {
		t.Fatalf("Adapter.Open failed: %v", err)
	}
	defer open.Device.Destroy()

	config := &hal.SurfaceConfiguration{
		Format:      gputypes.TextureFormatBGRA8Unorm,
		Width:       64,
		Height:      64,
		PresentMode: hal.PresentModeFifo,
		Usage:       gputypes.TextureUsageRenderAttachment,
		AlphaMode:   hal.CompositeAlphaModeOpaque,
	}
	if err := surface.Configure(open.Device, config); err != nil {
		t.Fatalf("Configure failed: %v", err)
	}

	acquired, err := surface.AcquireTexture(nil)
	if err != nil {
		t.Fatalf("AcquireTexture failed: %v", err)
	}
	if acquired.Texture == nil {
		t.Fatal("AcquireTexture returned nil texture")
	}

	view, err := open.Device.CreateTextureView(acquired.Texture, nil)
	if err != nil {
		t.Fatalf("CreateTextureView failed: %v", err)
	}
	if view == nil {
		t.Fatal("CreateTextureView returned nil")
	}
	tv, ok := view.(*TextureView)
	if !ok || tv.raw == 0 {
		t.Fatal("CreateTextureView returned nil raw texture view")
	}
	view.Destroy()

	surface.DiscardTexture(acquired.Texture)
}

// TestMacOSOnlySelectorsSkippedWhenUnavailable verifies that Metal device and
// CAMetalLayer selectors marked API_UNAVAILABLE(ios) (isLowPower, isHeadless,
// isRemovable, isDepth24Stencil8PixelFormatSupported, and setDisplaySyncEnabled:)
// check respondsToSelector: rather than throwing NSInvalidArgumentException
// when sent to an Objective-C object that does not implement them, and that
// GOOS=ios classifies Apple SoC GPUs as IntegratedGPU.
func TestMacOSOnlySelectorsSkippedWhenUnavailable(t *testing.T) {
	if err := Init(); err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	pool := NewAutoreleasePool()
	defer pool.Drain()

	obj := MsgSend(ID(GetClass("NSObject")), Sel("new"))
	if obj == 0 {
		t.Fatal("NSObject new returned nil")
	}
	defer Release(obj)

	if RespondsToSelector(obj, Sel("setDisplaySyncEnabled:")) {
		t.Fatal("NSObject unexpectedly responds to setDisplaySyncEnabled:")
	}
	if !RespondsToSelector(obj, Sel("description")) {
		t.Fatal("NSObject should respond to description")
	}
	if DeviceIsLowPower(obj) {
		t.Error("DeviceIsLowPower(NSObject) = true, want false")
	}
	if DeviceIsHeadless(obj) {
		t.Error("DeviceIsHeadless(NSObject) = true, want false")
	}
	if DeviceIsRemovable(obj) {
		t.Error("DeviceIsRemovable(NSObject) = true, want false")
	}
	if DeviceSupportsDepth24Stencil8(obj) {
		t.Error("DeviceSupportsDepth24Stencil8(NSObject) = true, want false")
	}

	plainLayer := MsgSend(ID(GetClass("CALayer")), Sel("new"))
	if plainLayer == 0 {
		t.Fatal("CALayer new returned nil")
	}
	defer Release(plainLayer)
	// Must not throw NSInvalidArgumentException on an object lacking displaySyncEnabled.
	setDisplaySync(plainLayer, true)

	if got := classifyDeviceType("ios", false, false, false); got != gputypes.DeviceTypeIntegratedGPU {
		t.Errorf("classifyDeviceType(ios) = %v, want IntegratedGPU", got)
	}
	if got := classifyDeviceType("darwin", false, false, true); got != gputypes.DeviceTypeIntegratedGPU {
		t.Errorf("classifyDeviceType(darwin, lowPower=true) = %v, want IntegratedGPU", got)
	}
	if got := classifyDeviceType("darwin", false, true, false); got != gputypes.DeviceTypeDiscreteGPU {
		t.Errorf("classifyDeviceType(darwin, removable=true) = %v, want DiscreteGPU", got)
	}
}
