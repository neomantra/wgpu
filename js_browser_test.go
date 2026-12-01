//go:build js && wasm

package wgpu

import (
	"errors"
	"syscall/js"
	"testing"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu/internal/browser"
	"github.com/gogpu/wgpu/internal/queue"
	"github.com/gogpu/wgpu/internal/resource"
)

// fakeQueue is a stand-in GPUQueue: it records the arguments of each
// copyExternalImageToTexture call in calls, and throws when source.fail is
// set, as a browser does for a source it cannot read.
func fakeQueue(t *testing.T) (q *Queue, calls js.Value) {
	t.Helper()
	calls = js.Global().Get("Array").New()
	obj := js.Global().Get("Function").New("calls", `return {
		submit() {}, writeBuffer() {}, writeTexture() {},
		copyExternalImageToTexture(source, destination, size) {
			if (source.source.fail) throw new DOMException("the image is not loaded", "InvalidStateError");
			calls.push({ source, destination, size });
		},
	};`).Invoke(calls)
	return &Queue{impl: queue.New(browser.NewQueue(obj))}, calls
}

// fakeTexture is a wgpu texture over a stand-in GPUTexture.
func fakeTexture() (*Texture, js.Value) {
	obj := js.Global().Get("Function").New(`return { label: "a GPUTexture", width: 640, height: 480, format: "rgba8unorm", destroy() {} };`).Invoke()
	return &Texture{impl: resource.NewTexture(browser.NewTexture(obj), gputypes.TextureFormatRGBA8Unorm)}, obj
}

// TestJSValueOfLiveObjects checks that an object's JSValue is the very
// JavaScript object behind it: what a page's own WebGPU code would hold.
func TestJSValueOfLiveObjects(t *testing.T) {
	q, _ := fakeQueue(t)
	if got := q.JSValue(); got.Type() != js.TypeObject || got.Get("copyExternalImageToTexture").Type() != js.TypeFunction {
		t.Errorf("Queue.JSValue() is not the GPUQueue: %v", got)
	}
	tex, obj := fakeTexture()
	if got := tex.JSValue(); !got.Equal(obj) {
		t.Errorf("Texture.JSValue() = %v, want the GPUTexture", got)
	}
}

// TestJSValueOfAbsentObjects checks the zero-value contract: a nil pointer, a
// zero wrapper and a released object have no JavaScript object, and say so
// with undefined instead of panicking.
func TestJSValueOfAbsentObjects(t *testing.T) {
	var (
		device  *Device
		q       *Queue
		texture *Texture
		view    *TextureView
		buffer  *Buffer
	)
	for name, v := range map[string]js.Value{
		"nil Device": device.JSValue(), "zero Device": (&Device{}).JSValue(),
		"nil Queue": q.JSValue(), "zero Queue": (&Queue{}).JSValue(),
		"nil Texture": texture.JSValue(), "zero Texture": (&Texture{}).JSValue(),
		"nil TextureView": view.JSValue(), "zero TextureView": (&TextureView{}).JSValue(),
		"nil Buffer": buffer.JSValue(), "zero Buffer": (&Buffer{}).JSValue(),
	} {
		if !v.IsUndefined() {
			t.Errorf("%s: JSValue() = %v, want undefined", name, v)
		}
	}
	tex, _ := fakeTexture()
	tex.Release()
	if v := tex.JSValue(); !v.IsUndefined() {
		t.Errorf("released Texture: JSValue() = %v, want undefined", v)
	}
}

