//go:build !windows

package mcp

import (
	"errors"
	"os"
	"syscall"
)

func projectDocumentHasSingleLink(_ *os.File, info os.FileInfo) (bool, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false, errors.New("file metadata does not expose a link count")
	}
	return stat.Nlink == 1, nil
}
