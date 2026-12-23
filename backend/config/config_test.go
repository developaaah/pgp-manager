package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadReturnsDefaultsAndNotExistForMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")

	cfg, err := Load(path)

	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error = %v, want fs.ErrNotExist", err)
	}
	want := DefaultConfig()
	want.SetConfigPath(path)
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("config = %+v, want %+v", cfg, want)
	}
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    func(*Config)
	}{
		{name: "empty file keeps defaults", content: "", want: func(*Config) {}},
		{
			name:    "disabled options override enabled defaults",
			content: "start_in_tray = false\nclip_detect_messages = false\nclip_detect_signatures = false\nauto_copy_results = false",
			want: func(c *Config) {
				c.StartInTray = false
				c.ClipDetectMessages = false
				c.ClipDetectSignatures = false
				c.AutoCopyResults = false
			},
		},
		{
			name:    "disabled passphrase cache stays disabled",
			content: "passphrase_cache_ttl_minutes = 0",
			want:    func(c *Config) { c.PassphraseCacheTTLMinutes = 0 },
		},
		{
			name:    "empty theme falls back to the default",
			content: `theme = ""`,
			want:    func(*Config) {},
		},
		{
			name:    "unknown key detection modes fall back to the default",
			content: "clip_detect_public_keys = \"bogus\"\nclip_detect_private_keys = \"off\"",
			want:    func(c *Config) { c.ClipDetectPrivateKeys = ClipKeysOff },
		},
		{
			name:    "legacy keyserver list is migrated without built-ins",
			content: `keyservers = ["https://keys.openpgp.org", "https://keys.example.org"]`,
			want:    func(c *Config) { c.CustomKeyservers = []string{"https://keys.example.org"} },
		},
		{
			name:    "legacy keyserver URL is migrated",
			content: `keyserver_url = "https://keys.example.org"`,
			want:    func(c *Config) { c.CustomKeyservers = []string{"https://keys.example.org"} },
		},
		{
			name:    "custom keyservers win over legacy fields",
			content: "custom_keyservers = [\"https://new.example.org\"]\nkeyservers = [\"https://old.example.org\"]",
			want:    func(c *Config) { c.CustomKeyservers = []string{"https://new.example.org"} },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfig(t, tt.content)
			want := DefaultConfig()
			want.SetConfigPath(path)
			tt.want(want)

			got, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("config = %+v, want %+v", got, want)
			}
		})
	}
}

func TestSaveRoundTripDropsLegacyFields(t *testing.T) {
	path := writeConfig(t, `keyservers = ["https://keys.example.org"]`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Theme = "light"
	cfg.StartInTray = false

	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	reloaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(reloaded, cfg) {
		t.Errorf("reloaded = %+v, want %+v", reloaded, cfg)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(saved)) {
		if strings.HasPrefix(line, "keyservers") || strings.HasPrefix(line, "keyserver_url") {
			t.Errorf("legacy field was written back: %s", line)
		}
	}
}
