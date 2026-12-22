package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

func ipv4Listeners(ctx context.Context) ([]byte, error) {
	query := syscall.NewLazyDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")
	var size uint32
	var table []byte
	for i := 0; i < 4 && ctx.Err() == nil; i++ {
		var ptr *byte
		if len(table) > 0 {
			ptr = &table[0]
		}
		code, _, _ := query.Call(uintptr(unsafe.Pointer(ptr)), uintptr(unsafe.Pointer(&size)), 0, syscall.AF_INET, 3, 0) // TCP_TABLE_OWNER_PID_LISTENER
		if code == 0 {
			return table, nil
		}
		if syscall.Errno(code) != syscall.ERROR_INSUFFICIENT_BUFFER || size == 0 || size > 16<<20 {
			return nil, syscall.Errno(code)
		}
		table = make([]byte, size)
	}
	return nil, fmt.Errorf("IPv4 监听表读取中止或正在变化")
}

func listenerOwner(ctx context.Context, port int) string {
	table, err := ipv4Listeners(ctx)
	if err != nil {
		return fmt.Sprintf("IPv4 监听快照不可用（%v）。", err)
	}
	owners := loopbackListenerPIDs(table, port)
	if len(owners) == 0 {
		return fmt.Sprintf("IPv4 监听快照：端口 %d 未找到匹配的监听项。", port)
	}
	entries := make([]string, 0, len(owners))
	for _, pid := range owners {
		entries = append(entries, fmt.Sprintf("%s (PID %d)", processName(pid), pid))
	}
	return fmt.Sprintf("IPv4 监听快照：端口 %d；%s", port, strings.Join(entries, ", "))
}

func (c *apiClient) launcherPort(ctx context.Context) (int, error) {
	pid := os.Getppid()
	if pid <= 0 {
		return defaultPort, nil
	}
	name := processName(uint32(pid))
	c.diagnostics = append(c.diagnostics, fmt.Sprintf("直接启动进程：%s (PID %d)", name, pid))
	switch strings.ToLower(strings.TrimSuffix(name, "（进程快照）")) {
	case "mxu.exe", "mxu-tauri.exe", "maaend.exe":
		return c.resolveLauncherPort(ctx, uint32(pid), ipv4Listeners)
	default:
		return defaultPort, nil
	}
}

func processName(pid uint32) string {
	path, err := processImagePath(pid)
	if err != nil {
		return snapshotProcessName(pid, err)
	}
	return filepath.Base(path)
}

func processImagePath(pid uint32) (string, error) {
	h, err := syscall.OpenProcess(0x1000, false, pid) // PROCESS_QUERY_LIMITED_INFORMATION
	if err != nil {
		return "", err
	}
	defer syscall.CloseHandle(h)
	buf := make([]uint16, 32768)
	size := uint32(len(buf))
	ok, _, queryErr := syscall.NewLazyDLL("kernel32.dll").NewProc("QueryFullProcessImageNameW").Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return "", queryErr
	}
	return syscall.UTF16ToString(buf[:size]), nil
}

// Toolhelp supplies the executable basename without opening the target process.
func snapshotProcessName(pid uint32, queryErr error) string {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err == nil {
		defer syscall.CloseHandle(snap)
		entry := syscall.ProcessEntry32{Size: uint32(unsafe.Sizeof(syscall.ProcessEntry32{}))}
		for err = syscall.Process32First(snap, &entry); err == nil; err = syscall.Process32Next(snap, &entry) {
			if entry.ProcessID == pid {
				return syscall.UTF16ToString(entry.ExeFile[:]) + "（进程快照）"
			}
		}
	}
	if err == syscall.ERROR_NO_MORE_FILES {
		return fmt.Sprintf("进程快照中未找到监听 PID（进程查询 %v），请核对 MXU 实际端口", queryErr)
	}
	return fmt.Sprintf("进程名不可用（进程查询 %v，快照 %v）", queryErr, err)
}
