//go:build !darwin && !windows

package clipboard

func ChangeCount() (int64, bool) {
	return 0, false
}
