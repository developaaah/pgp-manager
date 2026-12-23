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
	keyservers := make([]model.KeyserverEntry, 0, len(config.BuiltinKeyserverURLs)+len(a.cfg.CustomKeyservers))
	for _, builtinURL := range config.BuiltinKeyserverURLs {
		label := strings.TrimPrefix(builtinURL, "https://")
		keyservers = append(keyservers, model.KeyserverEntry{Label: label, URL: builtinURL, BuiltIn: true})
	}
	for _, customURL := range a.cfg.CustomKeyservers {
		keyservers = append(keyservers, model.KeyserverEntry{Label: customURL, URL: customURL})
	}
	return keyservers
}

func (a *App) AddCustomKeyserver(rawURL string) error {
	rawURL = strings.TrimRight(strings.TrimSpace(rawURL), "/")
	if rawURL == "" {
		return fmt.Errorf("URL cannot be empty")
	}
	if _, err := url.Parse(rawURL); err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if slices.Contains(a.cfg.CustomKeyservers, rawURL) {
		return errors.New("keyserver already in list")
	}
	if slices.Contains(config.BuiltinKeyserverURLs, rawURL) {
		return errors.New("already a built-in keyserver")
	}
	a.cfg.CustomKeyservers = append(a.cfg.CustomKeyservers, rawURL)
	return a.cfg.Save()
}

func (a *App) RemoveCustomKeyserver(rawURL string) error {
	a.cfg.CustomKeyservers = slices.DeleteFunc(slices.Clone(a.cfg.CustomKeyservers), func(customURL string) bool {
		return customURL == rawURL
	})
	return a.cfg.Save()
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

func (a *App) ImportFromKeyserver(identifier, serverURL string) error {
	servers := []string{serverURL}
	if serverURL == "" {
		servers = a.allKeyserverURLs()
	}

	var lastErr error
	for _, srv := range servers {
		armored, err := keyserver.FetchKey(a.ctx, srv, identifier)
		if err != nil {
			lastErr = err
			continue
		}
		if _, err := a.store.ImportAll(armored); err != nil && !errors.Is(err, keystore.ErrAlreadyExists) {
			lastErr = err
			continue
		}
		runtime.EventsEmit(a.ctx, "refresh-keys")
		return nil
	}
	if lastErr != nil {
		return fmt.Errorf("key not found: %s", keyserver.UserMessage(lastErr))
	}
	return fmt.Errorf("key not found on any keyserver")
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
	return slices.Concat(config.BuiltinKeyserverURLs, a.cfg.CustomKeyservers)
}
