package main

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

// VARIANT on Windows x64. Use ignoreDefaultValue=TRUE so a provider missing
// TogglePattern never supplies a false "off" for an unsupported property.
type uiaVariant struct {
	vt       uint16
	reserved [3]uint16
	data     [2]uintptr
}

func (el *comObject) drawState() (bool, bool) {
	var v uiaVariant
	get := func(id uintptr) bool {
		hr, _, _ := syscall.SyscallN(el.vt[11], uintptr(unsafe.Pointer(el)), id, 1, uintptr(unsafe.Pointer(&v)))
		return int32(hr) >= 0
	}
	clear := func() { oleaut.NewProc("VariantClear").Call(uintptr(unsafe.Pointer(&v))) }
	if get(30086) && v.vt == 3 { // UIA_ToggleToggleStatePropertyId, VT_I4
		n := *(*int32)(unsafe.Pointer(&v.data))
		clear()
		return drawProperty(n, "")
	}
	clear()
	defer clear()
	if get(30012) && v.vt == 8 && v.data[0] != 0 { // UIA_ClassNamePropertyId, VT_BSTR
		length, _, _ := oleaut.NewProc("SysStringLen").Call(v.data[0])
		if length > 0 && length <= 4096 {
			return drawProperty(-1, syscall.UTF16ToString(unsafe.Slice(*(**uint16)(unsafe.Pointer(&v.data[0])), int(length))))
		}
	}
	return false, false
}

func (p *panel) ownsPoint(x, y int32) bool {
	xy := uintptr(uint32(x)) | uintptr(uint32(y))<<32
	child, _, _ := user32.NewProc("WindowFromPoint").Call(xy)
	root, _, _ := user32.NewProc("GetAncestor").Call(child, 2)
	return root == p.hwnd
}

// Take one small, coherent in-memory sample. Reading individual desktop
// pixels across multiple compositor frames can mix two states during a scroll.
func (p *panel) captureSwitch(r rect) (switchPatch, error) {
	w, h := int(r.right-r.left), int(r.bottom-r.top)
	if h < 15 || h > 120 || w < h || w > 3*h {
		return switchPatch{}, errors.New("开关位置不可用")
	}
	x0, y0 := r.left-int32(h/4), r.top-int32(h/2)
	width, height := w+2*(h/4), h+2*(h/2)
	for _, x := range []int32{x0, (r.left + r.right) / 2, x0 + int32(width) - 1} {
		for _, y := range []int32{y0, (r.top + r.bottom) / 2, y0 + int32(height) - 1} {
			if !p.ownsPoint(x, y) {
				return switchPatch{}, fmt.Errorf("开关 %v 被遮挡，请保持窗口可见", r)
			}
		}
	}
	fail := errors.New("无法读取开关局部图像")
	gdi := syscall.NewLazyDLL("gdi32.dll")
	screen, _, _ := user32.NewProc("GetDC").Call(0)
	if screen == 0 {
		return switchPatch{}, fail
	}
	defer user32.NewProc("ReleaseDC").Call(0, screen)
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(screen)
	if mem == 0 {
		return switchPatch{}, fail
	}
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(screen, uintptr(width), uintptr(height))
	if bmp == 0 {
		return switchPatch{}, fail
	}
	defer gdi.NewProc("DeleteObject").Call(bmp)
	selectObject := gdi.NewProc("SelectObject")
	old, _, _ := selectObject.Call(mem, bmp)
	if old == 0 || old == ^uintptr(0) {
		return switchPatch{}, fail
	}
	ok, _, _ := gdi.NewProc("BitBlt").Call(mem, 0, 0, uintptr(width), uintptr(height), screen, uintptr(x0), uintptr(y0), 0x40cc0020)
	selectObject.Call(mem, old)
	if ok == 0 {
		return switchPatch{}, fail
	}
	// BITMAPINFOHEADER: top-down, 1 plane, 32-bit BI_RGB.
	header := [11]int32{40, int32(width), -int32(height), 1 | 32<<16}
	pixels := make([]uint32, width*height)
	rows, _, _ := gdi.NewProc("GetDIBits").Call(mem, bmp, 0, uintptr(height), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&header)), 0)
	if int(rows) != height {
		return switchPatch{}, fail
	}
	return switchPatch{pixels, width, height}, nil
}

func (p *panel) readDraw(el *comObject, r rect) (drawSample, error) {
	if on, ok := el.drawState(); ok {
		return drawSample{r, on}, nil
	}
	patch, err := p.captureSwitch(r)
	if err != nil {
		return drawSample{}, err
	}
	on, ok := patch.classify(int(r.right-r.left), int(r.bottom-r.top))
	if !ok {
		return drawSample{}, fmt.Errorf("开关 %v 未提供状态且无法唯一确认圆形滑块位置，请检查遮挡、缩放或滚动", r)
	}
	return drawSample{r, on}, nil
}
