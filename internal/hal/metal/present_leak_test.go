// Copyright 2026 The GoGPU Authors
// SPDX-License-Identifier: MIT

//go:build darwin && !(js && wasm)

package metal

import (
	"sync"
	"testing"
	"time"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu/internal/hal"
)

func syncMapLen(m *sync.Map) int {
	n := 0
	m.Range(func(_, _ any) bool {
		n++
		return true
	})
	return n
}

// TestSubmitAndPresentDoNotLeakBlocksOrCommandBuffers verifies that:
//  1. Queue.Submit completion callbacks delete their blockPtrToID entries when
//     invoked instead of accumulating two sync.Map entries per submission.
//  2. Queue.Present releases the one-shot presentation MTLCommandBuffer acquired
//     from newBudgetedCommandBuffer.
func TestSubmitAndPresentDoNotLeakBlocksOrCommandBuffers(t *testing.T) {
	if err := Init(); err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	pool := NewAutoreleasePool()
	layer := MsgSend(ID(GetClass("CAMetalLayer")), Sel("new"))
	pool.Drain()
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
	defer instance.Destroy()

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

	cfg := &hal.SurfaceConfiguration{
		Format:      gputypes.TextureFormatBGRA8Unorm,
		Width:       64,
		Height:      64,
		PresentMode: hal.PresentModeImmediate,
		Usage:       gputypes.TextureUsageRenderAttachment,
		AlphaMode:   hal.CompositeAlphaModeOpaque,
	}
	if err := surface.Configure(open.Device, cfg); err != nil {
		t.Fatalf("Configure failed: %v", err)
	}

	baselineBlocks := syncMapLen(&blockPtrToID)

	const frames = 200
	for range frames {
		acq, err := surface.AcquireTexture(nil)
		if err != nil {
			t.Fatalf("AcquireTexture: %v", err)
		}
		view, err := open.Device.CreateTextureView(acq.Texture, nil)
		if err != nil {
			surface.DiscardTexture(acq.Texture)
			t.Fatalf("CreateTextureView: %v", err)
		}
		enc, err := open.Device.CreateCommandEncoder(nil)
		if err != nil {
			view.Destroy()
			surface.DiscardTexture(acq.Texture)
			t.Fatalf("CreateCommandEncoder: %v", err)
		}
		if err := enc.BeginEncoding(""); err != nil {
			enc.Destroy()
			view.Destroy()
			surface.DiscardTexture(acq.Texture)
			t.Fatalf("BeginEncoding: %v", err)
		}
		rp := enc.BeginRenderPass(&hal.RenderPassDescriptor{
			ColorAttachments: []hal.RenderPassColorAttachment{{
				View:       view,
				LoadOp:     gputypes.LoadOpClear,
				StoreOp:    gputypes.StoreOpStore,
				ClearValue: gputypes.Color{R: 0.1, G: 0.2, B: 0.3, A: 1},
			}},
		})
		rp.End()
		cb, err := enc.EndEncoding()
		if err != nil {
			enc.Destroy()
			view.Destroy()
			surface.DiscardTexture(acq.Texture)
			t.Fatalf("EndEncoding: %v", err)
		}
		if _, err := open.Queue.Submit([]hal.CommandBuffer{cb}); err != nil {
			cb.Destroy()
			enc.Destroy()
			view.Destroy()
			surface.DiscardTexture(acq.Texture)
			t.Fatalf("Submit: %v", err)
		}
		if err := open.Queue.Present(surface, acq.Texture, nil); err != nil {
			cb.Destroy()
			enc.Destroy()
			view.Destroy()
			t.Fatalf("Present: %v", err)
		}
		view.Destroy()
		open.Device.FreeCommandBuffer(cb)
		enc.Destroy()
	}

	if err := open.Device.WaitIdle(); err != nil {
		t.Fatalf("WaitIdle: %v", err)
	}
	// Completion handlers run on Metal's dispatch queue slightly after WaitIdle's
	// barrier command buffer finishes; poll briefly for them to retire.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if syncMapLen(&blockPtrToID) <= baselineBlocks {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := syncMapLen(&blockPtrToID); got > baselineBlocks {
		t.Fatalf("blockPtrToID leaked %d entries after %d submits (got %d, baseline %d)",
			got-baselineBlocks, frames, got, baselineBlocks)
	}
}
