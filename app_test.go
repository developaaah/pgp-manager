package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/ProtonMail/gopenpgp/v3/profile"
	"github.com/developaaah/pgp-manager/backend/cache"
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
				var request struct {
					Keytext string `json:"keytext"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}
				uploaded = request.Keytext
			}))
			defer server.Close()

			app := &App{ctx: context.Background()}
			app.store.Store(store)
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

func newTestApp(t *testing.T) *App {
	t.Helper()
	// Keeps the tests away from the GnuPG keyring of the developer.
	t.Setenv("PATH", t.TempDir())
	cfg := config.DefaultConfig()
	cfg.SetConfigPath(filepath.Join(t.TempDir(), "config.toml"))
	store, err := keystore.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{
		ctx:           t.Context(),
		cache:         cache.NewPassphraseCache(t.Context(), passphraseTTL(cfg)),
		frontendReady: make(chan struct{}),
	}
	app.cfg.Store(cfg)
	app.store.Store(store)
	return app
}

func newPublicKey(t *testing.T, name string) (armored, fingerprint string) {
	t.Helper()
	key, err := crypto.PGP().KeyGeneration().AddUserId(name, name+"@example.org").New().GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	armored, err = key.GetArmoredPublicKey()
	if err != nil {
		t.Fatal(err)
	}
	return armored, key.GetFingerprint()
}

func TestImportActionDoesNotImportWithoutConfirmation(t *testing.T) {
	app := newTestApp(t)
	armored, _ := newPublicKey(t, "mallory")

	app.runTextAction("import-key", armored)

	if keys := app.ListKeys(); len(keys) != 0 {
		t.Errorf("action imported %+v", keys)
	}
}

func TestImportFromKeyserverRejectsForeignKey(t *testing.T) {
	app := newTestApp(t)
	foreignKey, _ := newPublicKey(t, "mallory")
	_, requested := newPublicKey(t, "alice")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(foreignKey))
	}))
	defer server.Close()

	err := app.ImportFromKeyserver(requested, server.URL)

	if err == nil || !strings.Contains(err.Error(), keystore.ErrFingerprintMismatch.Error()) {
		t.Errorf("error = %v, want a fingerprint mismatch", err)
	}
	if keys := app.ListKeys(); len(keys) != 0 {
		t.Errorf("foreign key was imported: %+v", keys)
	}
}

func TestAddCustomKeyserverRequiresHTTPS(t *testing.T) {
	app := newTestApp(t)

	for _, rejected := range []string{"http://keys.example.org", "keys.example.org", "https://"} {
		if err := app.AddCustomKeyserver(rejected); err == nil {
			t.Errorf("%q was accepted", rejected)
		}
	}
	if err := app.AddCustomKeyserver("https://keys.example.org/"); err != nil {
		t.Error(err)
	}
	if got := app.GetConfig().CustomKeyservers; len(got) != 1 || got[0] != "https://keys.example.org" {
		t.Errorf("custom keyservers = %v", got)
	}
}

func TestSaveConfigKeepsDefaultKeysDirUnset(t *testing.T) {
	app := newTestApp(t)

	if err := app.SaveConfig(app.GetConfig()); err != nil {
		t.Fatal(err)
	}

	if got := app.cfg.Load().KeysDir; got != "" {
		t.Errorf("keys_dir = %q, want it unset", got)
	}
}

func TestSaveConfigAppliesImmediately(t *testing.T) {
	app := newTestApp(t)
	armored, _ := newPublicKey(t, "alice")
	if _, err := app.store.Load().Import(armored); err != nil {
		t.Fatal(err)
	}
	app.CachePassphrase("key", "secret")

	settings := app.GetConfig()
	settings.PassphraseCacheTTLMinutes = 0
	settings.KeysDir = filepath.Join(t.TempDir(), "keys")
	if err := app.SaveConfig(settings); err != nil {
		t.Fatal(err)
	}
	if app.HasCachedPassphrase("key") {
		t.Error("passphrase is still cached after choosing never")
	}
	if keys := app.ListKeys(); len(keys) != 0 {
		t.Errorf("keys of the previous directory are still listed: %+v", keys)
	}

	settings.KeysDir = ""
	if err := app.SaveConfig(settings); err != nil {
		t.Fatal(err)
	}
	if keys := app.ListKeys(); len(keys) != 1 {
		t.Errorf("got %d keys after returning to the default directory, want 1", len(keys))
	}
}

func TestSettingsCanChangeWhileInUse(t *testing.T) {
	app := newTestApp(t)
	stop := time.Now().Add(200 * time.Millisecond)

	var workers sync.WaitGroup
	for _, work := range []func(){
		func() {
			if err := app.SaveConfig(app.GetConfig()); err != nil {
				t.Error(err)
			}
		},
		func() { app.dispatchClipboard(publicKeyHeader) },
		func() { app.ListKeyservers() },
		func() { app.ListKeys() },
	} {
		workers.Go(func() {
			for time.Now().Before(stop) {
				work()
			}
		})
	}
	workers.Wait()
}
