package crypto

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/ProtonMail/gopenpgp/v3/profile"
	"github.com/developaaah/pgp-manager/backend/keystore"
	"github.com/developaaah/pgp-manager/backend/model"
)

func EncryptFile(ks *keystore.Store, inputPath string, recipientFingerprints []string, signingFingerprint string) model.FileResult {
	if inputPath == "" {
		return model.FileResult{Error: "input path required"}
	}

	inputData, err := os.ReadFile(inputPath)
	if err != nil {
		return model.FileResult{Error: fmt.Errorf("crypto: read input: %w", err).Error()}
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
	if signingFingerprint != "" {
		signingKey, err := unlockedPrivateKey(ks, signingFingerprint, "")
		if err != nil {
			return model.FileResult{Error: fmt.Errorf("signing key: %w", err).Error()}
		}
		encBuilder = encBuilder.SigningKey(signingKey)
	}
	encHandle, err := encBuilder.New()
	if err != nil {
		return model.FileResult{Error: fmt.Errorf("crypto: create encryptor: %w", err).Error()}
	}

	pgpMsg, err := encHandle.Encrypt(inputData)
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

	outputPath, err := writeNewFile(decryptedPath(inputPath), result.Bytes(), 0600)
	if err != nil {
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

// writeNewFile never overwrites: a taken name gets a counter, as in "note (1).txt".
func writeNewFile(path string, content []byte, mode os.FileMode) (string, error) {
	extension := filepath.Ext(path)
	stem := strings.TrimSuffix(path, extension)
	candidate := path
	for counter := 1; ; counter++ {
		file, err := os.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if errors.Is(err, fs.ErrExist) {
			candidate = fmt.Sprintf("%s (%d)%s", stem, counter, extension)
			continue
		}
		if err != nil {
			return "", err
		}
		_, writeErr := file.Write(content)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return "", errors.Join(err, os.Remove(candidate))
		}
		return candidate, nil
	}
}
