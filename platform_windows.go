//go:build windows

package main

import (
	"github.com/developaaah/pgp-manager/backend/tray"
)

func registerServices(a *App) {
	tray.Run(a.handleTrayAction)
}

func trayUpdateClipboard(kind int) {
	tray.SetClipboardKind(kind)
}

func prepareWindowForShow() {}
