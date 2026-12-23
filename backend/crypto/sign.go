package crypto

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/ProtonMail/gopenpgp/v3/constants"
	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/ProtonMail/gopenpgp/v3/profile"
	"github.com/developaaah/pgp-manager/backend/keystore"
	"github.com/developaaah/pgp-manager/backend/model"
)

var (
	errInvalidSignature = errors.New("invalid signature — the content was changed after signing, or the key is expired or revoked")
	errUnknownSigner    = errors.New("unknown signer — import the signer's public key to verify the signature")
	errNoSignature      = errors.New("no readable PGP signature found")
)

func SignText(store *keystore.Store, plaintext, fingerprint, passphrase string) model.SignResult {
	signingKey, err := unlockedPrivateKey(store, fingerprint, passphrase)
	if err != nil {
		return model.SignResult{Error: err.Error()}
	}
	signHandle, err := crypto.PGPWithProfile(profile.RFC4880()).Sign().SigningKey(signingKey).New()
	if err != nil {
		return model.SignResult{Error: fmt.Errorf("create sign handle: %w", err).Error()}
	}

	// Sign would produce an opaque PGP MESSAGE that looks like encrypted output.
	signed, err := signHandle.SignCleartext([]byte(plaintext))
	if err != nil {
		return model.SignResult{Error: fmt.Errorf("sign: %w", err).Error()}
	}
	return model.SignResult{Armored: string(signed)}
}

func signDetached(store *keystore.Store, data []byte, fingerprint, passphrase string) model.SignResult {
	signingKey, err := unlockedPrivateKey(store, fingerprint, passphrase)
	if err != nil {
		return model.SignResult{Error: err.Error()}
	}
	signHandle, err := crypto.PGPWithProfile(profile.RFC4880()).Sign().SigningKey(signingKey).Detached().New()
	if err != nil {
		return model.SignResult{Error: fmt.Errorf("create sign handle: %w", err).Error()}
	}
	signature, err := signHandle.Sign(data, crypto.Armor)
	if err != nil {
		return model.SignResult{Error: fmt.Errorf("sign: %w", err).Error()}
	}
	return model.SignResult{Armored: string(signature)}
}

func VerifyText(store *keystore.Store, signed string) model.VerifyResult {
	message := []byte(signed)
	if strings.HasPrefix(strings.TrimSpace(signed), "-----BEGIN PGP SIGNED MESSAGE") {
		return verifyWithStore(store, func(verifier crypto.PGPVerify) (*crypto.VerifyResult, error) {
			result, err := verifier.VerifyCleartext(message)
			if err != nil {
				return nil, fmt.Errorf("verify cleartext: %w", err)
			}
			return &result.VerifyResult, nil
		})
	}
	return verifyWithStore(store, func(verifier crypto.PGPVerify) (*crypto.VerifyResult, error) {
		result, err := verifier.VerifyInline(message, crypto.Armor)
		if err != nil {
			return nil, fmt.Errorf("verify inline: %w", err)
		}
		return &result.VerifyResult, nil
	})
}

type verifyFunc func(crypto.PGPVerify) (*crypto.VerifyResult, error)

func verifyWithStore(store *keystore.Store, verify verifyFunc) model.VerifyResult {
	keys, err := store.Keys()
	if err != nil {
		return model.VerifyResult{Error: fmt.Errorf("list keys: %w", err).Error()}
	}
	if len(keys) == 0 {
		return model.VerifyResult{Error: errUnknownSigner.Error()}
	}

	failure := errNoSignature
	for _, key := range keys {
		signedBy, err := verifyWithKey(key.Public, verify)
		if err == nil {
			return model.VerifyResult{
				Valid:    true,
				SignedBy: signedBy,
				UID:      key.Info.PrimaryUID,
				Email:    key.Info.Email,
			}
		}
		slog.Debug("signature does not match key", "fingerprint", key.Info.Fingerprint, "error", err)

		var signatureErr crypto.SignatureVerificationError
		switch {
		case !errors.As(err, &signatureErr):
		case signatureErr.Status == constants.SIGNATURE_FAILED:
			failure = errInvalidSignature
		case signatureErr.Status == constants.SIGNATURE_NO_VERIFIER && failure != errInvalidSignature:
			failure = errUnknownSigner
		}
	}
	return model.VerifyResult{Error: failure.Error()}
}

func verifyWithKey(key *crypto.Key, verify verifyFunc) (signedBy string, err error) {
	verifier, err := crypto.PGPWithProfile(profile.RFC4880()).Verify().VerificationKey(key).New()
	if err != nil {
		return "", fmt.Errorf("create verify handle: %w", err)
	}
	result, err := verify(verifier)
	if err != nil {
		return "", err
	}
	if err := result.SignatureError(); err != nil {
		return "", err
	}
	if len(result.Signatures) == 0 {
		return "", errNoSignature
	}
	if signer := result.Signatures[0].SignedBy; signer != nil {
		return signer.GetFingerprint(), nil
	}
	return key.GetFingerprint(), nil
}

// SignFile keeps text readable with a cleartext signature. That format cannot
// carry binary data, which gets a detached signature instead.
func SignFile(store *keystore.Store, inputPath, outputPath, fingerprint, passphrase string) model.SignResult {
	data, err := os.ReadFile(inputPath)
	if err != nil {
		return model.SignResult{Error: fmt.Errorf("read input: %w", err).Error()}
	}
	var result model.SignResult
	if utf8.Valid(data) {
		result = SignText(store, string(data), fingerprint, passphrase)
	} else {
		result = signDetached(store, data, fingerprint, passphrase)
	}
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
	if !strings.HasPrefix(string(data), "-----BEGIN PGP SIGNATURE") {
		return VerifyText(store, string(data))
	}

	signedPath := strings.TrimSuffix(inputPath, filepath.Ext(inputPath))
	signedData, err := os.ReadFile(signedPath)
	if err != nil {
		return model.VerifyResult{Error: fmt.Errorf("the signed file must be next to its signature: %w", err).Error()}
	}
	return verifyWithStore(store, func(verifier crypto.PGPVerify) (*crypto.VerifyResult, error) {
		return verifier.VerifyDetached(signedData, data, crypto.Armor)
	})
}
