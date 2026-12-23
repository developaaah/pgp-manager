package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	bcrypto "github.com/developaaah/pgp-manager/backend/crypto"
	"github.com/developaaah/pgp-manager/backend/keystore"
	"github.com/developaaah/pgp-manager/backend/model"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) ListKeys() []model.KeyInfo {
	keys, err := a.store.List()
	if err != nil {
		slog.Error("list keys failed", "error", err)
		return nil
	}
	result := make([]model.KeyInfo, len(keys))
	for i, k := range keys {
		result[i] = *k
	}
	return result
}

func (a *App) ImportMultipleKeys(armored string) model.MultiImportResult {
	entries := a.store.ImportMultiple(armored)
	for _, e := range entries {
		if e.Error == "" {
			runtime.EventsEmit(a.ctx, "refresh-keys")
			break
		}
	}
	return model.MultiImportResult{Entries: entries}
}

func (a *App) ImportPrivateKey(armored, passphrase string) error {
	armored = keystore.SanitizeArmored(armored)
	key, err := crypto.NewKeyFromArmored(armored)
	if err != nil {
		return fmt.Errorf("invalid key: %w", err)
	}
	if !key.IsPrivate() {
		return fmt.Errorf("not a private key — use Import Key for public keys")
	}
	locked, err := key.IsLocked()
	if err != nil {
		return fmt.Errorf("could not inspect key: %w", err)
	}
	if locked {
		if passphrase == "" {
			return fmt.Errorf("this key requires a passphrase")
		}
		if _, err := key.Unlock([]byte(passphrase)); err != nil {
			return fmt.Errorf("wrong passphrase")
		}
	}
	fp, importErr := a.store.Import(armored)
	if importErr != nil && !errors.Is(importErr, keystore.ErrAlreadyExists) {
		return importErr
	}
	if passphrase != "" {
		a.cache.Set(fp, passphrase)
	}
	runtime.EventsEmit(a.ctx, "refresh-keys")
	return importErr
}

func (a *App) PreviewKeys(armored string) []model.KeyInfo {
	result := a.store.Preview(armored)
	if result == nil {
		return []model.KeyInfo{}
	}
	return result
}

func (a *App) DeleteKey(fingerprint string) error {
	return a.store.Delete(fingerprint)
}

func (a *App) GetPublicKey(fingerprint string) (string, error) {
	armored, err := a.store.GetArmored(fingerprint)
	if err != nil {
		return "", err
	}
	key, err := crypto.NewKeyFromArmored(armored)
	if err != nil {
		return "", err
	}
	if !key.IsPrivate() {
		return armored, nil
	}
	return key.GetArmoredPublicKey()
}

func (a *App) ExportKeyToFile(fingerprint string) error {
	armored, err := a.store.GetArmored(fingerprint)
	if err != nil {
		return err
	}
	shortFingerprint := fingerprint[max(0, len(fingerprint)-8):]
	savePath, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Export Private Key",
		DefaultFilename: "pgp_key_" + shortFingerprint + ".asc",
		Filters: []runtime.FileFilter{
			{DisplayName: "PGP Key Files (*.asc;*.pgp)", Pattern: "*.asc;*.pgp"},
			{DisplayName: "All Files (*)", Pattern: "*"},
		},
	})
	if err != nil {
		return err
	}
	if savePath == "" {
		return nil
	}
	return os.WriteFile(savePath, []byte(armored), 0600)
}

func (a *App) GenerateKey(name, email, passphrase, keyType, expiryYears string) error {
	if err := bcrypto.GenerateKey(a.store, a.pgpHandle, name, email, passphrase, keyType, expiryYears); err != nil {
		slog.Error("generate key failed", "name", name, "email", email, "error", err)
		return err
	}
	runtime.EventsEmit(a.ctx, "refresh-keys")
	return nil
}

func (a *App) AddSubkey(primaryFingerprint, subkeyType, expiryYears, passphrase string) error {
	armored, err := a.store.GetArmored(primaryFingerprint)
	if err != nil {
		return fmt.Errorf("add subkey: %w", err)
	}

	expiry, err := strconv.Atoi(expiryYears)
	if err != nil {
		return fmt.Errorf("add subkey: invalid expiry: %w", err)
	}

	newArmored, err := bcrypto.AddSubkey(armored, subkeyType, passphrase, expiry)
	if err != nil {
		return fmt.Errorf("add subkey: %w", err)
	}

	if _, err := a.store.Overwrite(newArmored); err != nil {
		return fmt.Errorf("add subkey: %w", err)
	}

	runtime.EventsEmit(a.ctx, "refresh-keys")
	return nil
}

func (a *App) RevokeSubkey(primaryFingerprint, subkeyFingerprint, passphrase string) error {
	armored, err := a.store.GetArmored(primaryFingerprint)
	if err != nil {
		return fmt.Errorf("revoke subkey: %w", err)
	}

	newArmored, err := bcrypto.RevokeSubkey(armored, subkeyFingerprint, passphrase)
	if err != nil {
		return fmt.Errorf("revoke subkey: %w", err)
	}

	if _, err := a.store.Overwrite(newArmored); err != nil {
		return fmt.Errorf("revoke subkey: %w", err)
	}

	runtime.EventsEmit(a.ctx, "refresh-keys")
	return nil
}

func (a *App) keyLabel(fp string) string {
	keys, err := a.store.List()
	if err != nil {
		slog.Warn("resolve key label failed", "error", err)
	}
	for _, k := range keys {
		if k.Fingerprint != fp {
			continue
		}
		switch {
		case k.PrimaryUID != "" && k.Email != "":
			return k.PrimaryUID + " <" + k.Email + ">"
		case k.Email != "":
			return k.Email
		case k.PrimaryUID != "":
			return k.PrimaryUID
		}
		break
	}
	return fp
}

func (a *App) defaultKeyFingerprint() string {
	keys, err := a.store.List()
	if err != nil {
		slog.Error("resolve default key failed", "error", err)
	}
	for _, k := range keys {
		if k.IsPrivate {
			return k.Fingerprint
		}
	}
	return ""
}
