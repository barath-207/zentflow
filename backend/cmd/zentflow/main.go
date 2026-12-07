package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/barath-207/zentflow/backend/internal/config"
	"github.com/barath-207/zentflow/backend/internal/devices"
	"github.com/barath-207/zentflow/backend/internal/discovery"
	"github.com/barath-207/zentflow/backend/internal/events"
	"github.com/barath-207/zentflow/backend/internal/pairing"
	"github.com/barath-207/zentflow/backend/internal/platform"
	"github.com/barath-207/zentflow/backend/internal/server"
	"github.com/barath-207/zentflow/backend/internal/storage"
	"github.com/barath-207/zentflow/backend/internal/transfer"
)

//go:embed all:webui
var embeddedWebUI embed.FS

func main() {
	var (
		port        = flag.Int("port", 0, "HTTP/WebSocket server port (default 45820)")
		discPort    = flag.Int("discovery-port", 0, "UDP LAN discovery port (default 45821)")
		deviceName  = flag.String("name", "", "Human-readable device name")
		dataDir     = flag.String("data-dir", "", "Directory for config, trust store, and chunk staging")
		downloadDir = flag.String("download-dir", "", "Directory for completed incoming files")
		openUI      = flag.Bool("open", false, "Open ZentFlow web interface in browser on startup")
	)
	flag.Parse()

	cfg, err := config.DefaultConfig(*dataDir)
	if err != nil {
		log.Fatalf("config init failed: %v", err)
	}
	if *port > 0 {
		cfg.Port = *port
	}
	if *discPort > 0 {
		cfg.DiscoveryPort = *discPort
	}
	if *deviceName != "" {
		cfg.DeviceName = *deviceName
	}
	if *downloadDir != "" {
		cfg.DownloadDir = *downloadDir
		_ = os.MkdirAll(cfg.DownloadDir, 0o755)
	}
	_ = cfg.Save()

	hub := events.NewHub(100 * time.Millisecond)
	reg := devices.NewRegistry(cfg.DeviceID, cfg.DataDir, hub)
	disc := discovery.NewService(cfg, reg)
	pair := pairing.NewManager(cfg, reg, hub)
	store, err := storage.NewManager(cfg.DataDir, cfg.BufferSize)
	if err != nil {
		log.Fatalf("storage init failed: %v", err)
	}
	txEngine := transfer.NewEngine(cfg, reg, store, hub)

	var staticFS fs.FS
	if sub, subErr := fs.Sub(embeddedWebUI, "webui"); subErr == nil {
		staticFS = sub
	}

	srv := server.New(cfg, reg, disc, pair, txEngine, hub, staticFS)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := disc.Start(ctx); err != nil {
		log.Printf("warning: discovery startup issue: %v", err)
	}
	defer disc.Stop()

	listenAddr := fmt.Sprintf("%s:%d", cfg.ListenAddr, cfg.Port)
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		log.Fatalf("listen %s failed: %v", listenAddr, err)
	}

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	localURL := fmt.Sprintf("http://127.0.0.1:%d", cfg.Port)
	log.Printf("ZentFlow 2.0 ready | Device: %s (%s) | UI: %s", cfg.DeviceName, cfg.DeviceID, localURL)

	if *openUI || cfg.OpenBrowser {
		go func() {
			time.Sleep(250 * time.Millisecond)
			_ = platform.OpenBrowser(localURL)
		}()
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}
