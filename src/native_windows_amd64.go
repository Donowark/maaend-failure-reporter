package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var user32 = syscall.NewLazyDLL("user32.dll")
var oleaut = syscall.NewLazyDLL("oleaut32.dll")

func nativeOwner(port int) (uint32, error) {
	table, err := ipv4Listeners(context.Background())
	if err != nil {
		return 0, err
	}
	return nativePID(table, port, processName)
}

func windowPID(hwnd uintptr) uint32 {
	var id uint32
	user32.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&id)))
	return id
}

func mainWindow(pid uint32) (uintptr, error) {
	var hwnd, found uintptr
	next := user32.NewProc("FindWindowExW")
	for n := 0; n < 4096; n++ {
		hwnd, _, _ = next.Call(0, hwnd, 0, 0)
		if hwnd == 0 {
			break
		}
		if windowPID(hwnd) != pid {
			continue
		}
		visible, _, _ := user32.NewProc("IsWindowVisible").Call(hwnd)
		if visible == 0 {
			continue
		}
		var title [512]uint16
		user32.NewProc("GetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
		name := strings.ToLower(syscall.UTF16ToString(title[:]))
		if !strings.Contains(name, "maaend") && !strings.Contains(name, "mxu") {
			continue
		}
		if found != 0 {
			return 0, errors.New("找到多个 MaaEnd 主窗口")
		}
		found = hwnd
	}
	if found == 0 {
		return 0, errors.New("未找到可见的 MaaEnd 主窗口，请从托盘恢复窗口")
	}
	return found, nil
}

// Windows SDK UIAutomationClient.h. COM slots include IUnknown (0..2).
// The x64 ABI passes a VARIANT by reference. Keep native allocations on this thread.
type comObject struct{ vt *[44]uintptr }

func (o *comObject) release() { syscall.SyscallN(o.vt[2], uintptr(unsafe.Pointer(o))) }

func (o *comObject) bounds() (r rect) {
	syscall.SyscallN(o.vt[43], uintptr(unsafe.Pointer(o)), uintptr(unsafe.Pointer(&r)))
	return r
}

type panel struct {
	ctx       context.Context
	pid       uint32
	port      int
	hwnd      uintptr
	uia, root *comObject
}

func runNative(ctx context.Context, pid uint32, port int, s *nativeSession) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hwnd, err := mainWindow(pid)
	if err != nil {
		return err
	}
	ole := syscall.NewLazyDLL("ole32.dll")
	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 0)
	if int32(hr) < 0 {
		return fmt.Errorf("COM 初始化失败 0x%x", hr)
	}
	defer ole.NewProc("CoUninitialize").Call()
	cls := guid{0xff48dba4, 0x60ef, 0x4201, [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e}}
	iid := guid{0x30cbe57d, 0xd9d0, 0x452a, [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee}}
	p := panel{ctx: ctx, pid: pid, port: port, hwnd: hwnd}
	hr, _, _ = ole.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&cls)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&p.uia)))
	if int32(hr) < 0 || p.uia == nil {
		return fmt.Errorf("UI Automation 初始化失败 0x%x", hr)
	}
	defer p.uia.release()
	hr, _, _ = syscall.SyscallN(p.uia.vt[6], uintptr(unsafe.Pointer(p.uia)), hwnd, uintptr(unsafe.Pointer(&p.root)))
	if int32(hr) < 0 || p.root == nil {
		return fmt.Errorf("无法访问 MaaEnd 窗口 0x%x", hr)
	}
	defer p.root.release()
	return p.debugSession(s)
}

const (
	buttonControl = 50000
	textControl   = 50020
)

var errControlMissing = errors.New("找不到控件")

