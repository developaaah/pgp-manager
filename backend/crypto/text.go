package crypto

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	openpgp "github.com/ProtonMail/go-crypto/openpgp/v2"
	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/ProtonMail/gopenpgp/v3/profile"
	"github.com/developaaah/pgp-manager/backend/keystore"
	"github.com/developaaah/pgp-manager/backend/model"
)

func EncryptText(ks *keystore.Store, plaintext string, recipientFingerprints []string, signingFingerprint, signingPassphrase string) model.EncryptResult {
	pgpHandle := crypto.PGPWithProfile(profile.RFC4880())

	recipients, err := resolveRecipients(ks, recipientFingerprints)
	if err != nil {
		return model.EncryptResult{Error: err.Error()}
	}

	encBuilder := pgpHandle.Encryption()
	for _, k := range recipients {
		encBuilder = encBuilder.Recipient(k)
	}
	if signingFingerprint != "" {
		signingKey, err := unlockedPrivateKey(ks, signingFingerprint, signingPassphrase)
		if err != nil {
			return model.EncryptResult{Error: fmt.Errorf("signing key: %w", err).Error()}
		}
		encBuilder = encBuilder.SigningKey(signingKey)
	}

	encHandle, err := encBuilder.New()
	if err != nil {
		return model.EncryptResult{Error: fmt.Errorf("create encryptor: %w", err).Error()}
	}

	msg, err := encHandle.Encrypt([]byte(plaintext))
	if err != nil {
		return model.EncryptResult{Error: fmt.Errorf("encrypt: %w", err).Error()}
	}

	armoredMsg, err := msg.Armor()
	if err != nil {
		return model.EncryptResult{Error: fmt.Errorf("armor: %w", err).Error()}
	}

	return model.EncryptResult{Armored: armoredMsg}
}

func DecryptText(ks *keystore.Store, armored, fingerprint, passphrase string, signed bool) model.DecryptResult {
	privKey, err := unlockedPrivateKey(ks, fingerprint, passphrase)
	if err != nil {
		return model.DecryptResult{Error: err.Error()}
	}

	pgpHandle := crypto.PGPWithProfile(profile.RFC4880())
	decHandle, err := pgpHandle.Decryption().DecryptionKey(privKey).New()
	if err != nil {
		return model.DecryptResult{Error: fmt.Errorf("create decryptor: %w", err).Error()}
	}

	result, err := decHandle.Decrypt([]byte(armored), crypto.Armor)
	if err != nil {
		return model.DecryptResult{Error: fmt.Errorf("decrypt: %w", err).Error()}
	}

	var signedBy string
	if signed && len(result.Signatures) > 0 && result.Signatures[0].SignedBy != nil {
		signedBy = result.Signatures[0].SignedBy.GetFingerprint()
	}

	return model.DecryptResult{Plaintext: result.String(), SignedBy: signedBy}
}

func FindDecryptionKey(ks *keystore.Store, armoredMsg string) string {
	block, err := armor.Decode(strings.NewReader(armoredMsg))
	if err != nil {
		return ""
	}
	return matchByKeyIDs(ks, extractKeyIDs(block.Body))
}

func FindDecryptionKeyFromFile(ks *keystore.Store, filePath string) string {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}
	if block, err := armor.Decode(bytes.NewReader(data)); err == nil {
		if fp := matchByKeyIDs(ks, extractKeyIDs(block.Body)); fp != "" {
			return fp
		}
	}
	return matchByKeyIDs(ks, extractKeyIDs(bytes.NewReader(data)))
}

func extractKeyIDs(r io.Reader) []uint64 {
	pr := packet.NewReader(r)
	var ids []uint64
	for {
		p, err := pr.Next()
		if err != nil {
			break
		}
		if ek, ok := p.(*packet.EncryptedKey); ok && ek.KeyId != 0 {
			ids = append(ids, ek.KeyId)
		}
	}
	return ids
}

func matchByKeyIDs(ks *keystore.Store, keyIDs []uint64) string {
	if len(keyIDs) == 0 {
		return ""
	}
	keys, err := ks.Keys()
	if err != nil {
		slog.Error("find decryption key failed", "error", err)
		return ""
	}
	for _, key := range keys {
		if key.Info.IsPrivate && hasAnyKeyID(key.Public.GetEntity(), keyIDs) {
			return key.Info.Fingerprint
		}
	}
	return ""
}

func hasAnyKeyID(entity *openpgp.Entity, keyIDs []uint64) bool {
	return slices.Contains(keyIDs, entity.PrimaryKey.KeyId) ||
		slices.ContainsFunc(entity.Subkeys, func(subkey openpgp.Subkey) bool {
			return slices.Contains(keyIDs, subkey.PublicKey.KeyId)
		})
}
