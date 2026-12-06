//go:build windows

package fsx

import (
	"errors"
	"os"
	"time"
)

// ReplaceFile 在 Windows 上 rename 不能覆盖已存在文件，先删除再改名；
// 杀毒软件/索引服务偶尔短暂占用目标文件，失败时重试几次。
func ReplaceFile(temp, dst string) error {
	if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if err := os.Rename(temp, dst); err == nil {
			return nil
		} else {
			lastErr = err
		}
		time.Sleep(time.Duration(attempt+1) * 50 * time.Millisecond)
	}
	return lastErr
}
