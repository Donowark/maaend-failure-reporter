package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestWindowsReportsListeningPID(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	owner := listenerOwner(context.Background(), l.Addr().(*net.TCPAddr).Port)
	if !strings.Contains(owner, fmt.Sprintf("(PID %d)", os.Getpid())) {
		t.Fatal(owner)
	}
}

func TestWindowsSnapshotProcessName(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	got := snapshotProcessName(uint32(os.Getpid()), syscall.ERROR_ACCESS_DENIED)
	if !strings.Contains(strings.ToLower(got), strings.ToLower(filepath.Base(executable))) {
		t.Fatal(got)
	}
}
