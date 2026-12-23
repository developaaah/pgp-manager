package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/ProtonMail/gopenpgp/v3/profile"
	"github.com/developaaah/pgp-manager/backend/cache"
	"github.com/developaaah/pgp-manager/backend/config"
	"github.com/developaaah/pgp-manager/backend/keystore"
	"github.com/developaaah/pgp-manager/backend/notification"
	"github.com/developaaah/pgp-manager/backend/update"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	ctx       context.Context
	cancel    context.CancelFunc
	cache     *cache.PassphraseCache
	pgpHandle *crypto.PGPHandle
	notifier  notification.Notifier

	// The stored config is never modified in place, see updateConfig.
	cfg      atomic.Pointer[config.Config]
	configMu sync.Mutex

	// store is nil until the first-run setup is completed.
	store atomic.Pointer[keystore.Store]

	needsSetup atomic.Bool
	quitting   atomic.Bool

	// clipSuppress is our own clipboard output, which the monitor must ignore.
	clipMu       sync.Mutex
	clipSuppress string

	availableUpdate atomic.Value

	encryptBatchMu    sync.Mutex
	encryptBatch      []string
	encryptBatchTimer *time.Timer

	// frontendReady gates events, because Wails drops those emitted before the
	// frontend has registered its listeners.
	frontendReady chan struct{}
	readyOnce     sync.Once

	windowMu       sync.Mutex
	windowVisible  bool
	updateChecking atomic.Bool

	passphraseMu      sync.Mutex
	lastPassphraseID  int
	passphraseWaiters map[int]chan passphraseReply
}

func NewApp() *App {
	cfg, err := config.Load("")
	needsSetup := false
	switch {
	case err == nil:
	case cfg != nil && errors.Is(err, fs.ErrNotExist):
		needsSetup = true
	default:
		slog.Warn("config load failed, using defaults", "error", err)
		cfg = config.DefaultConfig()
	}

	ctx, cancel := context.WithCancel(context.Background())

	app := &App{
		ctx:               ctx,
		cancel:            cancel,
		cache:             cache.NewPassphraseCache(ctx, passphraseTTL(cfg)),
		pgpHandle:         crypto.PGPWithProfile(profile.RFC4880()),
		frontendReady:     make(chan struct{}),
		passphraseWaiters: make(map[int]chan passphraseReply),
	}
	app.cfg.Store(cfg)
	app.needsSetup.Store(needsSetup)
	app.availableUpdate.Store("")
	// Must match the StartHidden option in main.go.
	app.windowVisible = !cfg.StartInTray || needsSetup

	if !needsSetup {
		store, err := keystore.New(cfg)
		if err != nil {
			panic(err)
		}
		app.store.Store(store)
	}

	app.notifier = notification.New()

	return app
}

func passphraseTTL(cfg *config.Config) time.Duration {
	return time.Duration(cfg.PassphraseCacheTTLMinutes) * time.Minute
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	runtime.OnFileDrop(ctx, func(x, y int, paths []string) {
		if len(paths) > 0 {
			runtime.EventsEmit(ctx, "file-drop", paths)
		}
	})
	// Wails' own signal handler only closes the window, which tray mode turns
	// into a hide.
	sigc := make(chan os.Signal, 1)
	signal.Notify(sigc, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case <-sigc:
			a.quit()
		case <-ctx.Done():
		}
	}()
	go func() {
		if err := a.notifier.RequestPermission(ctx); err != nil {
			slog.Debug("notification permission request failed", "error", err)
		}
	}()
	a.windowMu.Lock()
	windowVisible := a.windowVisible
	a.windowMu.Unlock()
	if windowVisible {
		go a.checkForUpdate()
	}
	registerServices(a)
	if !a.needsSetup.Load() {
		go a.watchClipboard(ctx)
	}
}

func (a *App) shutdown(ctx context.Context) {
	a.cancel()
	a.cache.Clear()
}

func (a *App) beforeClose(ctx context.Context) bool {
	if a.quitting.Load() {
		return false
	}
	if a.cfg.Load().StartInTray {
		a.markWindowHidden()
		runtime.WindowHide(ctx)
		return true // prevent termination
	}
	return false
}

func (a *App) quit() {
	a.quitting.Store(true)
	runtime.Quit(a.ctx)
}

func (a *App) checkForUpdate() {
	if !a.updateChecking.CompareAndSwap(false, true) {
		return
	}
	defer a.updateChecking.Store(false)

	release, err := update.NewerRelease(a.ctx, appVersion)
	if err != nil {
		slog.Debug("update check failed", "error", err)
		return
	}
	if release == "" {
		return
	}
	a.availableUpdate.Store(release)
	a.whenFrontendReady(func() {
		runtime.EventsEmit(a.ctx, "update:available", release)
	})
}

func (a *App) FrontendReady() {
	a.readyOnce.Do(func() { close(a.frontendReady) })
}

// domReady handles actions passed as CLI arguments on a fresh launch.
func (a *App) domReady(_ context.Context) {
	a.handleContextArgs(os.Args[1:])
}

// whenFrontendReady never blocks: callers may run on the main thread before the
// webview has loaded.
func (a *App) whenFrontendReady(fn func()) {
	go func() {
		select {
		case <-a.frontendReady:
			fn()
		case <-a.ctx.Done():
		}
	}()
}

func (a *App) AppVersion() string {
	return appVersion
}

func (a *App) GetAvailableUpdate() string {
	return a.availableUpdate.Load().(string)
}
