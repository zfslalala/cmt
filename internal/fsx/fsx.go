// Package fsx 处理不同平台差异的文件系统操作：
// 符号链接（Windows 需要特权）与原子替换（Windows 的 rename 不能覆盖）。
package fsx

// Mode 表示链接实际是以哪种方式落地的。
type Mode string

const (
	// ModeSymlink 真正的符号链接。
	ModeSymlink Mode = "symlink"
	// ModeJunction Windows 目录联接（无需管理员权限）。
	ModeJunction Mode = "junction"
	// ModeHardlink Windows 上的文件硬链接（无需管理员，内容随源同步）。
	ModeHardlink Mode = "hardlink"
	// ModeCopy 退化为复制（内容不会随源更新）。
	ModeCopy Mode = "copy"
)

func dirOf(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			if i == 0 {
				return path[:1]
			}
			return path[:i]
		}
	}
	return "."
}
