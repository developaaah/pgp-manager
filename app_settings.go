package main

import (
	"log/slog"
	"path/filepath"

	"github.com/developaaah/pgp-manager/backend/autostart"
	"github.com/developaaah/pgp-manager/backend/config"
	"github.com/developaaah/pgp-manager/backend/install"
	"github.com/developaaah/pgp-manager/backend/keystore"
	"github.com/developaaah/pgp-manager/backend/model"
	"github.com/developaaah/pgp-manager/backend/services"
)

func (a *App) GetConfig() model.AppConfig {
	cfg := a.cfg.Load()
	keysDir, err := keystore.StorageDir(cfg)
	if err != nil {
		slog.Error("resolve keys directory failed", "error", err)
	}
	customKeyservers := cfg.CustomKeyservers
	if customKeyservers == nil {
		customKeyservers = []string{}
	}
	return model.AppConfig{
		Theme:                     cfg.Theme,
		PassphraseCacheTTLMinutes: cfg.PassphraseCacheTTLMinutes,
		KeysDir:                   keysDir,
		CustomKeyservers:          customKeyservers,
		StartInTray:               cfg.StartInTray,
		ClipDetectMessages:        cfg.ClipDetectMessages,
		ClipDetectPublicKeys:      cfg.ClipDetectPublicKeys,
		ClipDetectPrivateKeys:     cfg.ClipDetectPrivateKeys,
		ClipDetectSignatures:      cfg.ClipDetectSignatures,
		AutoCopyResults:           cfg.AutoCopyResults,
	}
}

// SaveConfig takes effect immediately, including the cache TTL and the keys
// directory.
func (a *App) SaveConfig(settings model.AppConfig) error {
	return a.updateConfig(func(cfg *config.Config) error {
		keysDir, err := configuredKeysDir(cfg, settings.KeysDir)
		if err != nil {
			return err
		}
		cfg.KeysDir = keysDir
		cfg.Theme = settings.Theme
		cfg.PassphraseCacheTTLMinutes = settings.PassphraseCacheTTLMinutes
		cfg.CustomKeyservers = settings.CustomKeyservers
		cfg.StartInTray = settings.StartInTray
		cfg.ClipDetectMessages = settings.ClipDetectMessages
		cfg.ClipDetectPublicKeys = settings.ClipDetectPublicKeys
		cfg.ClipDetectPrivateKeys = settings.ClipDetectPrivateKeys
		cfg.ClipDetectSignatures = settings.ClipDetectSignatures
		cfg.AutoCopyResults = settings.AutoCopyResults
		return nil
	})
}

// configuredKeysDir returns "" for the default directory: GetConfig hands out the
// resolved path, and persisting it would tie the config to its location.
func configuredKeysDir(cfg *config.Config, requested string) (string, error) {
	defaultDir, err := cfg.Dir()
	if err != nil {
		return "", err
	}
	if requested == "" || filepath.Clean(requested) == filepath.Clean(defaultDir) {
		return "", nil
	}
	return requested, nil
}

// updateConfig saves and activates a modified copy, so that concurrent readers
// always see a consistent config.
func (a *App) updateConfig(change func(*config.Config) error) error {
	a.configMu.Lock()
	defer a.configMu.Unlock()

	current := a.cfg.Load()
	updated := *current
	if err := change(&updated); err != nil {
		return err
	}
	store := a.store.Load()
	if store != nil && updated.KeysDir != current.KeysDir {
		var err error
		if store, err = keystore.New(&updated); err != nil {
			return err
		}
	}
	if err := updated.Save(); err != nil {
		return err
	}
	a.cfg.Store(&updated)
	a.store.Store(store)
	a.cache.SetTTL(passphraseTTL(&updated))
	return nil
}

func (a *App) AutostartSupported() bool {
	return autostart.Supported()
}

func (a *App) GetAutostart() bool {
	enabled, err := autostart.Enabled()
	if err != nil {
		slog.Debug("autostart status failed", "error", err)
	}
	return enabled
}

func (a *App) SetAutostart(enable bool) error {
	return autostart.SetEnabled(enable)
}

func (a *App) InstallSupported() bool {
	return install.Supported()
}

func (a *App) IsInstalled() bool {
	return install.Installed()
}

func (a *App) InstallApp() error {
	return install.Install(appIcon)
}

func (a *App) ContextMenuSupported() bool {
	return services.Supported()
}

func (a *App) ContextMenuInstalled() bool {
	return services.Installed()
}

func (a *App) InstallContextMenu() error {
	return services.Install()
}

func (a *App) UninstallContextMenu() error {
	return services.Uninstall()
}
