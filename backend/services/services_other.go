//go:build !windows && !linux

package services

import "fmt"

// macOS registers its services through Info.plist.
func Supported() bool { return false }

func Installed() bool { return false }

func Install() error {
	return fmt.Errorf("services: context-menu install not needed on this platform")
}

func Uninstall() error {
	return fmt.Errorf("services: context-menu install not needed on this platform")
}
