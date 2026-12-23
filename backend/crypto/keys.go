package crypto

import (
	"fmt"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/developaaah/pgp-manager/backend/keystore"
)

// KeyLocked reports false for unreadable keys; the subsequent operation surfaces
// the real error.
func KeyLocked(ks *keystore.Store, fingerprint string) bool {
	armored, err := ks.GetArmored(fingerprint)
	if err != nil {
		return false
	}
	key, err := crypto.NewKeyFromArmored(armored)
	if err != nil {
		return false
	}
	locked, err := key.IsLocked()
	return err == nil && locked
}

func unlockedPrivateKey(ks *keystore.Store, fingerprint, passphrase string) (*crypto.Key, error) {
	armored, err := ks.GetArmored(fingerprint)
	if err != nil {
		return nil, err
	}
	key, err := crypto.NewKeyFromArmored(armored)
	if err != nil {
		return nil, fmt.Errorf("crypto: parse private key: %w", err)
	}
	locked, err := key.IsLocked()
	if err != nil {
		return nil, fmt.Errorf("crypto: inspect private key: %w", err)
	}
	if !locked {
		return key, nil
	}
	unlocked, err := key.Unlock([]byte(passphrase))
	if err != nil {
		return nil, fmt.Errorf("crypto: unlock private key: %w", err)
	}
	return unlocked, nil
}
