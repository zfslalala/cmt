//go:build !windows

package fsx

import "os"

// Link 优先用符号链接；Unix 上总是成功（除非路径不可写）。
func Link(src, dst string) (Mode, error) {
	if err := os.Symlink(src, dst); err != nil {
		return "", err
	}
	return ModeSymlink, nil
}
