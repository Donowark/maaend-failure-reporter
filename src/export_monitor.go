package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	exportLimit = 30 * time.Minute
	startLimit  = 2 * time.Minute
	idleLimit   = 5 * time.Minute
)

type nativeEvent struct {
	stage string
	err   error
	watch *exportWatch
}
type nativeSession struct {
	wantExport bool
	events     chan nativeEvent
}

func (s *nativeSession) send(stage string, err error) {
	s.events <- nativeEvent{stage: stage, err: err}
}

// COM stays on its original locked thread. File polling and all deadlines
// remain independent even if a UIA call never returns.
func nativeCommand(port int) func(bool) (string, error) {
	pid, ownerErr := nativeOwner(port)
	return func(wantExport bool) (string, error) {
		if ownerErr != nil {
			return "", ownerErr
		}
		s := &nativeSession{wantExport: wantExport, events: make(chan nativeEvent, 16)}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() { s.send("done", runNative(ctx, pid, port, s)) }()
		return supervise(ctx, s, time.Second)
	}
}

type exportMonitor struct {
	started, last, confirmed, uiSuccess time.Time
	watch                               *exportWatch
	busy, done                          bool
	drawErr, uiErr, scanErr             error
	progress                            exportProgress
	notes                               []string
	lastLog                             time.Time
}

func (m *exportMonitor) log(t time.Time, format string, args ...any) {
	m.notes = append(m.notes, t.Format("15:04:05")+" "+fmt.Sprintf(format, args...))
}
func (m *exportMonitor) event(now time.Time, e nativeEvent) {
	switch e.stage {
	case "settings":
		m.log(now, "已调用「设置」")
	case "debug":
		m.log(now, "已调用「调试」")
	case "draw":
		m.drawErr = e.err
		if e.err != nil {
			m.log(now, "保存调试图像未确认开启：%v", e.err)
		} else {
			m.log(now, "保存调试图像开关已确认开启")
		}
	case "click":
		m.started = now
		m.last = now
		m.watch = e.watch
		if e.err != nil {
			m.log(now, "无法监测目录，仅检查弹窗：%v", e.err)
		} else {
			m.log(now, "监测目录 %s", e.watch.root)
		}
		m.log(now, "请求点击「导出日志」一次")
	case "invoked":
		m.log(now, "按钮调用已返回，等待弹窗或文件")
	case "busy":
		m.busy = true
		m.last = now
		m.log(now, "检测到「正在导出日志」")
	case "success":
		m.uiSuccess = now
		m.log(now, "检测到「日志已导出」")
	case "done":
		m.done = true
		m.uiErr = e.err
		if e.err != nil {
			m.log(now, "界面操作：%v", e.err)
		}
	}
}

func (m *exportMonitor) poll(now time.Time) {
	if m.watch == nil || !m.confirmed.IsZero() {
		return
	}
	p, err := m.watch.scan()
	if err != nil {
		if m.scanErr == nil {
			m.log(now, "目录检查：%v", err)
		}
		m.scanErr = err
		return
	}
	m.scanErr = nil
	if p.path == "" {
		return
	}
	if p.final {
		m.confirmed = now
		m.log(now, "正式目录已生成，已读取 %d 个 ZIP 分卷的文件列表，共 %d 字节：%s", p.parts, p.bytes, p.path)
	} else if p.path != m.progress.path || p.parts > m.progress.parts || p.bytes > m.progress.bytes {
		m.last = now
		if m.progress.path == "" || now.Sub(m.lastLog) >= 30*time.Second {
			m.log(now, "正在写入 %s，%d 卷，%d 字节", p.path, p.parts, p.bytes)
			m.lastLog = now
		}
	}
	m.progress = p
}

// A persistent spinner is not progress. Only a new stage or growing files
// renew the stall window. The hard cap always wins over more growth.
func (m *exportMonitor) decision(now time.Time) (bool, error) {
	if !m.confirmed.IsZero() {
		return m.done || now.Sub(m.confirmed) >= 3*time.Second, nil
	}
	if m.done && m.uiErr != nil {
		return true, m.uiErr
	}
	if m.started.IsZero() {
		return false, nil
	}
	if !m.uiSuccess.IsZero() && (m.done || now.Sub(m.uiSuccess) >= 3*time.Second) {
		if m.watch == nil {
			return true, nil
		}
		if now.Sub(m.uiSuccess) >= 10*time.Second && m.progress.path == "" {
			return true, errors.New("界面提示成功，但未核实本轮正式 ZIP，请检查导出目录")
		}
	}
	if now.Sub(m.started) >= exportLimit {
		return true, errors.New("已达 30 分钟导出等待上限")
	}
	if !m.busy && m.progress.path == "" && m.uiSuccess.IsZero() {
		if now.Sub(m.started) >= startLimit {
			return true, errors.New("2 分钟内未观察到导出弹窗或新增分卷，无法确认按钮生效")
		}
	} else if now.Sub(m.last) >= idleLimit {
		return true, errors.New("5 分钟未检测到新的分卷写入进度，可能仍在收集或压缩文件")
	}
	return false, nil
}

func supervise(ctx context.Context, s *nativeSession, interval time.Duration) (string, error) {
	var m exportMonitor
	begin := time.Now()
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return strings.Join(m.notes, "\n"), ctx.Err()
		case e := <-s.events:
			m.event(time.Now(), e)
		case <-tick.C:
		}
		now := time.Now()
		m.poll(now)
		finished, err := m.decision(now)
		if m.started.IsZero() && !m.done && now.Sub(begin) >= 30*time.Second {
			finished, err = true, errors.New("准备界面操作超过 30 秒，未确认导出请求")
		}
		if !s.wantExport && m.done {
			finished = true
		}
		if !finished {
			continue
		}
		if !s.wantExport {
			if !m.done && err != nil {
				m.log(now, "%v", err)
			}
			return strings.Join(m.notes, "\n"), errors.Join(m.drawErr, err)
		}
		switch {
		case err != nil:
			if m.scanErr != nil {
				m.log(now, "最后一次目录检查：%v", m.scanErr)
			}
			if m.progress.path != "" {
				m.log(now, "最后进度 %d 卷，%d 字节", m.progress.parts, m.progress.bytes)
			}
			m.log(now, "原生日志未确认导出：%v。未重复点击。", err)
		case !m.confirmed.IsZero():
			m.log(now, "已确认本轮原生日志分卷，导出耗时 %s", now.Sub(m.started).Round(time.Second))
		default:
			m.log(now, "仅收到界面成功提示，未独立校验文件")
		}
		return strings.Join(m.notes, "\n"), errors.Join(m.drawErr, err)
	}
}
