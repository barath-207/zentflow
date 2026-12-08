package mobile

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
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

//go:embed all:webui
var embeddedWebUI embed.FS

// MobileNode owns the embedded Go engine lifecycle for Android.
type MobileNode struct {
	mu        sync.Mutex
	running   bool
	cancel    context.CancelFunc
	cfg       *config.Config
	http      *http.Server
	listener  net.Listener
	discovery *discovery.Service
}

var (
	globalMu   sync.Mutex
	globalNode *MobileNode
)

// SetLocalAddress supplies Android's Wi-Fi interface address to LAN discovery.
// Android may hide the Wi-Fi interface from Go's net.Interfaces enumeration.
func SetLocalAddress(ip string) {
	parsed := net.ParseIP(ip)
	if parsed == nil || parsed.To4() == nil {
		_ = os.Unsetenv("ZENTFLOW_LOCAL_IPV4")
		return
	}
	ip = parsed.To4().String()
	if ip == "" || ip == "0.0.0.0" {
		_ = os.Unsetenv("ZENTFLOW_LOCAL_IPV4")
		return
	}
	_ = os.Setenv("ZENTFLOW_LOCAL_IPV4", ip)
}

// StartNode starts the HTTP API, LAN discovery, transfer engine, and embedded web UI.
func StartNode(dataDir, downloadDir, deviceName string, port int) (string, error) {
	globalMu.Lock()
	defer globalMu.Unlock()

	if globalNode != nil && globalNode.running {
		return fmt.Sprintf("http://127.0.0.1:%d", globalNode.cfg.Port), nil
	}
	if dataDir == "" {
		dataDir = filepath.Join(os.TempDir(), "zentflow-android")
	}
	cfg, err := config.DefaultConfig(dataDir)
	if err != nil {
		return "", err
	}
	cfg.Platform = "android"
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "0.0.0.0"
	}
	if deviceName != "" {
		cfg.DeviceName = deviceName
	}
	if downloadDir != "" {
		cfg.DownloadDir = downloadDir
	}
	if err := os.MkdirAll(cfg.DownloadDir, 0o700); err != nil {
		return "", fmt.Errorf("create download directory: %w", err)
	}
	if port > 0 {
		cfg.Port = port
	}
	if err := cfg.Save(); err != nil {
		return "", fmt.Errorf("save configuration: %w", err)
	}

	hub := events.NewHub(100 * time.Millisecond)
	reg := devices.NewRegistry(cfg.DeviceID, cfg.DataDir, hub)
	disc := discovery.NewService(cfg, reg)
	pair := pairing.NewManager(cfg, reg, hub)
	store, err := storage.NewManager(cfg.DataDir, cfg.BufferSize)
	if err != nil {
		return "", fmt.Errorf("initialize storage: %w", err)
	}
	tx := transfer.NewEngine(cfg, reg, store, hub)

	ctx, cancel := context.WithCancel(context.Background())
	if err := disc.Start(ctx); err != nil {
		cancel()
		return "", fmt.Errorf("start discovery: %w", err)
	}

	staticFS, err := fs.Sub(embeddedWebUI, "webui")
	if err != nil {
		disc.Stop()
		cancel()
		return "", fmt.Errorf("load embedded web UI: %w", err)
	}
	srv := server.New(cfg, reg, disc, pair, tx, hub, staticFS)
	addr := fmt.Sprintf("%s:%d", cfg.ListenAddr, cfg.Port)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		disc.Stop()
		cancel()
		return "", fmt.Errorf("listen on %s: %w", addr, err)
	}
	httpServer := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	node := &MobileNode{running: true, cancel: cancel, cfg: cfg, http: httpServer, listener: listener, discovery: disc}
	globalNode = node
	go func() {
		if serveErr := httpServer.Serve(listener); serveErr != nil && serveErr != http.ErrServerClosed {
			node.mu.Lock()
			node.running = false
			node.mu.Unlock()
		}
	}()
	go func() {
		<-ctx.Done()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()
	return fmt.Sprintf("http://127.0.0.1:%d", cfg.Port), nil
}

// StopNode gracefully stops the embedded HTTP server and LAN discovery workers.
func StopNode() {
	globalMu.Lock()
	node := globalNode
	globalNode = nil
	globalMu.Unlock()
	if node == nil {
		return
	}
	node.mu.Lock()
	node.running = false
	node.mu.Unlock()
	if node.cancel != nil {
		node.cancel()
	}
	if node.http != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = node.http.Shutdown(ctx)
		cancel()
	}
	if node.discovery != nil {
		node.discovery.Stop()
	}
	if node.listener != nil {
		_ = node.listener.Close()
	}
}

// StatusJSON returns a safe status snapshot for the Android host.
func StatusJSON() string {
	globalMu.Lock()
	node := globalNode
	globalMu.Unlock()
	if node == nil {
		return `{"running":false}`
	}
	node.mu.Lock()
	running := node.running
	node.mu.Unlock()
	if !running {
		return `{"running":false}`
	}
	b, _ := json.Marshal(map[string]interface{}{
		"running": true, "device_id": node.cfg.DeviceID,
		"device_name": node.cfg.DeviceName, "port": node.cfg.Port,
	})
	return string(b)
}
