//go:build !windows

// Package browser 用系统默认浏览器打开一个 URL。
package browser

import (
	"fmt"
	"os/exec"
)

// Open 用系统默认浏览器打开 url，不等待浏览器退出。
// macOS 用 open，Linux/其他 unix 用 xdg-open。
func Open(url string) error {
	candidates := [][]string{
		{"open", url},
		{"xdg-open", url},
	}
	for _, args := range candidates {
		cmd := exec.Command(args[0], args[1:]...)
		if err := cmd.Start(); err == nil {
			_ = cmd.Process.Release()
			return nil
		}
	}
	return fmt.Errorf("未能调用系统浏览器打开 %s（可加 --no-open 手动打开）", url)
}
