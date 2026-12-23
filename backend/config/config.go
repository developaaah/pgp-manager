package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/BurntSushi/toml"
)

const (
	ClipKeysOff     = "off"
	ClipKeysUnknown = "unknown" // only keys not yet in the keystore
	ClipKeysAll     = "all"
)

type Config struct {
	KeysDir                   string   `toml:"keys_dir"`
	PassphraseCacheTTLMinutes int      `toml:"passphrase_cache_ttl_minutes"`
	Theme                     string   `toml:"theme"`
	CustomKeyservers          []string `toml:"custom_keyservers"`

	StartInTray bool `toml:"start_in_tray"`

	ClipDetectMessages    bool   `toml:"clip_detect_messages"`
	ClipDetectPublicKeys  string `toml:"clip_detect_public_keys"`
	ClipDetectPrivateKeys string `toml:"clip_detect_private_keys"`
	ClipDetectSignatures  bool   `toml:"clip_detect_signatures"`

	AutoCopyResults bool `toml:"auto_copy_results"`

	configPath string
}

// BuiltinKeyserverURLs are never stored as custom keyservers.
var BuiltinKeyserverURLs = []string{
	"https://keys.openpgp.org",
	"https://keyserver.ubuntu.com",
	"https://pgp.mit.edu",
	"https://keys.mailvelope.com",
	"https://pgp.circl.lu",
}

func DefaultConfig() *Config {
	return &Config{
		KeysDir:                   "",
		PassphraseCacheTTLMinutes: 15,
		Theme:                     "dark",
		CustomKeyservers:          []string{},
		StartInTray:               true,
		ClipDetectMessages:        true,
		ClipDetectPublicKeys:      ClipKeysUnknown,
		ClipDetectPrivateKeys:     ClipKeysUnknown,
		ClipDetectSignatures:      true,
		AutoCopyResults:           true,
	}
}

// ConfigDir also holds the keys by default, so the whole folder is portable.
func ConfigDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".pgp"), nil
}

func DefaultConfigPath() (string, error) {
	cfgDir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfgDir, "config.toml"), nil
}

// Load returns usable defaults together with the not-exist error when the file
// is missing; the caller decides whether to create it.
func Load(configPath string) (*Config, error) {
	cfg := DefaultConfig()

	if configPath == "" {
		var err error
		configPath, err = DefaultConfigPath()
		if err != nil {
			return nil, err
		}
	}

	file := struct {
		*Config
		LegacyKeyservers   []string `toml:"keyservers"`
		LegacyKeyserverURL string   `toml:"keyserver_url"`
	}{Config: cfg}

	cfg.configPath = configPath
	if _, err := toml.DecodeFile(configPath, &file); err != nil {
		if !os.IsNotExist(err) {
			return nil, err
		}
		return cfg, err
	}

	cfg.applyFallbacks()
	if len(cfg.CustomKeyservers) == 0 {
		legacyURLs := file.LegacyKeyservers
		if len(legacyURLs) == 0 && file.LegacyKeyserverURL != "" {
			legacyURLs = []string{file.LegacyKeyserverURL}
		}
		cfg.migrateKeyservers(legacyURLs)
	}
	return cfg, nil
}

func (c *Config) applyFallbacks() {
	defaults := DefaultConfig()
	if c.PassphraseCacheTTLMinutes == 0 {
		c.PassphraseCacheTTLMinutes = defaults.PassphraseCacheTTLMinutes
	}
	if c.Theme == "" {
		c.Theme = defaults.Theme
	}
	if !isClipKeysMode(c.ClipDetectPublicKeys) {
		c.ClipDetectPublicKeys = defaults.ClipDetectPublicKeys
	}
	if !isClipKeysMode(c.ClipDetectPrivateKeys) {
		c.ClipDetectPrivateKeys = defaults.ClipDetectPrivateKeys
	}
}

func (c *Config) migrateKeyservers(legacyURLs []string) {
	for _, legacyURL := range legacyURLs {
		if !slices.Contains(BuiltinKeyserverURLs, legacyURL) {
			c.CustomKeyservers = append(c.CustomKeyservers, legacyURL)
		}
	}
}

func isClipKeysMode(mode string) bool {
	return mode == ClipKeysOff || mode == ClipKeysUnknown || mode == ClipKeysAll
}

func (c *Config) Save() error {
	path := c.configPath
	if path == "" {
		var err error
		path, err = DefaultConfigPath()
		if err != nil {
			return err
		}
	}

	var encoded bytes.Buffer
	if err := toml.NewEncoder(&encoded).Encode(c); err != nil {
		return fmt.Errorf("config: encode: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, encoded.Bytes(), 0666)
}

func (c *Config) SetConfigPath(path string) {
	c.configPath = path
}

func (c *Config) Dir() (string, error) {
	if c.configPath != "" {
		return filepath.Dir(c.configPath), nil
	}
	return ConfigDir()
}
