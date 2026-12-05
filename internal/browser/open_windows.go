//go:build windows

// Package browser 用系统默认浏览器打开一个 URL。
package browser

import (
	"fmt"
	"os/exec"
)

// Open 用系统默认浏览器打开 url，不等待浏览器退出。
func Open(url string) error {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("未能调用系统浏览器打开 %s（可加 --no-open 手动打开）: %w", url, err)
	}
	_ = cmd.Process.Release()
	return nil
}
