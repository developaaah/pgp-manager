package crypto

import (
	"fmt"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/developaaah/pgp-manager/backend/keystore"
)

// resolveRecipients fails if any key is missing: silently encrypting to fewer
// recipients than requested must never happen.
func resolveRecipients(ks *keystore.Store, fingerprints []string) ([]*crypto.Key, error) {
	if len(fingerprints) == 0 {
		return nil, fmt.Errorf("crypto: no recipients")
	}
	recipients := make([]*crypto.Key, 0, len(fingerprints))
	for _, fp := range fingerprints {
		key, err := ks.PublicKey(fp)
		if err != nil {
			return nil, fmt.Errorf("crypto: recipient key %s: %w", fp, err)
		}
		recipients = append(recipients, key)
	}
	return recipients, nil
}
