// Copyright 2026 The GoGPU Authors
// SPDX-License-Identifier: MIT

//go:build darwin && !rust

package allbackends_test

import (
	"testing"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

// Only the second entry point needs storage. The first pipeline has no
// storage layout and therefore no Metal buffer slot for runtime array sizes.
func TestMetalEntryPointWithoutStorage(t *testing.T) {
	backend := overrideBackend{name: backendMetal, backends: gputypes.BackendsMetal, backend: gputypes.BackendMetal}
	device, _ := openBackendDevice(t, backend, gputypes.DownlevelFlagsComputeShaders, gputypes.PowerPreferenceLowPower)
	module, err := device.CreateShaderModule(&wgpu.ShaderModuleDescriptor{WGSL: `
@group(0) @binding(0) var<storage, read_write> values: array<u32>;
@compute @workgroup_size(1) fn main() {}
@compute @workgroup_size(1) fn count() { values[0] = arrayLength(&values); }
`})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(module.Release)
	newLayoutPipeline(t, device, module)
}
