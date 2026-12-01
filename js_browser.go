//go:build js && wasm

package wgpu

import "syscall/js"

// The methods in this file exist only in a browser build. They hand out the
// JavaScript objects behind wgpu's own: what a page's WebGPU code would hold.
// They are the browser's counterpart of Device.HAL on the native backends,
// for what wgpu has no method for: GPUDevice.importExternalTexture, a
// WebXR layer's textures, a library of the page's that draws with WebGPU.
//
// Every object is borrowed. wgpu created it and destroys it when the wgpu
// object is released; do not call destroy on one, and do not keep one past
// that release. What is done through it bypasses nothing in a browser — the
// browser validates every call whoever makes it — but wgpu does not see it:
// a texture written this way has no state wgpu tracks, which in a browser is
// nothing wgpu relies on.
//
// A nil pointer, a zero value and a released object have no JavaScript
// object: JSValue returns undefined.

// JSValue returns the GPUDevice behind d, or undefined.
func (d *Device) JSValue() js.Value {
	if d == nil || d.impl == nil || d.impl.IsReleased() || d.impl.Browser() == nil {
		return js.Undefined()
	}
	return d.impl.Browser().Ref()
}

// JSValue returns the GPUQueue behind q, or undefined.
func (q *Queue) JSValue() js.Value {
	if q == nil || q.impl == nil {
		return js.Undefined()
	}
	return q.impl.Ref()
}

// JSValue returns the GPUTexture behind t, or undefined. A surface's current
// texture is the canvas context's own, valid until the frame is presented.
func (t *Texture) JSValue() js.Value {
	if t == nil || t.impl == nil || t.impl.IsReleased() || t.impl.Browser() == nil {
		return js.Undefined()
	}
	return t.impl.Browser().Ref()
}

// JSValue returns the GPUTextureView behind v, or undefined.
func (v *TextureView) JSValue() js.Value {
	if v == nil || v.impl == nil || v.impl.IsReleased() || v.impl.Browser() == nil {
		return js.Undefined()
	}
	return v.impl.Browser().Ref()
}

// JSValue returns the GPUBuffer behind b, or undefined.
func (b *Buffer) JSValue() js.Value {
	if b == nil || b.impl == nil || b.impl.IsReleased() || b.impl.Browser() == nil {
		return js.Undefined()
	}
	return b.impl.Browser().Ref()
}
