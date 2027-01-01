//go:build !windows

// Package gui 在非 Windows 平台提供最小化的替代实现：没有原生控制台窗口，
// 请使用控制台模式（-no-gui）运行后端，再用浏览器访问研读界面。
package gui

import (
	"errors"
	"log"
	"os/exec"
	"runtime"

	"shengyan/internal/ctrl"
)

// PanelOptions 是创建服务控制台窗口的选项。
type PanelOptions struct {
	Controller *ctrl.Controller
	Title      string
	IconID     uint
}

// ErrUnsupported 表示当前平台不支持原生控制台窗口。
var ErrUnsupported = errors.New("原生服务控制台仅支持 Windows，请使用 -no-gui 模式运行")

// RunPanel 在非 Windows 平台不可用。
func RunPanel(opts PanelOptions) error { return ErrUnsupported }

// ShowError 在非 Windows 平台输出到日志。
func ShowError(title, text string) { log.Printf("[错误] %s：%s", title, text) }

// ShowInfo 在非 Windows 平台输出到日志。
func ShowInfo(title, text string) { log.Printf("[提示] %s：%s", title, text) }

// OpenInBrowser 使用系统默认浏览器打开链接。
func OpenInBrowser(url string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", url).Start()
	}
	return exec.Command("xdg-open", url).Start()
}

// OpenFolder 打开目录。
func OpenFolder(path string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", "-R", path).Start()
	}
	return exec.Command("xdg-open", path).Start()
}