// Find by exact accessible name. An empty name requests all controls of a type.
// On success the caller owns one reference. Never pick the first ambiguous match.
func (p *panel) find(name string, kind int32, accept func(*comObject) bool) (*comObject, error) {
	if err := p.ctx.Err(); err != nil {
		return nil, err
	}
	property := uintptr(30003)             // UIA_ControlTypePropertyId
	value := &[4]uintptr{3, uintptr(kind)} // VT_I4
	if name != "" {
		property = 30005 // UIA_NamePropertyId
		str, err := syscall.UTF16PtrFromString(name)
		if err != nil {
			return nil, err
		}
		bstr, _, _ := oleaut.NewProc("SysAllocString").Call(uintptr(unsafe.Pointer(str)))
		if bstr == 0 {
			return nil, errors.New("无法分配 UIA 名称")
		}
		defer oleaut.NewProc("SysFreeString").Call(bstr)
		value[0], value[1] = 8, bstr // VT_BSTR
	}
	var cond, items, result *comObject
	hr, _, _ := syscall.SyscallN(p.uia.vt[23], uintptr(unsafe.Pointer(p.uia)), property, uintptr(unsafe.Pointer(value)), uintptr(unsafe.Pointer(&cond)))
	if int32(hr) < 0 || cond == nil {
		return nil, fmt.Errorf("UIA 条件创建失败 0x%x", hr)
	}
	defer cond.release()
	hr, _, _ = syscall.SyscallN(p.root.vt[6], uintptr(unsafe.Pointer(p.root)), 4, uintptr(unsafe.Pointer(cond)), uintptr(unsafe.Pointer(&items))) // TreeScope_Descendants
	if int32(hr) < 0 || items == nil {
		return nil, fmt.Errorf("UIA 查询失败 0x%x", hr)
	}
	defer items.release()
	var count int32
	hr, _, _ = syscall.SyscallN(items.vt[3], uintptr(unsafe.Pointer(items)), uintptr(unsafe.Pointer(&count)))
	if int32(hr) < 0 || count > 2048 {
		return nil, errors.New("无法可靠读取界面控件数量")
	}
	for i := int32(0); i < count; i++ {
		var item *comObject
		hr, _, _ = syscall.SyscallN(items.vt[4], uintptr(unsafe.Pointer(items)), uintptr(i), uintptr(unsafe.Pointer(&item)))
		if int32(hr) < 0 || item == nil {
			if result != nil {
				result.release()
			}
			return nil, errors.New("查询过程中界面发生变化")
		}
		var typ int32
		syscall.SyscallN(item.vt[21], uintptr(unsafe.Pointer(item)), uintptr(unsafe.Pointer(&typ)))
		if typ != kind || (accept != nil && !accept(item)) {
			item.release()
			continue
		}
		if result != nil {
			item.release()
			result.release()
			return nil, fmt.Errorf("存在多个匹配控件「%s」", name)
		}
		result = item
	}
	if result == nil {
		return nil, fmt.Errorf("%w「%s」，请检查简体中文桌面端窗口是否可见", errControlMissing, name)
	}
	return result, nil
}

func (p *panel) hasText(name string) bool {
	el, err := p.find(name, textControl, nil)
	if err != nil {
		return false
	}
	el.release()
	return true
}

func (p *panel) press(name string) error {
	if name == "导出日志" {
		ctx, cancel := context.WithTimeout(p.ctx, 4*time.Second)
		defer cancel()
		return waitNav(ctx, 200*time.Millisecond, func() (func() error, error) {
			b, err := p.find(name, buttonControl, nil)
			if err != nil {
				return nil, err
			}
			return func() error {
				defer b.release()
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return p.invoke(b)
			}, nil
		})
	}
	el, err := p.find(name, buttonControl, nil)
	if err != nil {
		return err
	}
	defer el.release()
	return p.invoke(el)
}

// The title bar also has a "关闭" button. Only dismiss a success dialog when
// its two footer controls are side by side below the success message.
func (p *panel) dismissSuccess() {
	message, err := p.find("日志已导出", textControl, nil)
	if err != nil {
		return
	}
	defer message.release()
	open, err := p.find("打开", buttonControl, nil)
	if err != nil {
		return
	}
	defer open.release()
	m, a := message.bounds(), open.bounds()
	closeButton, err := p.find("关闭", buttonControl, func(b *comObject) bool {
		return modalClose(m, a, b.bounds())
	})
	if err != nil {
		return
	}
	defer closeButton.release()
	_ = p.invoke(closeButton)
}

func (p *panel) invoke(el *comObject) error {
	var enabled int32
	syscall.SyscallN(el.vt[28], uintptr(unsafe.Pointer(el)), uintptr(unsafe.Pointer(&enabled)))
	if enabled == 0 {
		return errors.New("目标控件不可用")
	}
	var invoke *comObject
	iid := guid{0xfb377fbe, 0x8ea6, 0x46d5, [8]byte{0x9c, 0x73, 0x64, 0x99, 0x64, 0x2d, 0x30, 0x59}}
	hr, _, _ := syscall.SyscallN(el.vt[14], uintptr(unsafe.Pointer(el)), 10000, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&invoke)))
	if int32(hr) < 0 || invoke == nil {
		return fmt.Errorf("按钮不支持 UIA Invoke 0x%x", hr)
	}
	defer invoke.release()
	current, err := nativeOwner(p.port)
	if err != nil || current != p.pid || windowPID(p.hwnd) != p.pid {
		return errors.New("监听进程或窗口已变化，中止操作")
	}
	if err := p.ctx.Err(); err != nil {
		return err
	}
	hr, _, _ = syscall.SyscallN(invoke.vt[3], uintptr(unsafe.Pointer(invoke)))
	if int32(hr) < 0 {
		return fmt.Errorf("UIA Invoke 失败 0x%x", hr)
	}
	return nil
}

