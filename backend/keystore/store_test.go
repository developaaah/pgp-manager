package keystore

import (
	"errors"
	"testing"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/developaaah/pgp-manager/backend/config"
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
