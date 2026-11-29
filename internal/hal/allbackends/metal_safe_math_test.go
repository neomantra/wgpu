// Copyright 2026 The GoGPU Authors
// SPDX-License-Identifier: MIT

//go:build darwin && !rust

package allbackends_test

import (
	"math"
	"testing"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

func TestMetalSafeMathDivision(t *testing.T) {
	backend := overrideBackend{name: backendMetal, backends: gputypes.BackendsMetal, backend: gputypes.BackendMetal}
	dev, _ := openBackendDevice(t, backend, gputypes.DownlevelFlagsComputeShaders, gputypes.PowerPreferenceLowPower)
	// On M5 Max, fast division of these runtime operands is one ULP off.
	const a, b float32 = 0.35291132, -0.07722756
	shader, err := dev.CreateShaderModule(&wgpu.ShaderModuleDescriptor{
		MetalSafeMath: true,
		WGSL: `@group(0) @binding(0) var<storage, read_write> values: array<f32, 3>;
        @compute @workgroup_size(1) fn main() { values[2] = values[0] / values[1]; }`,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(shader.Release)
	bgl := newBindGroupLayout(t, dev, gputypes.BindGroupLayoutEntry{
		Binding: 0, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeStorage},
	})
	pipeline := newLayoutPipeline(t, dev, shader, bgl)
	buf := newPublicBuffer(t, dev, 12, wgpu.BufferUsageStorage|wgpu.BufferUsageCopySrc|wgpu.BufferUsageCopyDst)
	writeWords(t, dev, buf, math.Float32bits(a), math.Float32bits(b), 0)
	bg := newBindGroup(t, dev, bgl, wgpu.BindGroupEntry{Binding: 0, Buffer: buf, Size: 12})
	enc := newEncoder(t, dev)
	pass, err := enc.BeginComputePass(nil)
	if err != nil {
		t.Fatal(err)
	}
	pass.SetPipeline(pipeline)
	pass.SetBindGroup(0, bg, nil)
	pass.Dispatch(1, 1, 1)
	if err := pass.End(); err != nil {
		t.Fatal(err)
	}
	staging := newPublicBuffer(t, dev, 4, wgpu.BufferUsageMapRead|wgpu.BufferUsageCopyDst)
	enc.CopyBufferToBuffer(buf, 8, staging, 0, 4)
	submit(t, dev, enc)
	if got, want := readPublicBuffer(t, staging, 1)[0], math.Float32bits(a/b); got != want {
		t.Errorf("safe division returned bits %#08x, want %#08x", got, want)
	}
}
