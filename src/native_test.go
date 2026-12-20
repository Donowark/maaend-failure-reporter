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

func TestWaitForSettledSwitchAndVerifyOnce(t *testing.T) {
	fixed := rect{1515, 815, 1568, 844}
	moving := rect{1515, 830, 1568, 859}
	// Simulate a lazy panel, a moving row, a stale element and delayed activation.
	off := drawSample{fixed, false}
	on := drawSample{fixed, true}
	frames := []drawSample{{}, {moving, false}, off, {}, off, off, off, off, off, off, {}, on, on, on}
	i, clicks := 0, 0
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := ensureDraw(ctx, 0, func() (drawSample, error) {
		if i >= len(frames) {
			t.Fatal("missed confirmation")
		}
		f := frames[i]
		i++
		if f.box == (rect{}) {
			return f, errors.New("not ready")
		}
		return f, nil
	}, func(box rect) error {
		clicks++
		if i != 7 || box != fixed {
			t.Fatalf("click at %d on %v", i, box)
		}
		return nil
	})
	if err != nil || clicks != 1 || i != len(frames) {
		t.Fatal(err, clicks, i)
	}
}

func TestDrawDoesNotToggleOnOrUnknown(t *testing.T) {
	for _, tc := range []struct {
		name               string
		active, unreadable bool
		clicks             int
	}{
		{"already on", true, false, 0}, {"obscured", false, true, 0}, {"no visible effect", false, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls, clicks := 0, 0
			err := ensureDraw(ctx, 0, func() (drawSample, error) {
				calls++
				if calls == 9 {
					cancel()
				}
				if tc.unreadable {
					return drawSample{}, errors.New("obscured")
				}
				return drawSample{rect{50, 60, 94, 84}, tc.active}, nil
			}, func(rect) error { clicks++; return nil })
			if clicks != tc.clicks || (err == nil) != tc.active {
				t.Fatal(err, clicks)
			}
			if tc.unreadable && !strings.Contains(err.Error(), "obscured") {
				t.Fatal(err)
			}
		})
	}
}

func TestDrawDetectionTolerance(t *testing.T) {
	label := rect{781, 810, 898, 830}
	if !drawCandidate(label, rect{1515, 815, 1568, 844}) {
		t.Fatal("missed matching switch")
	}
	for _, wrong := range []rect{{1515, 725, 1568, 754}, {1515, 905, 1568, 934}, {1515, 815, 1640, 844}, {500, 815, 553, 844}} {
		if drawCandidate(label, wrong) {
			t.Fatal("wrong row or control", wrong)
		}
	}
	if on, ok := switchState(0xffffff, 0xe2d9d2, 0xddd4cd); on || !ok {
		t.Fatal("shadowed off track")
	}
	if on, ok := switchState(0x508900, 0xffffff, 0x4c8600); !on || !ok {
		t.Fatal("shadowed on track")
	}
	if _, ok := switchState(0xffffff, 0x508900, 0xe2d9d2); ok {
		t.Fatal("mixed transition frame")
	}
}

func TestCombinedChecksAndConditionalExport(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		failed, drawFail, logFail bool
	}{
		{"healthy", false, false, false}, {"draw failure", false, true, false},
		{"failed", true, false, false}, {"preserve existing logs", true, true, false},
		{"ZIP failed", true, false, true}, {"both failed", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := InstanceState{Run: &RunState{Statuses: map[string]string{"a": "succeeded"}}}
			if tc.failed {
				st.Run.Statuses = map[string]string{"a": "failed", "b": "failed"}
			}
			var steps string
			note, err := checkAndExport(st, func(prepare bool) error {
				if prepare {
					steps += "D"
					if tc.drawFail {
						return errors.New("draw-error")
					}
				} else {
					steps += "L"
					if tc.logFail {
						return errors.New("zip-error")
					}
				}
				return nil
			})
			want := "D"
			if tc.failed {
				want += "L"
			}
			if steps != want || (err != nil) != (tc.drawFail || tc.logFail) || strings.Contains(note, "draw-error") != tc.drawFail || strings.Contains(note, "zip-error") != tc.logFail {
				t.Fatal(steps, note, err)
			}
		})
	}
}
