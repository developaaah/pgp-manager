//go:build windows

package clipboard

import "syscall"

var procGetClipboardSequenceNumber = syscall.NewLazyDLL("user32.dll").NewProc("GetClipboardSequenceNumber")

// ChangeCount also reports whether the OS provides a change counter.
func ChangeCount() (int64, bool) {
	r, _, _ := procGetClipboardSequenceNumber.Call()
	return int64(r), true
}
