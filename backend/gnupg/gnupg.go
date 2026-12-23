package gnupg

import (
	"context"
	"os/exec"
	"strings"
)

func IsAvailable() bool {
	_, err := exec.LookPath("gpg")
	return err == nil
}

func ExportPublicKeys(ctx context.Context) ([]string, error) {
	cmd := exec.CommandContext(ctx, "gpg", "--export", "--armor")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return splitArmoredBlocks(string(out), "-----BEGIN PGP PUBLIC KEY BLOCK-----", "-----END PGP PUBLIC KEY BLOCK-----"), nil
}

// ExportSecretKeys returns blocks that are still protected by their passphrase.
func ExportSecretKeys(ctx context.Context) ([]string, error) {
	cmd := exec.CommandContext(ctx, "gpg", "--export-secret-keys", "--armor")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return splitArmoredBlocks(string(out), "-----BEGIN PGP PRIVATE KEY BLOCK-----", "-----END PGP PRIVATE KEY BLOCK-----"), nil
}

func splitArmoredBlocks(data, beginMarker, endMarker string) []string {
	var blocks []string
	remaining := data
	for {
		start := strings.Index(remaining, beginMarker)
		if start < 0 {
			break
		}
		end := strings.Index(remaining[start:], endMarker)
		if end < 0 {
			break
		}
		end += start + len(endMarker)
		blocks = append(blocks, strings.TrimSpace(remaining[start:end]))
		remaining = remaining[end:]
	}
	return blocks
}
