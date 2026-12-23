package main

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/developaaah/pgp-manager/backend/clipboard"
	"github.com/developaaah/pgp-manager/backend/config"
	bcrypto "github.com/developaaah/pgp-manager/backend/crypto"
	"github.com/developaaah/pgp-manager/backend/model"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	publicKeyHeader     = "-----BEGIN PGP PUBLIC KEY BLOCK-----"
	privateKeyHeader    = "-----BEGIN PGP PRIVATE KEY BLOCK-----"
	signedMessageHeader = "-----BEGIN PGP SIGNED MESSAGE-----"
	messageHeader       = "-----BEGIN PGP MESSAGE-----"
)

// Values mirror backend/tray.
const (
	clipKindNone    = 0
	clipKindText    = 1
	clipKindMessage = 2
	clipKindSigned  = 3
	clipKindKey     = 4
)

const (
	clipboardCounterInterval = 200 * time.Millisecond
	clipboardTextInterval    = 500 * time.Millisecond
)

func (a *App) ReadClipboard() (string, error) {
	return runtime.ClipboardGetText(a.ctx)
}

func (a *App) SetClipboardText(text string) {
	a.setClipboardSilent(text)
}

func (a *App) setClipboardSilent(text string) {
	a.clipMu.Lock()
	a.clipSuppress = strings.TrimSpace(text)
	a.clipMu.Unlock()
	if err := runtime.ClipboardSetText(a.ctx, text); err != nil {
		slog.Warn("write clipboard failed", "error", err)
	}
}

func (a *App) clipboardText() string {
	text, err := runtime.ClipboardGetText(a.ctx)
	if err != nil {
		slog.Warn("read clipboard failed", "error", err)
	}
	return text
}

func clipboardKind(trimmed string) int {
	switch {
	case trimmed == "":
		return clipKindNone
	case strings.HasPrefix(trimmed, publicKeyHeader),
		strings.HasPrefix(trimmed, privateKeyHeader):
		return clipKindKey
	case strings.HasPrefix(trimmed, signedMessageHeader):
		return clipKindSigned
	case strings.HasPrefix(trimmed, messageHeader):
		return clipKindMessage
	default:
		return clipKindText
	}
}

// watchClipboard reads the clipboard text only after the change counter moved,
// or on every tick where the OS has no counter (Linux).
func (a *App) watchClipboard(ctx context.Context) {
	interval := clipboardCounterInterval
	lastCount, counterSupported := clipboard.ChangeCount()
	if !counterSupported {
		interval = clipboardTextInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	last := ""
	if text, err := runtime.ClipboardGetText(a.ctx); err == nil {
		last = strings.TrimSpace(text)
	}
	trayUpdateClipboard(clipboardKind(last))

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		if counterSupported {
			c, _ := clipboard.ChangeCount()
			if c == lastCount {
				continue
			}
			lastCount = c
		}

		text, err := runtime.ClipboardGetText(a.ctx)
		if err != nil {
			continue
		}
		trimmed := strings.TrimSpace(text)
		if trimmed == last {
			continue
		}
		last = trimmed

		// Includes our own output: offering "Decrypt" on it is fine.
		trayUpdateClipboard(clipboardKind(trimmed))

		if trimmed == "" {
			continue
		}

		a.clipMu.Lock()
		suppressed := trimmed == a.clipSuppress
		a.clipMu.Unlock()
		if suppressed {
			continue
		}

		a.dispatchClipboard(trimmed)
	}
}

func (a *App) dispatchClipboard(trimmed string) {
	switch {
	case strings.HasPrefix(trimmed, publicKeyHeader):
		a.clipboardKeyDetected(trimmed, a.cfg.ClipDetectPublicKeys)
	case strings.HasPrefix(trimmed, privateKeyHeader):
		a.clipboardKeyDetected(trimmed, a.cfg.ClipDetectPrivateKeys)
	case strings.HasPrefix(trimmed, signedMessageHeader):
		if !a.cfg.ClipDetectSignatures {
			return
		}
		go a.verifyTextAction(trimmed)
	case strings.HasPrefix(trimmed, messageHeader):
		if !a.cfg.ClipDetectMessages {
			return
		}
		if bcrypto.FindDecryptionKey(a.store, trimmed) == "" {
			return
		}
		a.decryptTextRequest(trimmed)
	}
}

func (a *App) clipboardKeyDetected(armored, mode string) {
	offerImport := mode == config.ClipKeysAll ||
		mode == config.ClipKeysUnknown && a.containsUnknownKey(armored)
	if !offerImport {
		return
	}
	a.whenFrontendReady(func() {
		a.showMainWindow()
		runtime.EventsEmit(a.ctx, "clipboard-key-detected", armored)
	})
}

func (a *App) containsUnknownKey(armored string) bool {
	return slices.ContainsFunc(a.store.Preview(armored), func(key model.KeyInfo) bool {
		return !key.AlreadyExists
	})
}
