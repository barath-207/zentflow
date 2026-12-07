package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/barath-207/zentflow/backend/internal/config"
	"github.com/barath-207/zentflow/backend/internal/devices"
	"github.com/barath-207/zentflow/backend/internal/discovery"
	"github.com/barath-207/zentflow/backend/internal/events"
	"github.com/barath-207/zentflow/backend/internal/pairing"
	"github.com/barath-207/zentflow/backend/internal/protocol"
	"github.com/barath-207/zentflow/backend/internal/server"
	"github.com/barath-207/zentflow/backend/internal/storage"
	"github.com/barath-207/zentflow/backend/internal/transfer"
)

type testNode struct {
	cfg     *config.Config
	reg     *devices.Registry
	pairing *pairing.Manager
	tx      *transfer.Engine
	baseURL string
	closeFn func()
}

func spawnTestNode(t *testing.T, name string) *testNode {
	t.Helper()
	dir := t.TempDir()
	cfg, err := config.DefaultConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.DeviceName = name
	cfg.DownloadDir = filepath.Join(dir, "downloads")
	if err := os.MkdirAll(cfg.DownloadDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg.AutoAcceptTrusted = true

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Port = ln.Addr().(*net.TCPAddr).Port

	hub := events.NewHub(50 * time.Millisecond)
	reg := devices.NewRegistry(cfg.DeviceID, cfg.DataDir, hub)
	disc := discovery.NewService(cfg, reg)
	pair := pairing.NewManager(cfg, reg, hub)
	store, err := storage.NewManager(cfg.DataDir, cfg.BufferSize)
	if err != nil {
		t.Fatal(err)
	}
	tx := transfer.NewEngine(cfg, reg, store, hub)
	srv := server.New(cfg, reg, disc, pair, tx, hub, nil)

	httpSrv := &http.Server{Handler: srv.Handler()}
	go func() {
		_ = httpSrv.Serve(ln)
	}()

	return &testNode{
		cfg:     cfg,
		reg:     reg,
		pairing: pair,
		tx:      tx,
		baseURL: fmt.Sprintf("http://127.0.0.1:%d", cfg.Port),
		closeFn: func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = httpSrv.Shutdown(ctx)
		},
	}
}

func TestEndToEndPeerPairingAndLargeFileTransfer(t *testing.T) {
	sender := spawnTestNode(t, "Linux-Workstation")
	defer sender.closeFn()

	receiver := spawnTestNode(t, "Android-Phone")
	defer receiver.closeFn()

	// 1. Manual connection discovery fallback
	manualBody, _ := json.Marshal(map[string]string{"address": fmt.Sprintf("127.0.0.1:%d", receiver.cfg.Port)})
	resp, err := http.Post(sender.baseURL+"/api/v1/devices/manual", "application/json", bytes.NewReader(manualBody))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("manual connect failed: status=%v err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()

	// 2. Initiate pairing from sender -> receiver
	pairBody, _ := json.Marshal(map[string]string{
		"peer_id":   receiver.cfg.DeviceID,
		"peer_addr": fmt.Sprintf("127.0.0.1:%d", receiver.cfg.Port),
	})
	pResp, err := http.Post(sender.baseURL+"/api/v1/pairing/initiate", "application/json", bytes.NewReader(pairBody))
	if err != nil || pResp.StatusCode != http.StatusAccepted {
		t.Fatalf("initiate pairing failed: %v", err)
	}
	var sess protocol.PairingSession
	_ = json.NewDecoder(pResp.Body).Decode(&sess)
	_ = pResp.Body.Close()

	// 3. Approve pairing on receiver
	appBody, _ := json.Marshal(map[string]string{"session_id": sess.SessionID})
	aResp, err := http.Post(receiver.baseURL+"/api/v1/pairing/approve", "application/json", bytes.NewReader(appBody))
	if err != nil || aResp.StatusCode != http.StatusOK {
		t.Fatalf("approve pairing failed: %v", err)
	}
	_ = aResp.Body.Close()

	// Wait until sender stores trusted token
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := sender.reg.GetTrustedToken(receiver.cfg.DeviceID); ok {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, ok := sender.reg.GetTrustedToken(receiver.cfg.DeviceID); !ok {
		t.Fatalf("sender did not receive pairing approval token in time")
	}

	// 4. Create a 12 MiB test file (3 x 4 MiB chunks) and stream it to receiver
	srcFile := filepath.Join(t.TempDir(), "benchmark-12mb.bin")
	raw := make([]byte, 12*1024*1024)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srcFile, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	txRec, err := sender.tx.InitiateSend(
		context.Background(),
		receiver.cfg.DeviceID,
		fmt.Sprintf("127.0.0.1:%d", receiver.cfg.Port),
		"file",
		"",
		[]transfer.SendItemInput{{LocalPath: srcFile}},
	)
	if err != nil {
		t.Fatalf("InitiateSend: %v", err)
	}

	// Wait for transfer completion and SHA-256 verification
	txDeadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(txDeadline) {
		cur, ok := sender.tx.Get(txRec.TransferID)
		if ok && cur.State == protocol.StateCompleted {
			break
		}
		if ok && cur.State == protocol.StateFailed {
			t.Fatalf("transfer failed: %s", cur.ErrorMessage)
		}
		time.Sleep(50 * time.Millisecond)
	}

	finalRec, _ := sender.tx.Get(txRec.TransferID)
	if finalRec.State != protocol.StateCompleted {
		t.Fatalf("expected completed transfer, got %s", finalRec.State)
	}

	receivedPath := filepath.Join(receiver.cfg.DownloadDir, "benchmark-12mb.bin")
	receivedBytes, err := os.ReadFile(receivedPath)
	if err != nil {
		t.Fatalf("read received file: %v", err)
	}
	if !bytes.Equal(receivedBytes, raw) {
		t.Fatalf("received file SHA-256 / content mismatch")
	}
}