// MXU 2.14.0-beta.1 uses a plain button without aria-checked. Identify the
// switch by its label, geometry and visible track. Never click screen coordinates.
func (p *panel) drawControl() (*comObject, error) {
	label, err := p.find("保存调试图像", textControl, nil)
	if err != nil {
		return nil, err
	}
	defer label.release()
	box := label.bounds()
	if box.bottom <= box.top {
		return nil, errors.New("无法定位保存调试图像标签")
	}
	var nearby []rect
	button, err := p.find("", buttonControl, func(el *comObject) bool {
		r := el.bounds()
		if len(nearby) < 6 && r.bottom > box.top-30 && r.top < box.bottom+60 && r.left > box.right {
			nearby = append(nearby, r)
		}
		return drawCandidate(box, r)
	})
	if err != nil {
		return nil, fmt.Errorf("无法唯一定位保存调试图像开关，标签 %v，右侧候选 %v（%w）", box, nearby, err)
	}
	return button, nil
}

func (p *panel) sampleDraw() (drawSample, error) {
	el, err := p.drawControl()
	if err != nil {
		return drawSample{}, err
	}
	defer el.release()
	return p.readDraw(el, el.bounds())
}

func (p *panel) enableDraw(expected rect) error {
	el, err := p.drawControl()
	if err != nil {
		return err
	}
	defer el.release()
	r := el.bounds()
	if r != expected {
		return errors.New("点击前开关位置发生变化")
	}
	state, err := p.readDraw(el, r)
	if err != nil || state.on {
		return err
	}
	return p.invoke(el)
}

// Match the sidebar by accessible name and the current window, not a
// screenshot coordinate. The debug section heading is not a navigation button.
func (p *panel) navigate(name string) error {
	ctx, cancel := context.WithTimeout(p.ctx, 4*time.Second)
	defer cancel()
	return waitNav(ctx, 200*time.Millisecond, func() (func() error, error) {
		win := p.root.bounds()
		el, err := p.find(name, buttonControl, func(b *comObject) bool {
			return navCandidate(name, win, b.bounds())
		})
		if errors.Is(err, errControlMissing) {
			// Some WebView2 builds expose the caption as a separate text node.
			label, e := p.find(name, textControl, func(t *comObject) bool {
				return navCandidate(name, win, t.bounds())
			})
			if e == nil {
				box := label.bounds()
				label.release()
				el, err = p.find("", buttonControl, func(b *comObject) bool {
					r := b.bounds()
					return navCandidate(name, win, r) && enclosesCaption(r, box)
				})
				if err != nil {
					err = fmt.Errorf("无法唯一确定「%s」文字所属按钮：%w", name, err)
				}
			}
		}
		if err != nil {
			return nil, err
		}
		return func() error {
			defer el.release()
			if err := ctx.Err(); err != nil {
				return err
			}
			return p.invoke(el)
		}, nil
	})
}

func (p *panel) debugSession(s *nativeSession) error {
	// Stay on the debug page until the native export ends. The main panel
	// may have its log toolbar hidden, or may be showing run history.
	opened := false
	drawErr := p.prepareDraw(&opened, s)
	s.send("draw", drawErr)
	if s.wantExport {
		image, pathErr := processImagePath(p.pid)
		root := filepath.Join(filepath.Dir(image), "debug_exports")
		// A failed switch check must not suppress an export of existing logs.
		if err := exportFromPanel(p.ctx, p, 550*time.Millisecond, s, root, pathErr); err != nil {
			return err
		}
	}
	if opened {
		_ = p.press("返回工作区")
	}
	return nil
}

func (p *panel) prepareDraw(opened *bool, s *nativeSession) error {
	dpi := user32.NewProc("SetThreadDpiAwarenessContext")
	if dpi.Find() != nil {
		return errors.New("无法核对 Windows 缩放比例")
	}
	old, _, _ := dpi.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2
	if old == 0 {
		return errors.New("无法启用物理像素定位")
	}
	defer dpi.Call(old)
	if !p.hasText("保存调试图像") {
		if err := p.navigate("设置"); err != nil {
			return fmt.Errorf("打开设置：%w", err)
		}
		*opened = true
		s.send("settings", nil)
	}
	if err := p.navigate("调试"); err != nil {
		return fmt.Errorf("定位调试区域：%w", err)
	}
	s.send("debug", nil)
	select {
	case <-p.ctx.Done():
		return p.ctx.Err()
	case <-time.After(1100 * time.Millisecond):
	}
	sampling, cancel := context.WithTimeout(p.ctx, 10*time.Second)
	defer cancel()
	return ensureDraw(sampling, 250*time.Millisecond, p.sampleDraw, p.enableDraw)
}
