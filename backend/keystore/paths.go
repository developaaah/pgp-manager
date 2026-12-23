package keystore

import (
	"fmt"
	"os"

	"github.com/developaaah/pgp-manager/backend/config"
)

func StorageDir(cfg *config.Config) (string, error) {
	if cfg.KeysDir != "" {
		if err := os.MkdirAll(cfg.KeysDir, 0700); err != nil {
			return "", fmt.Errorf("keystore: %w", err)
		}
		return cfg.KeysDir, nil
	}

	base, err := cfg.Dir()
	if err != nil {
		return "", fmt.Errorf("keystore: %w", err)
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", fmt.Errorf("keystore: %w", err)
	}
	return base, nil
}
