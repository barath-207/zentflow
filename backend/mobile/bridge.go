package mobile

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/barath-207/zentflow/backend/internal/config"
	"github.com/barath-207/zentflow/backend/internal/devices"
	"github.com/barath-207/zentflow/backend/internal/discovery"
	"github.com/barath-207/zentflow/backend/internal/events"
	"github.com/barath-207/zentflow/backend/internal/pairing"
	"github.com/barath-207/zentflow/backend/internal/server"
	"github.com/barath-207/zentflow/backend/internal/storage"
	"github.com/barath-207/zentflow/backend/internal/transfer"
)

// NativeEventListener receives real-time JSON events from Go into Kotlin (Android notifications / foreground service).
type NativeEventListener interface {
	OnEvent(eventJSON string)
}

// EngineBridge exposes a gomobile-compatible API for Android Kotlin integration.
type EngineBridge struct {
	mu         sync.Mutex
	running    bool
	cfg        *config.Config
	discovery  *discovery.Service
	httpServer *http.Server
	cancel     context.CancelFunc
	listener   NativeEventListener
}

// NewEngineBridge creates a new Android Go engine controller.
func NewEngineBridge() *EngineBridge {
	return &EngineBridge{}
}

// SetEventListener registers a Kotlin callback for transfer and pairing notifications.
func (b *EngineBridge) SetEventListener(l NativeEventListener) {
	b.mu.Lock()
	b.listener = l
	b.mu.Unlock()
}

// Start launches the local ZentFlow server, discovery beacons, and transfer engine.
func (b *EngineBridge) Start(dataDir, downloadDir, deviceName string, port int) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.running {
		return fmt.Sprintf("http://127.0.0.1:%d", b.cfg.Port), nil
	}

	cfg, err := config.DefaultConfig(dataDir)
	if err != nil {
		return "", err
	}
	cfg.Platform = "android"
	if deviceName != "" {
		cfg.DeviceName = deviceName
	}
	if downloadDir != "" {
		cfg.DownloadDir = downloadDir
		_ = os.MkdirAll(downloadDir, 0o755)
	}
	if port > 0 {
		cfg.Port = port
	}
	_ = cfg.Save()

	hub := events.NewHub(120 * time.Millisecond)
	reg := devices.NewRegistry(cfg.DeviceID, cfg.DataDir, hub)
	disc := discovery.NewService(cfg, reg)
	pair := pairing.NewManager(cfg, reg, hub)
	store, err := storage.NewManager(cfg.DataDir, cfg.BufferSize)
	if err != nil {
		return "", err
	}
	txEngine := transfer.NewEngine(cfg, reg, store, hub)
	srv := server.New(cfg, reg, disc, pair, txEngine, hub, nil)

	ctx, cancel := context.WithCancel(context.Background())
	if err := disc.Start(ctx); err != nil {
		cancel()
		return "", err
	}

	ln, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", cfg.Port))
	if err != nil {
		disc.Stop()
		cancel()
		return "", err
	}

	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		_ = httpSrv.Serve(ln)
	}()

	// Forward events to Kotlin listener
	sub := hub.Subscribe("android-native-bridge")
	go func() {
		defer hub.Unsubscribe("android-native-bridge")
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-sub.Ch:
				if !ok {
					return
				}
				b.mu.Lock()
				l := b.listener
				b.mu.Unlock()
				if l != nil {
					if raw, mErr := json.Marshal(msg); mErr == nil {
						l.OnEvent(string(raw))
					}
				}
			}
		}
	}()

	b.cfg = cfg
	b.discovery = disc
	b.httpServer = httpSrv
	b.cancel = cancel
	b.running = true

	return fmt.Sprintf("http://127.0.0.1:%d", cfg.Port), nil
}

// Stop gracefully shuts down the Android Go engine.
func (b *EngineBridge) Stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.running {
		return
	}
	if b.cancel != nil {
		b.cancel()
	}
	if b.discovery != nil {
		b.discovery.Stop()
	}
	if b.httpServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = b.httpServer.Shutdown(ctx)
		cancel()
	}
	b.running = false
}

// LocalURL returns the loopback HTTP endpoint for the Android WebView.
func (b *EngineBridge) LocalURL() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cfg == nil {
		return "http://127.0.0.1:45820"
	}
	return fmt.Sprintf("http://127.0.0.1:%d", b.cfg.Port)
}
