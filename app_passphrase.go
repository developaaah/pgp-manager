package main

import (
	bcrypto "github.com/developaaah/pgp-manager/backend/crypto"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type passphraseReply struct {
	passphrase string
	ok         bool
}

func (a *App) CachePassphrase(fingerprint, passphrase string) {
	a.cache.Set(fingerprint, passphrase)
}

func (a *App) GetCachedPassphrase(fingerprint string) string {
	return a.cache.Get(fingerprint)
}

func (a *App) HasCachedPassphrase(fingerprint string) bool {
	return a.cache.Has(fingerprint)
}

// requestPassphrase blocks until the user answers, so it must never run on the
// main thread.
func (a *App) requestPassphrase(keyLabel string) (passphrase string, ok bool) {
	a.passphraseMu.Lock()
	a.lastPassphraseID++
	id := a.lastPassphraseID
	ch := make(chan passphraseReply, 1)
	a.passphraseWaiters[id] = ch
	a.passphraseMu.Unlock()
	defer func() {
		a.passphraseMu.Lock()
		delete(a.passphraseWaiters, id)
		a.passphraseMu.Unlock()
	}()

	a.whenFrontendReady(func() {
		a.showMainWindow()
		runtime.EventsEmit(a.ctx, "passphrase-requested", map[string]interface{}{
			"id":       id,
			"keyLabel": keyLabel,
		})
	})

	select {
	case r := <-ch:
		return r.passphrase, r.ok
	case <-a.ctx.Done():
		return "", false
	}
}

func (a *App) ProvidePassphrase(id int, passphrase string, cancelled bool) {
	a.passphraseMu.Lock()
	ch, ok := a.passphraseWaiters[id]
	if ok {
		delete(a.passphraseWaiters, id)
	}
	a.passphraseMu.Unlock()
	if ok {
		ch <- passphraseReply{passphrase: passphrase, ok: !cancelled}
	}
}

// passphraseFor may block on a prompt. Callers cache the passphrase themselves
// once the operation succeeded.
func (a *App) passphraseFor(fp string) (passphrase string, ok bool) {
	if pp := a.cache.Get(fp); pp != "" {
		return pp, true
	}
	if !bcrypto.KeyLocked(a.store.Load(), fp) {
		return "", true
	}
	return a.requestPassphrase(a.keyLabel(fp))
}
