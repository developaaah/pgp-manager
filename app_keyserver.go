package main

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/developaaah/pgp-manager/backend/config"
	"github.com/developaaah/pgp-manager/backend/keyserver"
	"github.com/developaaah/pgp-manager/backend/keystore"
	"github.com/developaaah/pgp-manager/backend/model"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) ListKeyservers() []model.KeyserverEntry {
	customURLs := a.cfg.Load().CustomKeyservers
	keyservers := make([]model.KeyserverEntry, 0, len(config.BuiltinKeyserverURLs)+len(customURLs))
	for _, builtinURL := range config.BuiltinKeyserverURLs {
		label := strings.TrimPrefix(builtinURL, "https://")
		keyservers = append(keyservers, model.KeyserverEntry{Label: label, URL: builtinURL, BuiltIn: true})
	}
	for _, customURL := range customURLs {
		keyservers = append(keyservers, model.KeyserverEntry{Label: customURL, URL: customURL})
	}
	return keyservers
}

func (a *App) AddCustomKeyserver(rawURL string) error {
	rawURL = strings.TrimRight(strings.TrimSpace(rawURL), "/")
	if rawURL == "" {
		return fmt.Errorf("URL cannot be empty")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if parsed.Scheme != "https" || parsed.Host == "" {
		return errors.New("the keyserver URL must start with https://")
	}
	if slices.Contains(config.BuiltinKeyserverURLs, rawURL) {
		return errors.New("already a built-in keyserver")
	}
	return a.updateConfig(func(cfg *config.Config) error {
		if slices.Contains(cfg.CustomKeyservers, rawURL) {
			return errors.New("keyserver already in list")
		}
		cfg.CustomKeyservers = append(slices.Clone(cfg.CustomKeyservers), rawURL)
		return nil
	})
}

func (a *App) RemoveCustomKeyserver(rawURL string) error {
	return a.updateConfig(func(cfg *config.Config) error {
		cfg.CustomKeyservers = slices.DeleteFunc(slices.Clone(cfg.CustomKeyservers), func(customURL string) bool {
			return customURL == rawURL
		})
		return nil
	})
}

// StartKeyserverSearch answers with a "keyserver:results" or "keyserver:error"
// event. An empty serverURL searches all servers.
func (a *App) StartKeyserverSearch(query, serverURL string) {
	go func() {
		results, err := a.searchKeyservers(query, serverURL)
		if err != nil {
			runtime.EventsEmit(a.ctx, "keyserver:error", keyserver.UserMessage(err))
			return
		}
		if results == nil {
			results = []model.KeyserverResult{}
		}
		runtime.EventsEmit(a.ctx, "keyserver:results", results)
	}()
}

func (a *App) searchKeyservers(query, serverURL string) ([]model.KeyserverResult, error) {
	if serverURL == "" {
		return keyserver.SearchAll(a.ctx, a.allKeyserverURLs(), query)
	}
	return keyserver.SearchKeyserver(a.ctx, serverURL, query)
}

func (a *App) ImportFromKeyserver(fingerprint, serverURL string) error {
	servers := []string{serverURL}
	if serverURL == "" {
		servers = a.allKeyserverURLs()
	}

	var lastErr error
	for _, server := range servers {
		armored, err := keyserver.FetchKey(a.ctx, server, fingerprint)
		if err != nil {
			lastErr = errors.New(keyserver.UserMessage(err))
			continue
		}
		if _, err := a.store.Load().ImportMatching(armored, fingerprint); err != nil && !errors.Is(err, keystore.ErrAlreadyExists) {
			lastErr = err
			continue
		}
		runtime.EventsEmit(a.ctx, "refresh-keys")
		return nil
	}
	return fmt.Errorf("import failed: %w", lastErr)
}

func (a *App) PublishToKeyserver(fingerprint, serverURL string) error {
	if serverURL == "" {
		return fmt.Errorf("please select a specific keyserver to publish to")
	}
	publicKey, err := a.GetPublicKey(fingerprint)
	if err != nil {
		return fmt.Errorf("export failed: %w", err)
	}
	if err := keyserver.PublishKey(a.ctx, serverURL, publicKey); err != nil {
		return fmt.Errorf("keyserver publish failed: %w", err)
	}
	return nil
}

func (a *App) allKeyserverURLs() []string {
	return slices.Concat(config.BuiltinKeyserverURLs, a.cfg.Load().CustomKeyservers)
}
