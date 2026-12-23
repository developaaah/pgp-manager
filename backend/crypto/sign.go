package crypto

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/ProtonMail/gopenpgp/v3/profile"
	"github.com/developaaah/pgp-manager/backend/keystore"
	"github.com/developaaah/pgp-manager/backend/model"
)

func SignText(store *keystore.Store, plaintext, fingerprint, passphrase string) model.SignResult {
	signingKey, err := unlockedPrivateKey(store, fingerprint, passphrase)
	if err != nil {
		return model.SignResult{Error: err.Error()}
	}

	signingKeyRing, err := crypto.NewKeyRing(signingKey)
	if err != nil {
		return model.SignResult{Error: fmt.Errorf("create key ring: %w", err).Error()}
	}

	pgpHandle := crypto.PGPWithProfile(profile.RFC4880())
	signHandle, err := pgpHandle.Sign().SigningKeys(signingKeyRing).New()
	if err != nil {
		return model.SignResult{Error: fmt.Errorf("create sign handle: %w", err).Error()}
	}

	// Sign would produce an opaque PGP MESSAGE that looks like encrypted output.
	signedBytes, err := signHandle.SignCleartext([]byte(plaintext))
	if err != nil {
		return model.SignResult{Error: fmt.Errorf("sign: %w", err).Error()}
	}

	return model.SignResult{Armored: string(signedBytes)}
}

func VerifyText(store *keystore.Store, signed string) model.VerifyResult {
	keys, err := store.List()
	if err != nil {
		return model.VerifyResult{Error: fmt.Errorf("list keys: %w", err).Error()}
	}

	isCleartext := strings.HasPrefix(strings.TrimSpace(signed), "-----BEGIN PGP SIGNED MESSAGE")

	for _, k := range keys {
		signedBy, err := verifyWithKey(store, k.Fingerprint, []byte(signed), isCleartext)
		if err != nil {
			slog.Debug("signature does not match key", "fingerprint", k.Fingerprint, "error", err)
			continue
		}
		return model.VerifyResult{
			Valid:    true,
			SignedBy: signedBy,
			UID:      k.PrimaryUID,
			Email:    k.Email,
		}
	}

	return model.VerifyResult{
		Valid: false,
		Error: "signature could not be verified with any known key",
	}
}

func verifyWithKey(store *keystore.Store, fingerprint string, signed []byte, isCleartext bool) (string, error) {
	armored, err := store.GetArmored(fingerprint)
	if err != nil {
		return "", err
	}
	key, err := crypto.NewKeyFromArmored(armored)
	if err != nil {
		return "", fmt.Errorf("parse key: %w", err)
	}
	if key.IsPrivate() {
		key, err = key.ToPublic()
		if err != nil {
			return "", fmt.Errorf("extract public key: %w", err)
		}
	}
	verifyHandle, err := crypto.PGPWithProfile(profile.RFC4880()).Verify().VerificationKey(key).New()
	if err != nil {
		return "", fmt.Errorf("create verify handle: %w", err)
	}

	result, err := verifyMessage(verifyHandle, signed, isCleartext)
	if err != nil {
		return "", err
	}
	if err := result.SignatureError(); err != nil {
		return "", err
	}
	if len(result.Signatures) == 0 {
		return "", errors.New("message is not signed")
	}
	if signer := result.Signatures[0].SignedBy; signer != nil {
		return signer.GetFingerprint(), nil
	}
	return fingerprint, nil
}

func verifyMessage(verifyHandle crypto.PGPVerify, signed []byte, isCleartext bool) (*crypto.VerifyResult, error) {
	if isCleartext {
		result, err := verifyHandle.VerifyCleartext(signed)
		if err != nil {
			return nil, fmt.Errorf("verify cleartext: %w", err)
		}
		return &result.VerifyResult, nil
	}
	result, err := verifyHandle.VerifyInline(signed, crypto.Armor)
	if err != nil {
		return nil, fmt.Errorf("verify inline: %w", err)
	}
	return &result.VerifyResult, nil
}

func SignFile(store *keystore.Store, inputPath, outputPath, fingerprint, passphrase string) model.SignResult {
	data, err := os.ReadFile(inputPath)
	if err != nil {
		return model.SignResult{Error: fmt.Errorf("read input: %w", err).Error()}
	}
	result := SignText(store, string(data), fingerprint, passphrase)
	if result.Error != "" {
		return result
	}
	if outputPath == "" {
		outputPath = inputPath + ".asc"
	}
	if err := os.WriteFile(outputPath, []byte(result.Armored), 0644); err != nil {
		return model.SignResult{Error: fmt.Errorf("write output: %w", err).Error()}
	}
	return model.SignResult{Armored: result.Armored, OutputPath: outputPath}
}

func VerifyFile(store *keystore.Store, inputPath string) model.VerifyResult {
	data, err := os.ReadFile(inputPath)
	if err != nil {
		return model.VerifyResult{Error: fmt.Errorf("read input: %w", err).Error()}
	}
	return VerifyText(store, string(data))
}
