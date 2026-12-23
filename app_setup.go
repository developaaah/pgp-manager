package main

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/developaaah/pgp-manager/backend/cache"
	"github.com/developaaah/pgp-manager/backend/config"
	"github.com/developaaah/pgp-manager/backend/keystore"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) NeedsSetup() bool {
	return a.needsSetup
}

func (a *App) DefaultConfigDir() (string, error) {
	return config.ConfigDir()
}

// ConfirmSetup persists only the default directory permanently. With any other
// directory the setup modal asks again on every start.
func (a *App) ConfirmSetup(dir string) error {
	if !a.needsSetup {
		return nil
	}
	cfg, err := a.initConfig(strings.TrimSpace(dir))
	if err != nil {
		return err
	}
	a.cfg = cfg

	store, err := keystore.New(a.cfg)
	if err != nil {
		return err
	}
	a.store = store

	a.cache = cache.NewPassphraseCache(a.ctx, passphraseTTL(a.cfg))
	a.needsSetup = false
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
		a.cfg.SetConfigPath(path)
		return a.cfg, a.cfg.Save()
	}

	cfg, err := config.Load(filepath.Join(dir, "config.toml"))
	if cfg != nil && errors.Is(err, fs.ErrNotExist) {
		return cfg, cfg.Save()
	}
	return cfg, err
}
