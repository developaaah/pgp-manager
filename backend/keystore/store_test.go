package keystore

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/developaaah/pgp-manager/backend/config"
	"github.com/developaaah/pgp-manager/backend/gnupg/gnupgtest"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := New(&config.Config{KeysDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func newArmoredKey(t *testing.T, name string) (armored, fingerprint string) {
	t.Helper()
	key, err := crypto.PGP().KeyGeneration().AddUserId(name, name+"@example.org").New().GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	armored, err = key.Armor()
	if err != nil {
		t.Fatal(err)
	}
	return armored, key.GetFingerprint()
}

func TestImportRejectsExistingKey(t *testing.T) {
	store := newTestStore(t)
	armored, fingerprint := newArmoredKey(t, "alice")

	got, err := store.Import(armored)
	if err != nil || got != fingerprint {
		t.Fatalf("first import = %q, %v", got, err)
	}
	got, err = store.Import(armored)
	if !errors.Is(err, ErrAlreadyExists) || got != fingerprint {
		t.Errorf("second import = %q, %v, want %q, ErrAlreadyExists", got, err, fingerprint)
	}
}

func TestImportAllReportsExistingOnlyWhenNothingIsNew(t *testing.T) {
	store := newTestStore(t)
	alice, _ := newArmoredKey(t, "alice")
	bob, _ := newArmoredKey(t, "bob")

	if _, err := store.ImportAll(alice); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ImportAll(alice); !errors.Is(err, ErrAlreadyExists) {
		t.Errorf("only known keys: error = %v, want ErrAlreadyExists", err)
	}
	fingerprints, err := store.ImportAll(alice + "\n" + bob)
	if err != nil || len(fingerprints) != 2 {
		t.Errorf("mixed keys = %v, %v, want two fingerprints", fingerprints, err)
	}
}

func TestImportMultipleReportsEachKey(t *testing.T) {
	store := newTestStore(t)
	alice, aliceFingerprint := newArmoredKey(t, "alice")
	bob, bobFingerprint := newArmoredKey(t, "bob")
	if _, err := store.Import(alice); err != nil {
		t.Fatal(err)
	}

	entries := store.ImportMultiple(alice + "\n" + bob)

	if len(entries) != 2 {
		t.Fatalf("entries = %+v, want 2", entries)
	}
	if e := entries[0]; e.Fingerprint != aliceFingerprint || e.UID != "alice" || e.Error != "already exists" {
		t.Errorf("known key = %+v", e)
	}
	if e := entries[1]; e.Fingerprint != bobFingerprint || e.UID != "bob" || e.Error != "" {
		t.Errorf("new key = %+v", e)
	}
}

func TestListDescribesStoredKeys(t *testing.T) {
	store := newTestStore(t)
	armored, fingerprint := newArmoredKey(t, "alice")
	if _, err := store.Import(armored); err != nil {
		t.Fatal(err)
	}

	keys, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 {
		t.Fatalf("got %d keys, want 1", len(keys))
	}
	key := keys[0]
	if key.Fingerprint != fingerprint || key.PrimaryUID != "alice" || key.Email != "alice@example.org" ||
		!key.IsPrivate || key.Status != "valid" || key.CreatedAt == nil {
		t.Errorf("key = %+v", key)
	}
	if len(key.Subkeys) != 1 || len(key.Subkeys[0].Usage) != 1 || key.Subkeys[0].Usage[0] != "encrypt" {
		t.Errorf("subkeys = %+v, want one encryption subkey", key.Subkeys)
	}
}

func TestPrivateKeyReplacesItsPublicKey(t *testing.T) {
	private, fingerprint := newArmoredKey(t, "alice")
	key, err := crypto.NewKeyFromArmored(private)
	if err != nil {
		t.Fatal(err)
	}
	public, err := key.GetArmoredPublicKey()
	if err != nil {
		t.Fatal(err)
	}

	for name, importKey := range map[string]func(*Store, string) error{
		"Import":    func(s *Store, armored string) error { _, err := s.Import(armored); return err },
		"ImportAll": func(s *Store, armored string) error { _, err := s.ImportAll(armored); return err },
	} {
		t.Run(name, func(t *testing.T) {
			store := newTestStore(t)
			if err := importKey(store, public); err != nil {
				t.Fatal(err)
			}
			if preview := store.Preview(private); len(preview) != 1 || preview[0].AlreadyExists {
				t.Errorf("preview = %+v, want an importable key", preview)
			}
			if err := importKey(store, private); err != nil {
				t.Fatalf("private key was rejected: %v", err)
			}
			if err := importKey(store, public); !errors.Is(err, ErrAlreadyExists) {
				t.Errorf("public key after private key: error = %v", err)
			}
			keys, err := store.List()
			if err != nil {
				t.Fatal(err)
			}
			if len(keys) != 1 || keys[0].Fingerprint != fingerprint || !keys[0].IsPrivate {
				t.Errorf("keys = %+v, want the private key", keys[0])
			}
		})
	}
}

func TestPrimaryUserIDIsStable(t *testing.T) {
	key, err := crypto.PGP().KeyGeneration().
		AddUserId("first", "first@example.org").
		AddUserId("second", "second@example.org").
		AddUserId("third", "third@example.org").New().GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	armored, err := key.Armor()
	if err != nil {
		t.Fatal(err)
	}
	store := newTestStore(t)

	names := make(map[string]bool)
	for range 50 {
		names[store.Preview(armored)[0].PrimaryUID] = true
	}

	if len(names) != 1 {
		t.Errorf("user ID changes between calls: %v", names)
	}
}

func TestGnuPGKeys(t *testing.T) {
	aliceArmored, _ := newArmoredKey(t, "alice")
	alice, err := crypto.NewKeyFromArmored(aliceArmored)
	if err != nil {
		t.Fatal(err)
	}
	bobArmored, bobFingerprint := newArmoredKey(t, "bob")
	bob, err := crypto.NewKeyFromArmored(bobArmored)
	if err != nil {
		t.Fatal(err)
	}
	bobPublic, err := bob.ToPublic()
	if err != nil {
		t.Fatal(err)
	}
	gnupgtest.Install(t, "", alice, bobPublic)
	cfg := config.DefaultConfig()
	cfg.SetConfigPath(filepath.Join(t.TempDir(), "config.toml"))
	store, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}

	keys, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	private := make(map[string]bool)
	for _, key := range keys {
		private[key.PrimaryUID] = key.IsPrivate
	}
	if want := map[string]bool{"alice": true, "bob": false}; !maps.Equal(private, want) {
		t.Errorf("listed keys (private?) = %v, want %v", private, want)
	}
	if err := store.Delete(bobFingerprint); err == nil {
		t.Error("deleting a GnuPG key reports success")
	}
}

func TestDefaultDirectoryKeepsGnuPGWhenConfiguredExplicitly(t *testing.T) {
	aliceArmored, _ := newArmoredKey(t, "alice")
	alice, err := crypto.NewKeyFromArmored(aliceArmored)
	if err != nil {
		t.Fatal(err)
	}
	gnupgtest.Install(t, "", alice)
	dir := t.TempDir()
	cfg := config.DefaultConfig()
	cfg.SetConfigPath(filepath.Join(dir, "config.toml"))
	cfg.KeysDir = dir

	store, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if keys, err := store.List(); err != nil || len(keys) != 1 {
		t.Errorf("keys = %v, %v, want the GnuPG key", keys, err)
	}
}

func TestImportMatchingRejectsOtherKeys(t *testing.T) {
	alice, aliceFingerprint := newArmoredKey(t, "alice")
	mallory, malloryFingerprint := newArmoredKey(t, "mallory")
	key, err := crypto.NewKeyFromArmored(alice)
	if err != nil {
		t.Fatal(err)
	}
	subkeyFingerprint := describe(key).Subkeys[0].Fingerprint

	tests := []struct {
		name    string
		armored string
		keyID   string
		want    error
	}{
		{name: "fingerprint", armored: alice, keyID: strings.ToUpper(aliceFingerprint)},
		{name: "long key ID", armored: alice, keyID: "0x" + aliceFingerprint[24:]},
		{name: "subkey", armored: alice, keyID: subkeyFingerprint},
		{name: "additional foreign key", armored: mallory + "\n" + alice, keyID: aliceFingerprint},
		{name: "foreign key", armored: mallory, keyID: aliceFingerprint, want: ErrFingerprintMismatch},
		{name: "short key ID", armored: alice, keyID: aliceFingerprint[32:], want: ErrFingerprintMismatch},
		{name: "no key ID", armored: alice, keyID: "", want: ErrFingerprintMismatch},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newTestStore(t)

			if _, err := store.ImportMatching(tt.armored, tt.keyID); !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if _, err := store.GetArmored(malloryFingerprint); err == nil {
				t.Error("foreign key was imported")
			}
			if _, err := store.GetArmored(aliceFingerprint); (err == nil) != (tt.want == nil) {
				t.Errorf("reading the requested key: %v", err)
			}
		})
	}
}

func TestOverwriteReplacesKeyWithoutLeftovers(t *testing.T) {
	store := newTestStore(t)
	armored, fingerprint := newArmoredKey(t, "alice")
	if _, err := store.Import(armored); err != nil {
		t.Fatal(err)
	}

	if _, err := store.Overwrite(armored); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(store.dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != fingerprint+".asc" {
		t.Errorf("files = %v, want only the key", entries)
	}
	info, err := entries[0].Info()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Errorf("permissions = %v, want 0600", info.Mode().Perm())
	}
}
