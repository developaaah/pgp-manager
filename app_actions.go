package main

import (
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"

	bcrypto "github.com/developaaah/pgp-manager/backend/crypto"
	"github.com/developaaah/pgp-manager/backend/keystore"
	"github.com/developaaah/pgp-manager/backend/model"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const maxActionFileSize = 10 << 20

const encryptBatchDelay = 400 * time.Millisecond

func (a *App) handleSecondInstance(data options.SecondInstanceData) {
	if a.handleContextArgs(data.Args) {
		return
	}
	a.showMainWindow()
}

// handleContextArgs accepts "--context <action> <path>..." or a pgp-manager://
// URL and reports whether an action was dispatched.
func (a *App) handleContextArgs(args []string) bool {
	for i, arg := range args {
		if arg == "--context" && i+1 < len(args) {
			action := args[i+1]
			paths := args[i+2:]
			if len(paths) == 0 {
				return false
			}
			go a.runFileAction(action, paths)
			return true
		}
		if strings.HasPrefix(arg, "pgp-manager://") {
			a.handleActionRequest(arg)
			return true
		}
	}
	return false
}

func (a *App) handleActionRequest(rawURL string) {
	u, err := url.Parse(rawURL)
	if err != nil {
		slog.Error("context action: invalid URL", "url", rawURL, "error", err)
		return
	}
	if u.Scheme != "pgp-manager" {
		return
	}
	action := u.Host
	params := u.Query()

	// The dispatcher may run on the main thread, and actions can block on the
	// passphrase prompt.
	switch action {
	case "import-key":
		text, err := textFromParams(params)
		if err != nil {
			slog.Debug("context action: no key in URL, using clipboard", "error", err)
		}
		go a.importKeyAction(text)
	case "decrypt-clipboard":
		go a.decryptToWindow("")
	case "decrypt-text", "encrypt-text", "sign-text", "verify-text":
		text, err := textFromParams(params)
		if err != nil {
			a.emitActionResult(model.ActionResult{Action: action, Error: err.Error()})
			return
		}
		go a.runTextAction(action, text)
	default:
		slog.Warn("context action: unknown action", "action", action)
	}
}

func textFromParams(params url.Values) (string, error) {
	if enc := params.Get("text"); enc != "" {
		b, err := decodeBase64Loose(enc)
		if err != nil {
			return "", fmt.Errorf("invalid text encoding: %w", err)
		}
		return string(b), nil
	}
	if file := params.Get("file"); file != "" {
		info, err := os.Stat(file)
		if err != nil {
			return "", fmt.Errorf("read file: %w", err)
		}
		if info.Size() > maxActionFileSize {
			return "", fmt.Errorf("file too large for a text action (max 10 MB)")
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("read file: %w", err)
		}
		return string(b), nil
	}
	return "", fmt.Errorf("no text or file provided")
}

// decodeBase64Loose accepts every base64 flavour. A literal '+' arrives as a
// space because Go's query parser decodes it.
func decodeBase64Loose(enc string) ([]byte, error) {
	enc = strings.TrimSpace(enc)
	if b, err := base64.URLEncoding.DecodeString(enc); err == nil {
		return b, nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(enc); err == nil {
		return b, nil
	}
	std := strings.ReplaceAll(enc, " ", "+")
	if b, err := base64.StdEncoding.DecodeString(std); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(std)
}

func (a *App) handleTrayAction(action string) {
	switch {
	case action == "quit":
		a.quit()
		return
	case action == "open", a.store == nil: // first-run setup not completed yet
		a.showMainWindow()
		return
	}
	// A blocking passphrase prompt must never stall the tray's event handling.
	go a.runClipboardAction(action)
}

func (a *App) runClipboardAction(action string) {
	switch action {
	case "encrypt-clipboard":
		a.encryptTextRequest(a.clipboardText())
	case "decrypt-clipboard":
		a.decryptTextRequest(a.clipboardText())
	case "sign-clipboard":
		a.signTextRequest(a.clipboardText())
	case "verify-clipboard":
		a.verifyTextAction(a.clipboardText())
	case "import-clipboard":
		a.importKeyAction("")
	default:
		slog.Warn("tray: unknown action", "action", action)
	}
}

func (a *App) runTextAction(action, text string) {
	if a.store == nil { // first-run setup not completed yet
		a.showMainWindow()
		return
	}
	switch action {
	case "import-key":
		a.importKeyAction(text)
	case "encrypt-text":
		a.encryptTextRequest(text)
	case "decrypt-text":
		a.decryptTextRequest(text)
	case "sign-text":
		a.signTextRequest(text)
	case "verify-text":
		a.verifyTextAction(text)
	default:
		slog.Warn("text action: unknown action", "action", action)
	}
}

func (a *App) runFileAction(action string, paths []string) {
	if a.store == nil { // first-run setup not completed yet
		a.showMainWindow()
		return
	}
	if len(paths) == 0 {
		return
	}
	if action == "encrypt-file" {
		// Only Windows Explorer starts one process per selected file.
		if goruntime.GOOS == "windows" {
			a.queueEncryptFiles(paths)
		} else {
			a.encryptFilesRequest(paths)
		}
		return
	}
	for _, path := range paths {
		a.runSingleFileAction(action, path)
	}
}

// queueEncryptFiles merges the requests of the Explorer processes into one.
func (a *App) queueEncryptFiles(paths []string) {
	a.encryptBatchMu.Lock()
	defer a.encryptBatchMu.Unlock()
	a.encryptBatch = append(a.encryptBatch, paths...)
	if a.encryptBatchTimer != nil {
		a.encryptBatchTimer.Stop()
	}
	a.encryptBatchTimer = time.AfterFunc(encryptBatchDelay, func() {
		a.encryptBatchMu.Lock()
		batch := a.encryptBatch
		a.encryptBatch = nil
		a.encryptBatchMu.Unlock()
		if len(batch) > 0 {
			a.encryptFilesRequest(batch)
		}
	})
}

func (a *App) runSingleFileAction(action, path string) {
	switch action {
	case "decrypt-file":
		a.decryptFileAction(path)
	case "sign-file":
		a.signFileAction(path)
	case "verify-file":
		a.verifyFileAction(path)
	default:
		slog.Warn("file action: unknown action", "action", action)
	}
}

func (a *App) decryptFileAction(path string) {
	fp := bcrypto.FindDecryptionKeyFromFile(a.store, path)
	passphrase := ""
	if fp != "" {
		var ok bool
		passphrase, ok = a.passphraseFor(fp)
		if !ok {
			return
		}
	}
	r := bcrypto.DecryptFile(a.store, path, fp, passphrase)
	if r.Error != "" {
		a.emitActionResult(model.ActionResult{Action: "decrypt-file", Error: r.Error})
		return
	}
	if passphrase != "" {
		a.cache.Set(fp, passphrase)
	}
}

func (a *App) signFileAction(path string) {
	fp := a.defaultKeyFingerprint()
	if fp == "" {
		a.emitActionResult(model.ActionResult{Action: "sign-file", Error: "No private key available — import a private key first"})
		return
	}
	passphrase, ok := a.passphraseFor(fp)
	if !ok {
		return
	}
	r := bcrypto.SignFile(a.store, path, path+".asc", fp, passphrase)
	if r.Error != "" {
		a.emitActionResult(model.ActionResult{Action: "sign-file", Error: r.Error})
		return
	}
	if passphrase != "" {
		a.cache.Set(fp, passphrase)
	}
}

func (a *App) verifyFileAction(path string) {
	r := bcrypto.VerifyFile(a.store, path)
	switch {
	case r.Error != "":
		a.notify("Verification failed", r.Error)
	case r.Valid:
		a.notify("Valid signature", "Signed by "+cmp.Or(r.UID, r.SignedBy))
	default:
		a.notify("Invalid signature", filepath.Base(path))
	}
}

func (a *App) importKeyAction(text string) {
	if strings.TrimSpace(text) == "" {
		text = a.clipboardText()
	}
	if !strings.Contains(text, "BEGIN PGP PUBLIC KEY BLOCK") &&
		!strings.Contains(text, "BEGIN PGP PRIVATE KEY BLOCK") {
		a.emitActionResult(model.ActionResult{Action: "import-key", Error: "No PGP key block found in the selection or clipboard"})
		return
	}

	fps, err := a.store.ImportAll(text)
	if err != nil && !errors.Is(err, keystore.ErrAlreadyExists) {
		slog.Warn("import-key: import failed", "error", err)
		a.emitActionResult(model.ActionResult{Action: "import-key", Error: err.Error()})
		return
	}

	fp := ""
	if len(fps) > 0 {
		fp = fps[0]
	}
	a.whenFrontendReady(func() {
		runtime.EventsEmit(a.ctx, "notification:imported", fp)
		runtime.EventsEmit(a.ctx, "refresh-keys")
		a.showMainWindow()
	})
}

func (a *App) decryptToWindow(armored string) {
	if strings.TrimSpace(armored) == "" {
		armored = a.clipboardText()
	}
	a.decryptTextRequest(armored)
}

func (a *App) decryptTextRequest(text string) {
	if strings.TrimSpace(text) == "" {
		a.emitActionResult(model.ActionResult{Action: "decrypt-text", Error: "No text to decrypt — the clipboard or selection is empty"})
		return
	}
	a.whenFrontendReady(func() {
		a.showMainWindow()
		runtime.EventsEmit(a.ctx, "decrypt-text-requested", text)
	})
}

func (a *App) signTextRequest(text string) {
	if strings.TrimSpace(text) == "" {
		a.emitActionResult(model.ActionResult{Action: "sign-text", Error: "No text to sign — the clipboard or selection is empty"})
		return
	}
	a.whenFrontendReady(func() {
		a.showMainWindow()
		runtime.EventsEmit(a.ctx, "sign-text-requested", text)
	})
}

func (a *App) encryptTextRequest(text string) {
	if strings.TrimSpace(text) == "" {
		a.emitActionResult(model.ActionResult{Action: "encrypt-text", Error: "No text to encrypt — the clipboard or selection is empty"})
		return
	}
	a.whenFrontendReady(func() {
		a.showMainWindow()
		runtime.EventsEmit(a.ctx, "encrypt-text-requested", text)
	})
}

func (a *App) encryptFilesRequest(paths []string) {
	a.whenFrontendReady(func() {
		a.showMainWindow()
		runtime.EventsEmit(a.ctx, "encrypt-file-requested", paths)
	})
}

func (a *App) verifyTextAction(text string) {
	r := bcrypto.VerifyText(a.store, text)
	switch {
	case r.Error != "":
		a.notify("Verification failed", r.Error)
	case r.Valid:
		signer := cmp.Or(r.UID, r.SignedBy)
		if r.Email != "" && r.UID != "" {
			signer += " <" + r.Email + ">"
		}
		a.notify("Valid signature", "Signed by "+signer)
	default:
		a.notify("Invalid signature", "The signature could not be verified")
	}
}

func (a *App) emitActionResult(res model.ActionResult) {
	a.whenFrontendReady(func() {
		a.showMainWindow()
		runtime.EventsEmit(a.ctx, "action:result", res)
	})
}

func (a *App) notify(title, body string) {
	go func() {
		if err := a.notifier.ShowInfo(a.ctx, title, body); err != nil {
			slog.Debug("notification failed", "title", title, "error", err)
		}
	}()
}
