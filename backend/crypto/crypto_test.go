package crypto

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/ProtonMail/gopenpgp/v3/profile"
	"github.com/developaaah/pgp-manager/backend/config"
	"github.com/developaaah/pgp-manager/backend/gnupg/gnupgtest"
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

func TestDecryptFileKeepsExistingFiles(t *testing.T) {
	store, fingerprint := newStoreWithKey(t)
	inputPath := filepath.Join(t.TempDir(), "note.txt")
	writeTestFile(t, inputPath, "encrypted version")
	encrypted := EncryptFile(store, inputPath, []string{fingerprint}, "")
	writeTestFile(t, inputPath, "edited later")

	for _, name := range []string{"note (1).txt", "note (2).txt"} {
		decrypted := DecryptFile(store, encrypted.OutputPath, fingerprint, testPassphrase)
		if want := filepath.Join(filepath.Dir(inputPath), name); decrypted.Error != "" || decrypted.OutputPath != want {
			t.Fatalf("decrypted = %+v, want %s", decrypted, want)
		}
		if got := readTestFile(t, decrypted.OutputPath); got != "encrypted version" {
			t.Errorf("decrypted content = %q", got)
		}
	}
	if got := readTestFile(t, inputPath); got != "edited later" {
		t.Errorf("existing file was changed to %q", got)
	}
}

func TestSignFileUsesDetachedSignatureForBinaryFiles(t *testing.T) {
	store, fingerprint := newStoreWithKey(t)
	inputPath := filepath.Join(t.TempDir(), "image.png")
	writeTestFile(t, inputPath, "\x89PNG\xff\xfe\x00")

	signed := SignFile(store, inputPath, "", fingerprint, testPassphrase)
	if signed.Error != "" || signed.OutputPath != inputPath+".asc" {
		t.Fatalf("signed = %+v", signed)
	}
	if !strings.HasPrefix(signed.Armored, "-----BEGIN PGP SIGNATURE-----") {
		t.Errorf("signature = %q", signed.Armored)
	}
	if result := VerifyFile(store, signed.OutputPath); !result.Valid || result.SignedBy != fingerprint {
		t.Errorf("untouched file = %+v", result)
	}
	writeTestFile(t, inputPath, "\x89PNG\xff\xfe\x01")
	if result := VerifyFile(store, signed.OutputPath); result.Valid || result.Error != errInvalidSignature.Error() {
		t.Errorf("changed file = %+v", result)
	}
	if err := os.Remove(inputPath); err != nil {
		t.Fatal(err)
	}
	if result := VerifyFile(store, signed.OutputPath); result.Valid || result.Error == "" {
		t.Errorf("missing file = %+v", result)
	}
}

func TestVerifyTextExplainsFailure(t *testing.T) {
	store, fingerprint := newStoreWithKey(t)
	strangerStore, strangerFingerprint := newStoreWithKey(t)
	signed := SignText(store, "hello", fingerprint, testPassphrase).Armored
	signedByStranger := SignText(strangerStore, "hello", strangerFingerprint, testPassphrase).Armored

	tests := []struct {
		name   string
		signed string
		want   error
	}{
		{name: "tampered text", signed: strings.Replace(signed, "hello", "bye", 1), want: errInvalidSignature},
		{name: "unknown signer", signed: signedByStranger, want: errUnknownSigner},
		{name: "no signature", signed: "hello", want: errNoSignature},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if result := VerifyText(store, tt.signed); result.Valid || result.Error != tt.want.Error() {
				t.Errorf("result = %+v, want %q", result, tt.want)
			}
		})
	}
}

func TestGnuPGKeysAreUsable(t *testing.T) {
	alice := generateKey(t, "alice")
	bob := generateKey(t, "bob")
	gnupgtest.Install(t, testPassphrase, alice, bob)
	cfg := config.DefaultConfig()
	cfg.SetConfigPath(filepath.Join(t.TempDir(), "config.toml"))
	store, err := keystore.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := bob.GetFingerprint()

	if !KeyLocked(store, fingerprint) {
		t.Error("protected key is reported as unlocked")
	}
	encrypted := EncryptText(store, "hello", []string{fingerprint}, "", "")
	if encrypted.Error != "" {
		t.Fatal(encrypted.Error)
	}
	if got := FindDecryptionKey(store, encrypted.Armored); got != fingerprint {
		t.Errorf("decryption key = %q, want %q", got, fingerprint)
	}
	if r := DecryptText(store, encrypted.Armored, fingerprint, testPassphrase, false); r.Plaintext != "hello" {
		t.Errorf("decrypted = %+v", r)
	}
	if r := DecryptText(store, encrypted.Armored, fingerprint, "wrong", false); r.Error == "" {
		t.Error("wrong passphrase was accepted")
	}
	signed := SignText(store, "hello", fingerprint, testPassphrase)
	if r := VerifyText(store, signed.Armored); !r.Valid || r.SignedBy != fingerprint {
		t.Errorf("verified = %+v (signing error %q)", r, signed.Error)
	}
}

func generateKey(t *testing.T, name string) *crypto.Key {
	t.Helper()
	pgpHandle := crypto.PGPWithProfile(profile.RFC4880())
	key, err := pgpHandle.KeyGeneration().
		OverrideProfileAlgorithm(crypto.KeyGenerationCurve25519Legacy).
		AddUserId(name, name+"@example.org").New().GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	key, err = pgpHandle.LockKey(key, []byte(testPassphrase))
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
