package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNativeExportOnlyForSelectedFailures(t *testing.T) {
	for _, tc := range []struct {
		name      string
		statuses  map[string]string
		wantCalls int
		invalid   bool
	}{
		{"none", map[string]string{}, 0, false},
		{"healthy", map[string]string{"a": "succeeded", "b": "idle", "c": "pending", "d": "running"}, 0, false},
		{"one", map[string]string{"a": "failed", "b": "running"}, 1, false},
		{"two", map[string]string{"a": "failed", "b": "failed"}, 1, false},
		{"removed", map[string]string{"removed": "failed"}, 1, false},
		{"unknown", map[string]string{"a": "failed", "b": "uncertain"}, 0, true},
		{"missing", nil, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, i, st := fixture()
			st.Run.Statuses = tc.statuses
			s.States.Instances["other"] = InstanceState{Run: &RunState{Statuses: map[string]string{"x": "failed"}}}
			calls := 0
			txt, err := report(s, i, st, time.Now())
			if (err != nil) != tc.invalid {
				t.Fatal(err)
			}
			if err == nil {
				note, e := exportIfFailed(st, func() error { calls++; return errors.New("test UIA failure") })
				if (e != nil) != (tc.wantCalls > 0) || !strings.Contains(txt, "失败任务清单") || strings.Contains(note, "已显示") {
					t.Fatal(note, e)
				}
			}
			if calls != tc.wantCalls {
				t.Fatal(calls)
			}
		})
	}
}

type fakePanel struct {
	prior, result string
	pressErr      error
	count, closed int
}

func (p *fakePanel) hasText(s string) bool {
	if p.count == 0 {
		return s == p.prior
	}
	return s == p.result
}
func (p *fakePanel) press(s string) error {
	if s != "导出日志" {
		panic(s)
	}
	p.count++
	return p.pressErr
}
func (p *fakePanel) dismissSuccess() { p.closed++ }

func TestNativeRequiresFreshSuccess(t *testing.T) {
	for _, tc := range []struct {
		name            string
		p               fakePanel
		presses, closed int
	}{
		{"success", fakePanel{result: "日志已导出"}, 1, 1},
		{"stale", fakePanel{prior: "日志已导出"}, 0, 0},
		{"running", fakePanel{prior: "正在导出日志..."}, 0, 0},
		{"failure", fakePanel{result: "导出日志失败"}, 1, 0},
		{"missing", fakePanel{pressErr: errors.New("missing")}, 1, 0},
		{"timeout", fakePanel{}, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			err := exportFromPanel(ctx, &tc.p, time.Millisecond)
			if (err == nil) != (tc.closed == 1) || tc.p.count != tc.presses || tc.p.closed != tc.closed {
				t.Fatal(err, tc.p)
			}
		})
	}
}
func TestNativePortOwner(t *testing.T) {
	a, b := testListener{12701, 55}, testListener{12701, 56}
	for _, tc := range []struct {
		name  string
		table []byte
		want  uint32
	}{
		{"MaaEnd.exe", testTable(a), 55},
		{"mxu.exe（进程快照）", testTable(a), 55},
		{"unrelated.exe", testTable(a), 0},
		{"mxu.exe", testTable(a, b), 0},
		{"mxu.exe", testTable(), 0},
	} {
		pid, err := nativePID(tc.table, 12701, func(uint32) string { return tc.name })
		if pid != tc.want || (err == nil) != (tc.want != 0) {
			t.Fatal(tc.name, pid, err)
		}
	}
}
func TestDrawAndModalGuards(t *testing.T) {
	const off = 0xe1d8d1
	const on = 0x508900
	const white = 0xffffff
	for _, tc := range []struct {
		l, r, b       uint32
		active, known bool
	}{
		{on, white, on, true, true}, {white, off, off, false, true},
		{white, white, off, false, false}, {white, on, on, false, false},
		{0xffffffff, off, off, false, false}, {off, off, off, false, false},
	} {
		if active, known := switchState(tc.l, tc.r, tc.b); active != tc.active || known != tc.known {
			t.Fatal(tc)
		}
	}
	m, a := rect{300, 250, 400, 270}, rect{460, 350, 540, 390}
	if !modalClose(m, a, rect{548, 350, 615, 390}) || modalClose(m, a, rect{1550, 0, 1600, 32}) {
		t.Fatal("dialog close geometry")
	}
}
