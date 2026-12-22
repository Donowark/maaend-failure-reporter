package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Call only after report has validated the selected instance. Never trigger
// native export for a healthy list, even if another instance has failures.
func checkAndExport(st InstanceState, run func(bool) (string, error)) (string, error) {
	failed := false
	if st.Run != nil {
		for _, status := range st.Run.Statuses {
			if status == "failed" {
				failed = true
				break
			}
		}
	}
	note, err := run(failed)
	if err != nil && note == "" {
		note = "原生界面操作失败：" + err.Error()
	}
	if !failed {
		note += "\n未检测到失败任务，已跳过原生日志导出。"
	}
	return note, err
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

type exportPanel interface {
	hasText(string) bool
	press(string) error
	dismissSuccess()
}

func exportFromPanel(ctx context.Context, p exportPanel, interval time.Duration, s *nativeSession, root string, pathErr error) error {
	for _, text := range []string{"正在导出日志...", "日志已导出", "导出日志失败"} {
		if p.hasText(text) {
			return errors.New("已有导出弹窗，请先关闭")
		}
	}
	var watch *exportWatch
	if pathErr == nil {
		watch, pathErr = watchExports(root)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.events <- nativeEvent{stage: "click", watch: watch, err: pathErr}
	if err := p.press("导出日志"); err != nil {
		return fmt.Errorf("导出按钮调用未确认：%w", err)
	}
	s.send("invoked", nil)
	busy := false
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if p.hasText("日志已导出") {
				s.send("success", nil)
				// Only dismiss the success modal, never an unrelated or ambiguous button.
				p.dismissSuccess()
				return nil
			}
			if !busy && p.hasText("正在导出日志...") {
				busy = true
				s.send("busy", nil)
			}
			if p.hasText("导出日志失败") {
				return errors.New("MaaEnd 提示导出日志失败，请查看弹窗")
			}
		}
	}
}

type rect struct{ left, top, right, bottom int32 }

func modalClose(m, a, b rect) bool {
	h := a.bottom - a.top
	return h >= 12 && m.bottom > m.top && m.right > m.left && a.right > a.left &&
		a.top > m.bottom && a.top-m.bottom < 10*h && a.left >= m.left &&
		b.left >= a.right && b.left-a.right < h && b.right > b.left && b.top >= a.top-h/4 && b.top <= a.top+h/4 &&
		b.bottom >= a.bottom-h/4 && b.bottom <= a.bottom+h/4
}

type drawSample struct {
	box rect
	on  bool
}

func drawCandidate(label, button rect) bool {
	w, h := button.right-button.left, button.bottom-button.top
	mid := (button.top + button.bottom) / 2
	return label.bottom > label.top && label.right > label.left &&
		h >= 15 && h <= 120 && 10*w >= 16*h && 10*w <= 21*h &&
		button.left > label.right && mid >= label.top-h/4 && mid <= label.bottom+h
}

// Require a settled row and a consistent state. After a single Invoke, only
// observe. A slow transition must never cause a second click that turns it off.
func ensureDraw(ctx context.Context, interval time.Duration, read func() (drawSample, error), enable func(rect) error) error {
	var prev drawSample
	var last string
	stable, attempts := 0, 0
	clicked := false
	for {
		if ctx.Err() != nil {
			return fmt.Errorf("开关检查超时（采样 %d 次，已发出开启操作 %t），最后观察：%s", attempts, clicked, last)
		}
		attempts++
		sample, err := read()
		if err != nil {
			stable = 0
			last = err.Error()
		} else {
			if prev == sample {
				stable++
			} else {
				stable = 1
			}
			prev = sample
			last = fmt.Sprintf("位置 %v，开启 %t，连续稳定 %d 次", sample.box, sample.on, stable)
			if stable >= 3 && ctx.Err() == nil {
				if sample.on {
					return nil
				}
				if !clicked {
					if err := enable(sample.box); err != nil {
						return fmt.Errorf("开关操作未确认，未重复点击：%w", err)
					}
					clicked = true
					stable = 0
				}
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(interval):
		}
	}
}
