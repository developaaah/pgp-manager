package main

import (
	"log/slog"

	"github.com/developaaah/pgp-manager/backend/autostart"
	"github.com/developaaah/pgp-manager/backend/install"
	"github.com/developaaah/pgp-manager/backend/keystore"
	"github.com/developaaah/pgp-manager/backend/model"
	"github.com/developaaah/pgp-manager/backend/services"
)

func (a *App) GetConfig() model.AppConfig {
	keysDir, err := keystore.StorageDir(a.cfg)
	if err != nil {
		slog.Error("resolve keys directory failed", "error", err)
	}
	customKeyservers := a.cfg.CustomKeyservers
	if customKeyservers == nil {
		customKeyservers = []string{}
	}
	return model.AppConfig{
		Theme:                     a.cfg.Theme,
		PassphraseCacheTTLMinutes: a.cfg.PassphraseCacheTTLMinutes,
		KeysDir:                   keysDir,
		CustomKeyservers:          customKeyservers,
		StartInTray:               a.cfg.StartInTray,
		ClipDetectMessages:        a.cfg.ClipDetectMessages,
		ClipDetectPublicKeys:      a.cfg.ClipDetectPublicKeys,
		ClipDetectPrivateKeys:     a.cfg.ClipDetectPrivateKeys,
		ClipDetectSignatures:      a.cfg.ClipDetectSignatures,
		AutoCopyResults:           a.cfg.AutoCopyResults,
	}
}

func (a *App) SaveConfig(cfg model.AppConfig) error {
	a.cfg.Theme = cfg.Theme
	a.cfg.PassphraseCacheTTLMinutes = cfg.PassphraseCacheTTLMinutes
	if cfg.KeysDir != "" {
		a.cfg.KeysDir = cfg.KeysDir
	}
	a.cfg.CustomKeyservers = cfg.CustomKeyservers
	a.cfg.StartInTray = cfg.StartInTray
	a.cfg.ClipDetectMessages = cfg.ClipDetectMessages
	a.cfg.ClipDetectPublicKeys = cfg.ClipDetectPublicKeys
	a.cfg.ClipDetectPrivateKeys = cfg.ClipDetectPrivateKeys
	a.cfg.ClipDetectSignatures = cfg.ClipDetectSignatures
	a.cfg.AutoCopyResults = cfg.AutoCopyResults
	return a.cfg.Save()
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
