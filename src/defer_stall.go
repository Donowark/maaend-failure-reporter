package main

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

const stallHistoryEnv = "MAAEND_REPORTER_STALL_HISTORY"

var errDeferOnStall = errors.New("状态、心跳、配置和界面请求均未收到首字节")

func startAfterStall(port int, instance, dir string, diagnostics []string, exportLogs bool) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	// Only the explicit after-run path is passed on. The worker cannot launch another worker.
	cmd := exec.Command(executable, "--after-run", "--port", strconv.Itoa(port), "--instance", instance, "--output-dir", dir)
	if exportLogs {
		cmd.Args = append(cmd.Args, "--export-logs")
	}
	// Keep the launcher independent of the worker. Do not inherit the caller's pipes.
	cmd.Env = append(os.Environ(), stallHistoryEnv+"="+strings.Join(diagnostics, "\n"))
	if err := cmd.Start(); err != nil {
		return err
	}
	// Start succeeded. A handle cleanup error would not invalidate the running worker.
	_ = cmd.Process.Release()
	return nil
}
