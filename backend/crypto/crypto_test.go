package crypto

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/ProtonMail/gopenpgp/v3/profile"
	"github.com/developaaah/pgp-manager/backend/config"
	"github.com/developaaah/pgp-manager/backend/keystore"
)

const testPassphrase = "secret"

func newStoreWithKey(t *testing.T) (store *keystore.Store, fingerprint string) {
	t.Helper()
	store, err := keystore.New(&config.Config{KeysDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	pgpHandle := crypto.PGPWithProfile(profile.RFC4880())
	if err := GenerateKey(store, pgpHandle, "Alice", "alice@example.org", testPassphrase, "ed25519", "0"); err != nil {
		t.Fatal(err)
	}
	keys, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	return store, keys[0].Fingerprint
}

func TestTextRoundTrip(t *testing.T) {
	store, fingerprint := newStoreWithKey(t)

	encrypted := EncryptText(store, "hello", []string{fingerprint}, fingerprint, testPassphrase)
	if encrypted.Error != "" {
		t.Fatal(encrypted.Error)
	}
	if got := FindDecryptionKey(store, encrypted.Armored); got != fingerprint {
		t.Errorf("decryption key = %q, want %q", got, fingerprint)
	}
	decrypted := DecryptText(store, encrypted.Armored, fingerprint, testPassphrase, false)
	if decrypted.Error != "" || decrypted.Plaintext != "hello" {
		t.Errorf("decrypted = %+v", decrypted)
	}
}

func TestWrongPassphraseIsReported(t *testing.T) {
	store, fingerprint := newStoreWithKey(t)
	recipients := []string{fingerprint}
	encrypted := EncryptText(store, "hello", recipients, "", "")

	if r := EncryptText(store, "hello", recipients, fingerprint, "wrong"); r.Error == "" || r.Armored != "" {
		t.Errorf("signing while encrypting = %+v", r)
	}
	if r := DecryptText(store, encrypted.Armored, fingerprint, "wrong", false); r.Error == "" || r.Plaintext != "" {
		t.Errorf("decrypting = %+v", r)
	}
	if r := SignText(store, "hello", fingerprint, "wrong"); r.Error == "" || r.Armored != "" {
		t.Errorf("signing = %+v", r)
	}
}

func TestFileRoundTrip(t *testing.T) {
	store, fingerprint := newStoreWithKey(t)
	inputPath := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(inputPath, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}

	encrypted := EncryptFile(store, inputPath, []string{fingerprint}, "")
	if encrypted.Error != "" || encrypted.OutputPath != inputPath+".pgp" {
		t.Fatalf("encrypted = %+v", encrypted)
	}
	if err := os.Remove(inputPath); err != nil {
		t.Fatal(err)
	}
	decrypted := DecryptFile(store, encrypted.OutputPath, fingerprint, testPassphrase)
	if decrypted.Error != "" || decrypted.OutputPath != inputPath {
		t.Fatalf("decrypted = %+v", decrypted)
	}
	if content, err := os.ReadFile(inputPath); err != nil || string(content) != "hello" {
		t.Errorf("content = %q, %v", content, err)
	}
}

func TestVerifyText(t *testing.T) {
	store, fingerprint := newStoreWithKey(t)
	cleartext := SignText(store, "hello", fingerprint, testPassphrase)
	if cleartext.Error != "" {
		t.Fatal(cleartext.Error)
	}

	tests := []struct {
		name   string
		signed string
		valid  bool
	}{
		{name: "cleartext signature", signed: cleartext.Armored, valid: true},
		{name: "inline signature", signed: signInline(t, store, fingerprint), valid: true},
		{name: "tampered text", signed: strings.Replace(cleartext.Armored, "hello", "bye", 1), valid: false},
		{name: "unsigned text", signed: "hello", valid: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := VerifyText(store, tt.signed)

			if result.Valid != tt.valid {
				t.Fatalf("result = %+v, want valid = %v", result, tt.valid)
			}
			if tt.valid && (result.SignedBy != fingerprint || result.UID != "Alice" || result.Email != "alice@example.org") {
				t.Errorf("signer = %+v", result)
			}
			if !tt.valid && result.Error == "" {
				t.Error("invalid signature carries no error message")
			}
		})
	}
}

func signInline(t *testing.T, store *keystore.Store, fingerprint string) string {
	t.Helper()
	armored, err := store.GetArmored(fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	key, err := crypto.NewPrivateKeyFromArmored(armored, []byte(testPassphrase))
	if err != nil {
		t.Fatal(err)
	}
	signer, err := crypto.PGPWithProfile(profile.RFC4880()).Sign().SigningKey(key).New()
	if err != nil {
		t.Fatal(err)
	}
	signed, err := signer.Sign([]byte("hello"), crypto.Armor)
	if err != nil {
		t.Fatal(err)
	}
	return string(signed)
}
