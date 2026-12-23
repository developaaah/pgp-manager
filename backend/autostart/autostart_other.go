//go:build !darwin && !windows && !linux

package autostart

import "fmt"

func Supported() bool {
	return false
}

func Enabled() (bool, error) {
	return false, nil
}

func SetEnabled(bool) error {
	return fmt.Errorf("autostart: not supported on this platform")
}
