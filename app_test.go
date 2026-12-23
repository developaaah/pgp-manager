package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/ProtonMail/gopenpgp/v3/profile"
	"github.com/developaaah/pgp-manager/backend/config"
	bcrypto "github.com/developaaah/pgp-manager/backend/crypto"
	"github.com/developaaah/pgp-manager/backend/keystore"
)

func TestPublishToKeyserverUploadsOnlyThePublicKey(t *testing.T) {
	tests := []struct {
		name       string
		passphrase string
	}{
		{name: "unprotected private key", passphrase: ""},
		{name: "passphrase-protected private key", passphrase: "secret"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, err := keystore.New(&config.Config{KeysDir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			pgpHandle := crypto.PGPWithProfile(profile.RFC4880())
			if err := bcrypto.GenerateKey(store, pgpHandle, "Alice", "alice@example.org", tt.passphrase, "ed25519", "0"); err != nil {
				t.Fatal(err)
			}
			keys, err := store.List()
			if err != nil {
				t.Fatal(err)
			}
			fingerprint := keys[0].Fingerprint

			var uploaded string
			server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				uploaded = r.FormValue("keytext")
			}))
			defer server.Close()

			app := &App{ctx: context.Background(), store: store}
			if err := app.PublishToKeyserver(fingerprint, server.URL); err != nil {
				t.Fatal(err)
			}

			uploadedKey, err := crypto.NewKeyFromArmored(uploaded)
			if err != nil {
				t.Fatalf("uploaded data is not a valid key: %v", err)
			}
			if uploadedKey.IsPrivate() {
				t.Error("private key material was uploaded to the keyserver")
			}
			if got := uploadedKey.GetFingerprint(); got != fingerprint {
				t.Errorf("uploaded fingerprint = %s, want %s", got, fingerprint)
			}
		})
	}
}
