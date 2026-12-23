package crypto

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/ProtonMail/gopenpgp/v3/profile"
	"github.com/developaaah/pgp-manager/backend/keystore"
	"github.com/developaaah/pgp-manager/backend/model"
)

// EncryptFile signs before encrypting when signingFingerprint is set.
func EncryptFile(ks *keystore.Store, inputPath string, recipientFingerprints []string, signingFingerprint string) model.FileResult {
	if inputPath == "" {
		return model.FileResult{Error: "input path required"}
	}

	inputData, err := os.ReadFile(inputPath)
	if err != nil {
		return model.FileResult{Error: fmt.Errorf("crypto: read input: %w", err).Error()}
	}

	payload := inputData
	if signingFingerprint != "" {
		signResult := SignText(ks, string(inputData), signingFingerprint, "")
		if signResult.Error != "" {
			return model.FileResult{Error: fmt.Errorf("crypto: sign: %s", signResult.Error).Error()}
		}
		payload = []byte(signResult.Armored)
	}

	pgpHandle := crypto.PGPWithProfile(profile.RFC4880())
	recipients, err := resolveRecipients(ks, recipientFingerprints)
	if err != nil {
		return model.FileResult{Error: err.Error()}
	}

	encBuilder := pgpHandle.Encryption()
	for _, k := range recipients {
		encBuilder = encBuilder.Recipient(k)
	}
	encHandle, err := encBuilder.New()
	if err != nil {
		return model.FileResult{Error: fmt.Errorf("crypto: create encryptor: %w", err).Error()}
	}

	pgpMsg, err := encHandle.Encrypt(payload)
	if err != nil {
		return model.FileResult{Error: fmt.Errorf("crypto: encrypt: %w", err).Error()}
	}

	armored, err := pgpMsg.Armor()
	if err != nil {
		return model.FileResult{Error: fmt.Errorf("crypto: armor: %w", err).Error()}
	}

	outputPath := inputPath + ".pgp"
	if err := os.WriteFile(outputPath, []byte(armored), 0644); err != nil {
		return model.FileResult{Error: fmt.Errorf("crypto: write output: %w", err).Error()}
	}

	return model.FileResult{OutputPath: outputPath}
}

func DecryptFile(ks *keystore.Store, inputPath, fingerprint, passphrase string) model.FileResult {
	if inputPath == "" {
		return model.FileResult{Error: "input path required"}
	}
	if fingerprint == "" {
		return model.FileResult{Error: "fingerprint required"}
	}

	inputData, err := os.ReadFile(inputPath)
	if err != nil {
		return model.FileResult{Error: fmt.Errorf("crypto: read input: %w", err).Error()}
	}

	privKey, err := unlockedPrivateKey(ks, fingerprint, passphrase)
	if err != nil {
		return model.FileResult{Error: err.Error()}
	}

	pgpHandle := crypto.PGPWithProfile(profile.RFC4880())
	decHandle, err := pgpHandle.Decryption().DecryptionKey(privKey).New()
	if err != nil {
		return model.FileResult{Error: fmt.Errorf("crypto: create decryptor: %w", err).Error()}
	}

	encoding := crypto.Armor
	if !bytes.HasPrefix(inputData, []byte("-----BEGIN PGP")) {
		encoding = crypto.Bytes
	}
	result, err := decHandle.Decrypt(inputData, encoding)
	if err != nil {
		return model.FileResult{Error: fmt.Errorf("crypto: decrypt: %w", err).Error()}
	}

	if result == nil {
		return model.FileResult{Error: "decryption produced no output"}
	}

	outputPath := decryptedPath(inputPath)
	if err := os.WriteFile(outputPath, result.Bytes(), 0600); err != nil {
		return model.FileResult{Error: fmt.Errorf("crypto: write output: %w", err).Error()}
	}

	return model.FileResult{OutputPath: outputPath}
}

func decryptedPath(inputPath string) string {
	switch extension := filepath.Ext(inputPath); extension {
	case ".pgp", ".asc", ".gpg":
		return strings.TrimSuffix(inputPath, extension)
	default:
		return inputPath + ".decrypted"
	}
}
