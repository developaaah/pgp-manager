package main

import (
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) showMainWindow() {
	a.windowMu.Lock()
	opened := !a.windowVisible
	a.windowVisible = true
	a.windowMu.Unlock()

	prepareWindowForShow()
	runtime.WindowShow(a.ctx)
	runtime.WindowCenter(a.ctx)

	if opened {
		go a.checkForUpdate()
	}
}

func (a *App) markWindowHidden() {
	a.windowMu.Lock()
	a.windowVisible = false
	a.windowMu.Unlock()
}

func (a *App) OpenExternal(rawURL string) {
	if !strings.HasPrefix(rawURL, "https://") {
		return
	}
	runtime.BrowserOpenURL(a.ctx, rawURL)
}

func (a *App) OpenFolder(filePath string) error {
	dir := filepath.Dir(filePath)
	var cmd *exec.Cmd
	switch goruntime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", dir)
	case "darwin":
		cmd = exec.Command("open", dir)
	default:
		cmd = exec.Command("xdg-open", dir)
	}
	return cmd.Start()
}

func (a *App) OpenFileDialog() (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select a file",
	})
}

func (a *App) OpenDirectoryDialog() (string, error) {
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select Keys Directory",
	})
}
