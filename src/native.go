package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Only called after report has validated every status in the selected instance.
func exportIfFailed(st InstanceState, export func() error) (string, error) {
	if st.Run != nil {
		for _, status := range st.Run.Statuses {
			if status != "failed" {
				continue
			}
			if err := export(); err != nil {
				return "MaaEnd 原生日志未确认导出，请检查 debug_exports 或手动导出。原因：" + err.Error(), err
			}
			return "MaaEnd 已显示「日志已导出」。请查看 MaaEnd 数据目录下的 debug_exports（可能有多个 ZIP 分卷）。", nil
		}
	}
	return "未检测到失败任务，已跳过原生日志导出。", nil
}

func nativePID(table []byte, port int, name func(uint32) string) (uint32, error) {
	owners := loopbackListenerPIDs(table, port)
	if len(owners) != 1 || owners[0] == 0 {
		return 0, fmt.Errorf("无法确认端口 %d 的唯一监听进程", port)
	}
	pid := owners[0]
	switch strings.ToLower(strings.TrimSuffix(name(pid), "（进程快照）")) {
	case "mxu.exe", "mxu-tauri.exe", "maaend.exe":
		return pid, nil
	}
	return 0, errors.New("端口不属于已知的 MaaEnd/MXU 进程")
}

// The same process must own the port before reading statuses and when invoking UIA.
func nativeCommand(port int, prepare bool) func() error {
	pid, err := nativeOwner(port)
	return func() error {
		if err != nil {
			return err
		}
		deadline := 90 * time.Second
		if prepare {
			deadline = 15 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), deadline)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- runNative(ctx, pid, port, prepare) }()
		select {
		case e := <-done:
			return e
		case <-ctx.Done():
			return fmt.Errorf("界面操作超过 %s，未重复点击", deadline)
		}
	}
}

type exportPanel interface {
	hasText(string) bool
	press(string) error
	dismissSuccess()
}

func exportFromPanel(ctx context.Context, p exportPanel, interval time.Duration) error {
	for _, text := range []string{"正在导出日志...", "日志已导出", "导出日志失败"} {
		if p.hasText(text) {
			return errors.New("已有导出弹窗，请先关闭")
		}
	}
	if err := p.press("导出日志"); err != nil {
		return err
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if p.hasText("日志已导出") {
				// Only dismiss the success modal, never an unrelated or ambiguous button.
				p.dismissSuccess()
				return nil
			}
			if p.hasText("导出日志失败") {
				return errors.New("MaaEnd 提示导出日志失败，请查看弹窗")
			}
		}
	}
}

// Sample the white knob and surrounding track on the stock light theme.
// Ambiguous colors (including transition frames) must never trigger a toggle.
func switchState(left, right, track uint32) (on, known bool) {
	light := func(c uint32) bool { return c <= 0xffffff && c&255 >= 247 && (c>>8)&255 >= 247 && c>>16 >= 247 }
	if track > 0xffffff || left > 0xffffff || right > 0xffffff || light(track) {
		return false, false
	}
	if light(right) && left == track {
		return true, true
	}
	r, g, b := int(track&255), int((track>>8)&255), int(track>>16)
	if light(left) && right == track && r >= 160 && r <= 235 && g >= r-5 && g <= r+15 && b >= g-5 && b <= g+25 {
		return false, true
	}
	return false, false
}

type rect struct{ left, top, right, bottom int32 }

func modalClose(m, a, b rect) bool {
	h := a.bottom - a.top
	return h >= 12 && m.bottom > m.top && m.right > m.left && a.right > a.left &&
		a.top > m.bottom && a.top-m.bottom < 10*h && a.left >= m.left &&
		b.left >= a.right && b.left-a.right < h && b.right > b.left && b.top >= a.top-h/4 && b.top <= a.top+h/4 &&
		b.bottom >= a.bottom-h/4 && b.bottom <= a.bottom+h/4
}
