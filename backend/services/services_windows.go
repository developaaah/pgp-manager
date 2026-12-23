//go:build windows

package services

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// HKCU requires no elevation.
const baseKey = `HKCU\Software\Classes\*\shell\PGPManager`

var menuEntries = []struct{ key, title, action string }{
	{"01encrypt", "Encrypt", "encrypt-file"},
	{"02decrypt", "Decrypt", "decrypt-file"},
	{"03sign", "Sign", "sign-file"},
	{"04verify", "Verify Signature", "verify-file"},
}

func regCmd(args ...string) error {
	cmd := exec.Command("reg", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("services: reg %s: %s: %w", args[0], strings.TrimSpace(string(out)), err)
	}
	return nil
}

func Supported() bool { return true }

func Installed() bool {
	cmd := exec.Command("reg", "query", baseKey)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run() == nil
}

func Install() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("services: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	if err := regCmd("add", baseKey, "/v", "MUIVerb", "/d", "PGP Manager", "/f"); err != nil {
		return err
	}
	// An empty SubCommands value makes Explorer read the entries from the shell subkey.
	if err := regCmd("add", baseKey, "/v", "SubCommands", "/d", "", "/f"); err != nil {
		return err
	}
	if err := regCmd("add", baseKey, "/v", "Icon", "/d", exe, "/f"); err != nil {
		return err
	}
	for _, e := range menuEntries {
		sub := baseKey + `\shell\` + e.key
		if err := regCmd("add", sub, "/v", "MUIVerb", "/d", e.title, "/f"); err != nil {
			return err
		}
		command := fmt.Sprintf(`"%s" --context %s "%%1"`, exe, e.action)
		if err := regCmd("add", sub+`\command`, "/ve", "/d", command, "/f"); err != nil {
			return err
		}
	}
	return nil
}

func Uninstall() error {
	return regCmd("delete", baseKey, "/f")
}
