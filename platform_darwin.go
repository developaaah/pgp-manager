//go:build darwin

package main

/*
#cgo CFLAGS: -mmacosx-version-min=11.0
#cgo LDFLAGS: -framework Cocoa
void pgp_register_services(void);
void pgp_setup_tray(const void* iconData, int iconLen);
void pgp_tray_set_clipboard(int kind);
void pgp_window_move_to_active_space(void);
void pgp_set_dock_icon_visible(int visible);
*/
import "C"

import (
	"strings"
	"unsafe"

	"github.com/developaaah/pgp-manager/backend/tray/icons"
)

var serviceApp *App

//export pgpGoServiceFired
func pgpGoServiceFired(action *C.char, text *C.char) {
	if serviceApp == nil {
		return
	}
	act := C.GoString(action)
	txt := C.GoString(text)
	go serviceApp.runTextAction(act, txt)
}

//export pgpGoFileServiceFired
func pgpGoFileServiceFired(action *C.char, paths *C.char) {
	if serviceApp == nil {
		return
	}
	act := C.GoString(action)
	list := strings.Split(C.GoString(paths), "\n")
	go serviceApp.runFileAction(act, list)
}

//export pgpGoTrayAction
func pgpGoTrayAction(action *C.char) {
	if serviceApp == nil {
		return
	}
	act := C.GoString(action)
	go serviceApp.handleTrayAction(act)
}

func registerServices(a *App) {
	serviceApp = a
	C.pgp_register_services()
	C.pgp_setup_tray(unsafe.Pointer(&icons.TemplatePNG[0]), C.int(len(icons.TemplatePNG)))
	C.pgp_window_move_to_active_space()
	if a.cfg.Load().StartInTray && !a.needsSetup.Load() {
		C.pgp_set_dock_icon_visible(0)
	}
}

func trayUpdateClipboard(kind int) {
	C.pgp_tray_set_clipboard(C.int(kind))
}

// Wails may reset the activation policy during WindowShow.
func prepareWindowForShow() {
	C.pgp_window_move_to_active_space()
	if serviceApp != nil && serviceApp.cfg.Load().StartInTray {
		C.pgp_set_dock_icon_visible(0)
	}
}
