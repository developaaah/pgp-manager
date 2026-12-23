//go:build darwin

package clipboard

/*
#cgo LDFLAGS: -framework AppKit
long pgp_clipboard_change_count(void);
*/
import "C"

// ChangeCount also reports whether the OS provides a change counter.
func ChangeCount() (int64, bool) {
	return int64(C.pgp_clipboard_change_count()), true
}