// TestCopyExternalImageToTexture checks that the call reaches the browser's
// GPUQueue.copyExternalImageToTexture with the source, the destination and
// the size the caller gave, in the dictionaries the WebGPU specification
// names (GPUCopyExternalImageSourceInfo, GPUCopyExternalImageDestInfo,
// GPUExtent3DDict).
func TestCopyExternalImageToTexture(t *testing.T) {
	q, calls := fakeQueue(t)
	tex, texObj := fakeTexture()
	image := js.Global().Get("Object").New() // Stands in for a video, an ImageBitmap or a canvas.

	err := q.CopyExternalImageToTexture(
		&CopyExternalImageSourceInfo{Source: image, OriginX: 3, OriginY: 4, FlipY: true},
		&CopyExternalImageDestInfo{Texture: tex, MipLevel: 1, Origin: Origin3D{X: 5, Y: 6, Z: 7}, ColorSpace: "display-p3", PremultipliedAlpha: true},
		&Extent3D{Width: 640, Height: 480, DepthOrArrayLayers: 1},
	)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Length() != 1 {
		t.Fatalf("%d calls reached the queue, want 1", calls.Length())
	}
	call := calls.Index(0)
	src, dst, size := call.Get("source"), call.Get("destination"), call.Get("size")
	if !src.Get("source").Equal(image) || src.Get("origin").Get("x").Int() != 3 || src.Get("origin").Get("y").Int() != 4 || !src.Get("flipY").Bool() {
		t.Errorf("source = %v", js.Global().Get("JSON").Call("stringify", src))
	}
	if !dst.Get("texture").Equal(texObj) || dst.Get("mipLevel").Int() != 1 || dst.Get("origin").Get("z").Int() != 7 ||
		dst.Get("colorSpace").String() != "display-p3" || !dst.Get("premultipliedAlpha").Bool() {
		t.Errorf("destination = %v", js.Global().Get("JSON").Call("stringify", dst))
	}
	if size.Get("width").Int() != 640 || size.Get("height").Int() != 480 || size.Get("depthOrArrayLayers").Int() != 1 {
		t.Errorf("size = %v", js.Global().Get("JSON").Call("stringify", size))
	}

	// The defaults are the specification's: nothing the caller left zero is
	// spelled out, so the browser applies its own (no flip, sRGB, not
	// premultiplied).
	if err := q.CopyExternalImageToTexture(&CopyExternalImageSourceInfo{Source: image}, &CopyExternalImageDestInfo{Texture: tex}, &Extent3D{Width: 2, Height: 2, DepthOrArrayLayers: 1}); err != nil {
		t.Fatal(err)
	}
	call = calls.Index(1)
	for _, key := range []string{"origin", "flipY"} {
		if v := call.Get("source").Get(key); !v.IsUndefined() {
			t.Errorf("default source spells out %s = %v", key, v)
		}
	}
	for _, key := range []string{"mipLevel", "origin", "colorSpace", "premultipliedAlpha"} {
		if v := call.Get("destination").Get(key); !v.IsUndefined() {
			t.Errorf("default destination spells out %s = %v", key, v)
		}
	}
}

// TestCopyExternalImageToTextureErrors checks that what cannot be copied is
// an error, never a panic: a browser throws for a source it cannot read (an
// image not yet loaded, one from another origin), and that exception comes
// back as the error with its message.
func TestCopyExternalImageToTextureErrors(t *testing.T) {
	q, calls := fakeQueue(t)
	tex, _ := fakeTexture()
	image := js.Global().Get("Object").New()
	size := &Extent3D{Width: 2, Height: 2, DepthOrArrayLayers: 1}
	ok := &CopyExternalImageSourceInfo{Source: image}
	dst := &CopyExternalImageDestInfo{Texture: tex}

	var nilQueue *Queue
	if err := nilQueue.CopyExternalImageToTexture(ok, dst, size); !errors.Is(err, ErrReleased) {
		t.Errorf("nil queue: %v, want ErrReleased", err)
	}
	if err := (&Queue{}).CopyExternalImageToTexture(ok, dst, size); !errors.Is(err, ErrReleased) {
		t.Errorf("zero queue: %v, want ErrReleased", err)
	}
	for name, call := range map[string]func() error{
		"nil source":       func() error { return q.CopyExternalImageToTexture(nil, dst, size) },
		"undefined source": func() error { return q.CopyExternalImageToTexture(&CopyExternalImageSourceInfo{}, dst, size) },
		"nil destination":  func() error { return q.CopyExternalImageToTexture(ok, nil, size) },
		"nil texture":      func() error { return q.CopyExternalImageToTexture(ok, &CopyExternalImageDestInfo{}, size) },
		"nil size":         func() error { return q.CopyExternalImageToTexture(ok, dst, nil) },
	} {
		if err := call(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	released, _ := fakeTexture()
	released.Release()
	if err := q.CopyExternalImageToTexture(ok, &CopyExternalImageDestInfo{Texture: released}, size); !errors.Is(err, ErrReleased) {
		t.Errorf("released texture: %v, want ErrReleased", err)
	}
	if calls.Length() != 0 {
		t.Fatalf("%d calls reached the queue from refused copies", calls.Length())
	}

	failing := js.Global().Get("Object").New()
	failing.Set("fail", true)
	err := q.CopyExternalImageToTexture(&CopyExternalImageSourceInfo{Source: failing}, dst, size)
	if err == nil {
		t.Fatal("a source the browser throws for returned no error")
	}
	if got := err.Error(); !containsAll(got, "InvalidStateError", "the image is not loaded") {
		t.Errorf("the error %q does not carry the browser's exception", got)
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		found := false
		for i := 0; i+len(p) <= len(s); i++ {
			if s[i:i+len(p)] == p {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
