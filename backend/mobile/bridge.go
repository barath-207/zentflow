package mobile

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/barath-207/zentflow/backend/internal/config"
	"github.com/barath-207/zentflow/backend/internal/devices"
	"github.com/barath-207/zentflow/backend/internal/discovery"
	"github.com/barath-207/zentflow/backend/internal/events"
	"github.com/barath-207/zentflow/backend/internal/pairing"
	"github.com/barath-207/zentflow/backend/internal/server"
	"github.com/barath-207/zentflow/backend/internal/storage"
	"github.com/barath-207/zentflow/backend/internal/transfer"
)

// MobileNode wraps the ZentFlow Go engine for Android/gomobile embedding.
type MobileNode struct {
	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
	cfg     *config.Config
}

var (
	globalMu   sync.Mutex
	globalNode *MobileNode
)

// StartNode initializes and starts the ZentFlow Go node inside Android app storage.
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

	ctx, cancel := context.WithCancel(context.Background())
	reg := devices.NewRegistry(cfg.DataDir)
	disc := discovery.NewService(cfg, reg)
	hub := events.NewHub()
	pair := pairing.NewManager(cfg, reg, hub)
	store := storage.NewManager(cfg.DataDir)
	tx := transfer.NewEngine(cfg, reg, store, hub)

	if err := disc.Start(ctx); err != nil {
		cancel()
		return "", err
	}

	srv := server.New(cfg, reg, disc, pair, tx, hub, nil)
	go func() {
		addr := fmt.Sprintf("%s:%d", cfg.ListenAddr, cfg.Port)
		_ = srv.ListenAndServe(addr)
	}()

	globalNode = &MobileNode{
		running: true,
		cancel:  cancel,
		cfg:     cfg,
	}
	return fmt.Sprintf("http://127.0.0.1:%d", cfg.Port), nil
}

// StopNode gracefully shuts down the embedded Go node.
func StopNode() {
	globalMu.Lock()
	defer globalMu.Unlock()
	if globalNode != nil {
		if globalNode.cancel != nil {
			globalNode.cancel()
		}
		globalNode.running = false
		globalNode = nil
	}
}

// StatusJSON returns JSON status of the mobile node.
func StatusJSON() string {
	globalMu.Lock()
	defer globalMu.Unlock()
	if globalNode == nil || !globalNode.running {
		return `{"running":false}`
	}
	b, _ := json.Marshal(map[string]interface{}{
		"running":     true,
		"device_id":   globalNode.cfg.DeviceID,
		"device_name": globalNode.cfg.DeviceName,
		"port":        globalNode.cfg.Port,
	})
	return string(b)
}
