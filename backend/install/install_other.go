//go:build !darwin && !linux

package install

import "fmt"

func Supported() bool { return false }

func Installed() bool { return false }

func Install(_ []byte) error {
	return fmt.Errorf("install: not supported on this platform")
}
