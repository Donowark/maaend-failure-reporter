package main

import (
	"context"
	"errors"
	"fmt"
)

const defaultPort = 12701

// MXU tries the configured port followed by nine consecutive ports.
// Consider only sockets belonging to the direct launcher, never other instances.
func launcherCandidate(table []byte, pid uint32) (int, error) {
	if pid == 0 {
		return defaultPort, nil
	}
	candidate := 0
	for port := defaultPort; port < defaultPort+10; port++ {
		owners := loopbackListenerPIDs(table, port)
		for _, owner := range owners {
			if owner != pid {
				continue
			}
			if len(owners) != 1 || candidate != 0 {
				return defaultPort, errors.New("启动进程有多个可能的监听项，请按 MXU 日志中的 Web server listening 指定 --port")
			}
			if port == defaultPort {
				return defaultPort, nil
			}
			candidate = port
		}
	}
	if candidate == 0 {
		return defaultPort, nil
	}
	return candidate, nil
}

type listenerSnapshot func(context.Context) ([]byte, error)

func (c *apiClient) resolveLauncherPort(ctx context.Context, pid uint32, snapshot listenerSnapshot) (int, error) {
	table, err := snapshot(ctx)
	if err != nil {
		c.diagnostics = append(c.diagnostics, "无法核对启动进程的监听表，沿用默认端口："+err.Error())
		return defaultPort, nil
	}
	port, err := launcherCandidate(table, pid)
	if err != nil || port == defaultPort {
		return defaultPort, err
	}
	c.diagnostics = append(c.diagnostics, fmt.Sprintf("默认端口 %d 监听 PID %v，启动进程 PID %d 监听候选端口 %d。", defaultPort, loopbackListenerPIDs(table, defaultPort), pid, port))
	var reply struct {
		OK bool `json:"ok"`
	}
	if err = c.quickJSON(ctx, port, "heartbeat", &reply); err != nil {
		return defaultPort, fmt.Errorf("启动进程的备用端口 %d 心跳验证失败，请核对实际服务端口：%w", port, err)
	}
	if !reply.OK {
		return defaultPort, fmt.Errorf("端口 %d 缺少 MXU 的心跳确认，请核对 --port", port)
	}
	// Check ownership again after the HTTP round trip to catch restarts or port reuse.
	current, err := snapshot(ctx)
	if err != nil {
		return defaultPort, fmt.Errorf("无法复核备用端口的归属：%w", err)
	}
	confirmed, err := launcherCandidate(current, pid)
	if err != nil || confirmed != port {
		return defaultPort, errors.New("心跳验证期间监听进程或端口发生变化，已中止读取")
	}
	c.diagnostics = append(c.diagnostics, fmt.Sprintf("启动进程和心跳均已核对，使用 MXU 备用端口 %d。", port))
	return port, nil
}
