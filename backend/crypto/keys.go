package crypto

import (
	"errors"
	"fmt"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/developaaah/pgp-manager/backend/keystore"
)

// KeyLocked reports false for unreadable keys; the subsequent operation surfaces
// the real error. GnuPG does not tell, so its keys count as locked.
func KeyLocked(ks *keystore.Store, fingerprint string) bool {
	armored, err := ks.GetArmored(fingerprint)
	if errors.Is(err, keystore.ErrManagedByGnuPG) {
		return true
	}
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
	key, err := ks.PrivateKey(fingerprint, passphrase)
	if err != nil {
		return nil, err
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
