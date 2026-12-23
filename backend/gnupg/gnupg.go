package gnupg

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

func IsAvailable() bool {
	_, err := exec.LookPath("gpg")
	return err == nil
}

func ExportPublicKeys(ctx context.Context) (string, error) {
	return run(ctx, "", "--armor", "--export")
}

func ExportPublicKey(ctx context.Context, fingerprint string) (string, error) {
	return run(ctx, "", "--armor", "--export", fingerprint)
}

// ExportSecretKey returns a key that is still protected by the passphrase. gpg
// needs the passphrase for the export; loopback avoids a second prompt through
// pinentry.
func ExportSecretKey(ctx context.Context, fingerprint, passphrase string) (string, error) {
	return run(ctx, passphrase+"\n",
		"--pinentry-mode", "loopback", "--passphrase-fd", "0",
		"--armor", "--export-secret-keys", fingerprint)
}

// SecretFingerprints lists the primary keys whose secret part is on this machine.
// Unlike an export it never asks for a passphrase.
func SecretFingerprints(ctx context.Context) (map[string]bool, error) {
	listing, err := run(ctx, "", "--with-colons", "--list-secret-keys")
	if err != nil {
		return nil, err
	}
	return parseSecretFingerprints(listing), nil
}

// The record format is documented in doc/DETAILS of GnuPG.
func parseSecretFingerprints(listing string) map[string]bool {
	const tokenField, fingerprintField = 14, 9

	fingerprints := make(map[string]bool)
	awaitsFingerprint := false
	scanner := bufio.NewScanner(strings.NewReader(listing))
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), ":")
		switch {
		case fields[0] == "sec":
			// Any other value marks a stub or a key on a smartcard.
			awaitsFingerprint = len(fields) <= tokenField || fields[tokenField] == "" || fields[tokenField] == "+"
		case fields[0] == "fpr" && awaitsFingerprint && len(fields) > fingerprintField:
			fingerprints[strings.ToLower(fields[fingerprintField])] = true
			awaitsFingerprint = false
		}
	}
	return fingerprints
}

func run(ctx context.Context, stdin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "gpg", append([]string{"--batch", "--no-tty"}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("gnupg: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return string(output), nil
}
