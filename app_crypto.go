package main

import (
	bcrypto "github.com/developaaah/pgp-manager/backend/crypto"
	"github.com/developaaah/pgp-manager/backend/model"
)

func (a *App) EncryptText(plaintext string, recipientFingerprints []string, signingFingerprint, signingPassphrase string) model.EncryptResult {
	return bcrypto.EncryptText(a.store.Load(), plaintext, recipientFingerprints, signingFingerprint, signingPassphrase)
}

func (a *App) DecryptText(armored, fingerprint, passphrase string, signed bool) model.DecryptResult {
	return bcrypto.DecryptText(a.store.Load(), armored, fingerprint, passphrase, signed)
}

func (a *App) SignText(plaintext, fingerprint, passphrase string) model.SignResult {
	return bcrypto.SignText(a.store.Load(), plaintext, fingerprint, passphrase)
}

func (a *App) VerifyText(signed string) model.VerifyResult {
	return bcrypto.VerifyText(a.store.Load(), signed)
}

func (a *App) FindDecryptionKey(armored string) string {
	return bcrypto.FindDecryptionKey(a.store.Load(), armored)
}

func (a *App) FindDecryptionKeyFromFile(filePath string) string {
	return bcrypto.FindDecryptionKeyFromFile(a.store.Load(), filePath)
}

func (a *App) EncryptFile(inputPath string, recipientFingerprints []string, signingFingerprint string) model.FileResult {
	return bcrypto.EncryptFile(a.store.Load(), inputPath, recipientFingerprints, signingFingerprint)
}

func (a *App) DecryptFile(inputPath, fingerprint, passphrase string) model.FileResult {
	return bcrypto.DecryptFile(a.store.Load(), inputPath, fingerprint, passphrase)
}
