//go:build windows

package fsx

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
)

// Link 在 Windows 上需要符号链接特权（或开发者模式）。
// 失败时按目标类型降级：目录用 junction（mklink /J，无需管理员），文件用复制。
func Link(src, dst string) (Mode, error) {
	if err := os.Symlink(src, dst); err == nil {
		return ModeSymlink, nil
	}

	info, err := os.Stat(src)
	if err != nil {
		return "", fmt.Errorf("读取链接目标 %s 失败: %w", src, err)
	}
	if !info.IsDir() {
		// 文件优先用硬链接：NTFS 上不需要特权，且内容会随源同步。
		if err := os.Link(src, dst); err == nil {
			return ModeHardlink, nil
		}
		if err := copyFile(src, dst); err != nil {
			return "", fmt.Errorf("复制 %s 到 %s 失败: %w", src, dst, err)
		}
		return ModeCopy, nil
	}

	// mklink 是 cmd 内建命令，只能通过 cmd /c 调用。
	cmd := exec.Command("cmd", "/c", "mklink", "/J", dst, src)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("创建目录 junction 失败: %v（输出: %s）", err, string(out))
	}
	return ModeJunction, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	if err := os.MkdirAll(dirOf(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}
