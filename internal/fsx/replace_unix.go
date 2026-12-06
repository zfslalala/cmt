//go:build !windows

package fsx

import "os"

// ReplaceFile 用 temp 的内容替换 dst；Unix 的 rename 支持覆盖。
func ReplaceFile(temp, dst string) error {
	return os.Rename(temp, dst)
}
