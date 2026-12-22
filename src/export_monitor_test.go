package main

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testStamp = "20261222-010241"
const testPrefix = "MaaEnd-logs-v3.6.0-"

func bundle(t *testing.T, root, id string, parts ...string) string {
	t.Helper()
	dir := filepath.Join(root, pendingPrefix+id)
	mustOK(t, os.MkdirAll(dir, 0700))
	for _, num := range parts {
		f, err := os.Create(filepath.Join(dir, testPrefix+testStamp+"-part"+num+".zip"))
		mustOK(t, err)
		w := zip.NewWriter(f)
		file, err := w.Create("debug/app.log")
		mustOK(t, err)
		_, err = file.Write([]byte("test"))
		mustOK(t, err)
		mustOK(t, w.Close())
		mustOK(t, f.Close())
	}
	return dir
}
func publishBundle(t *testing.T, root, id string) string {
	t.Helper()
	dir := filepath.Join(root, testPrefix+id+"-"+testStamp)
	mustOK(t, os.Rename(filepath.Join(root, pendingPrefix+id), dir))
	return dir
}
func mustOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func startWatch(t *testing.T, root string, now time.Time) *exportMonitor {
	t.Helper()
	w, err := watchExports(root)
	mustOK(t, err)
	m := &exportMonitor{}
	m.event(now, nativeEvent{stage: "click", watch: w})
	return m
}
func TestWaitForPublicationBeyond90Seconds(t *testing.T) {
	root := filepath.Join(t.TempDir(), "debug_exports")
	now := time.Now()
	m := startWatch(t, root, now)
	m.event(now.Add(time.Second), nativeEvent{stage: "busy"})
	m.poll(now.Add(110 * time.Second))
	if end, _ := m.decision(now.Add(110 * time.Second)); end {
		t.Fatal("old timeout")
	}
	dir := bundle(t, root, "MDSrHG", "001")
	m.poll(now.Add(130 * time.Second))
	for n := 1; n <= 3; n++ {
		now = now.Add(4 * time.Minute)
		mustOK(t, os.WriteFile(filepath.Join(dir, "part.zip"), make([]byte, n*1024), 0600))
		m.poll(now)
		if end, _ := m.decision(now); end || m.progress.final {
			t.Fatal("pending treated as complete")
		}
	}
	mustOK(t, os.Remove(filepath.Join(dir, "part.zip")))
	bundle(t, root, "MDSrHG", "002")
	final := publishBundle(t, root, "MDSrHG")
	m.poll(now)
	if end, err := m.decision(now.Add(4 * time.Second)); !end || err != nil || m.progress.path != final || m.progress.parts != 2 {
		t.Fatal(m, err)
	}
}
func TestIgnoreOldAndRetainedArchives(t *testing.T) {
	root := t.TempDir()
	bundle(t, root, "older", "01")
	publishBundle(t, root, "older")
	bundle(t, root, "pending", "01")
	w, err := watchExports(root)
	mustOK(t, err)
	publishBundle(t, root, "pending")
	mustOK(t, os.Mkdir(filepath.Join(root, "unrelated"), 0700))
	p, err := w.scan()
	mustOK(t, err)
	if p.path != "" {
		t.Fatal("old ZIP counted", p)
	}
	bundle(t, root, "fresh", "01")
	target := publishBundle(t, root, "fresh")
	p, err = w.scan()
	mustOK(t, err)
	if p.path != target || !p.final || p.parts != 1 {
		t.Fatal(p)
	}
}
func TestRejectIncompleteExports(t *testing.T) {
	for _, tc := range []struct {
		name  string
		parts []string
	}{
		{"missing first", []string{"02"}}, {"gap", []string{"01", "03"}}, {"empty", nil}, {"duplicate", []string{"01", "001"}}, {"broken", []string{"01"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			w, err := watchExports(root)
			mustOK(t, err)
			dir := bundle(t, root, "trial", tc.parts...)
			if tc.name == "broken" {
				mustOK(t, os.WriteFile(filepath.Join(dir, testPrefix+testStamp+"-part01.zip"), []byte("incomplete"), 0600))
			}
			publishBundle(t, root, "trial")
			if p, err := w.scan(); err == nil || p.final {
				t.Fatal("invalid ZIP accepted", p)
			}
		})
	}
}
func TestCompetingExports(t *testing.T) {
	root := t.TempDir()
	w, err := watchExports(root)
	mustOK(t, err)
	bundle(t, root, "one", "01")
	bundle(t, root, "two", "01")
	if _, err = w.scan(); err == nil {
		t.Fatal("unattributed export accepted")
	}
}
func TestTimeoutWithAndWithoutActivity(t *testing.T) {
	now := time.Now()
	m := startWatch(t, t.TempDir(), now)
	if ok, err := m.decision(now.Add(startLimit)); !ok || err == nil || !strings.Contains(err.Error(), "按钮") {
		t.Fatal(err)
	}
	m.event(now.Add(2*time.Second), nativeEvent{stage: "busy"})
	if ok, _ := m.decision(now.Add(startLimit)); ok {
		t.Fatal("ignored spinner")
	}
	if ok, err := m.decision(now.Add(idleLimit + 2*time.Second)); !ok || err == nil {
		t.Fatal("stuck spinner")
	}
	m.last = now.Add(exportLimit - time.Second)
	if ok, err := m.decision(now.Add(exportLimit)); !ok || err == nil {
		t.Fatal("unbounded")
	}
}
func TestUnverifiedSuccess(t *testing.T) {
	now := time.Now()
	m := startWatch(t, t.TempDir(), now)
	m.event(now, nativeEvent{stage: "success"})
	if end, err := m.decision(now.Add(11 * time.Second)); !end || err == nil {
		t.Fatal("stale dialog accepted")
	}
	m.watch = nil
	if end, err := m.decision(now.Add(11 * time.Second)); !end || err != nil {
		t.Fatal("missing UI fallback", err)
	}
}
func TestCombinedChecksAndConditionalExport(t *testing.T) {
	for _, failed := range []bool{false, true} {
		for _, badDraw := range []bool{false, true} {
			for _, badExport := range []bool{false, true} {
				st := InstanceState{Run: &RunState{Statuses: map[string]string{"a": "succeeded"}}}
				if failed {
					st.Run.Statuses["a"] = "failed"
					st.Run.Statuses["b"] = "failed"
				}
				count := 0
				note, err := checkAndExport(st, func(export bool) (string, error) {
					count++
					if export != failed {
						t.Fatal("wrong action")
					}
					s := &nativeSession{wantExport: export, events: make(chan nativeEvent, 16)}
					var drawErr, exportErr error
					if badDraw {
						drawErr = errors.New("draw-error")
					}
					s.send("draw", drawErr)
					if export {
						w, e := watchExports(t.TempDir())
						mustOK(t, e)
						s.events <- nativeEvent{stage: "click", watch: w}
						if badExport {
							exportErr = errors.New("export-error")
						} else {
							bundle(t, w.root, "new", "01")
							publishBundle(t, w.root, "new")
							s.send("success", nil)
						}
					}
					s.send("done", exportErr)
					ctx, cancel := context.WithTimeout(context.Background(), time.Second)
					defer cancel()
					return supervise(ctx, s, time.Millisecond)
				})
				if count != 1 || (err != nil) != (badDraw || failed && badExport) || strings.Contains(note, "draw-error") != badDraw || strings.Contains(note, "export-error") != (failed && badExport) || strings.Contains(note, "已确认本轮") != (failed && !badExport) {
					t.Fatal(note, err)
				}
			}
		}
	}
}

func TestSpinnerOnlyReportedOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	s := &nativeSession{events: make(chan nativeEvent, 16)}
	panel := &fakePanel{result: "正在导出日志..."}
	err := exportFromPanel(ctx, panel, time.Millisecond, s, t.TempDir(), nil)
	if !errors.Is(err, context.DeadlineExceeded) || panel.count != 1 || panel.closed != 0 {
		t.Fatal(err, panel)
	}
	close(s.events)
	var stages []string
	for e := range s.events {
		stages = append(stages, e.stage)
	}
	if strings.Join(stages, ",") != "click,invoked,busy" {
		t.Fatal(stages)
	}
}
func TestUnchangedPendingFileDoesNotRenewTimer(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	m := startWatch(t, root, now)
	bundle(t, root, "pending", "01")
	m.poll(now)
	m.poll(now.Add(idleLimit))
	if end, err := m.decision(now.Add(idleLimit)); !end || err == nil {
		t.Fatal("unchanged file refreshed deadline")
	}
}
