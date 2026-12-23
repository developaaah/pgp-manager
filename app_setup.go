package main

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/developaaah/pgp-manager/backend/config"
	"github.com/developaaah/pgp-manager/backend/keystore"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) NeedsSetup() bool {
	return a.needsSetup.Load()
}

func (a *App) DefaultConfigDir() (string, error) {
	return config.ConfigDir()
}

// ConfirmSetup persists only the default directory permanently. With any other
// directory the setup modal asks again on every start.
func (a *App) ConfirmSetup(dir string) error {
	a.configMu.Lock()
	defer a.configMu.Unlock()
	if !a.needsSetup.Load() {
		return nil
	}
	cfg, err := a.initConfig(strings.TrimSpace(dir))
	if err != nil {
		return err
	}
	store, err := keystore.New(cfg)
	if err != nil {
		return err
	}
	a.cfg.Store(cfg)
	a.store.Store(store)
	a.cache.SetTTL(passphraseTTL(cfg))
	a.needsSetup.Store(false)
	go a.watchClipboard(a.ctx)
	runtime.EventsEmit(a.ctx, "refresh-keys")
	return nil
}

// initConfig leaves KeysDir empty for non-default directories, so they can be
// moved freely.
func (a *App) initConfig(dir string) (*config.Config, error) {
	defaultDir, err := config.ConfigDir()
	if err != nil {
		return nil, err
	}
	if dir == "" || dir == defaultDir {
		path, err := config.DefaultConfigPath()
		if err != nil {
			return nil, err
		}
		cfg := *a.cfg.Load()
		cfg.SetConfigPath(path)
		return &cfg, cfg.Save()
	}

	cfg, err := config.Load(filepath.Join(dir, "config.toml"))
	if cfg != nil && errors.Is(err, fs.ErrNotExist) {
		return cfg, cfg.Save()
	}
	return cfg, err
}
