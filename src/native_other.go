//go:build !windows || !amd64

package main

import (
	"context"
	"errors"
)

var errNoNative = errors.New("原生界面操作仅支持 Windows x64")

func nativeOwner(int) (uint32, error)                              { return 0, errNoNative }
func runNative(context.Context, uint32, int, *nativeSession) error { return errNoNative }
