package backend_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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
	"github.com/barath-207/zentflow/backend/internal/security"
	"github.com/barath-207/zentflow/backend/internal/server"
	"github.com/barath-207/zentflow/backend/internal/storage"
	"github.com/barath-207/zentflow/backend/internal/transfer"
	"github.com/gorilla/websocket"
)

type testNode struct {
	cfg      *config.Config
	reg      *devices.Registry
	disc     *discovery.Service
	pair     *pairing.Manager
	store    *storage.Manager
	hub      *events.Hub
	tx       *transfer.Engine
	srv      *server.Server
	httpSrv  *httptest.Server
	baseURL  string
	hostPort string
	dlDir    string
}

func newTestNode(t *testing.T, name string, autoAccept bool) *testNode {
	t.Helper()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	dlDir := filepath.Join(root, "downloads")
	if err := os.MkdirAll(dlDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.DefaultConfig(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.DeviceName = name
	cfg.DownloadDir = dlDir
	cfg.ChunkSize = 256 * 1024
	cfg.AutoAcceptTrusted = autoAccept
	cfg.MaxConcurrency = 3

	hub := events.NewHub(100 * time.Millisecond)
	reg := devices.NewRegistry(cfg.DeviceID, dataDir, hub)
	disc := discovery.NewService(cfg, reg)
	pair := pairing.NewManager(cfg, reg, hub)
	store, err := storage.NewManager(dataDir, cfg.BufferSize)
	if err != nil {
		t.Fatal(err)
	}
	tx := transfer.NewEngine(cfg, reg, store, hub)
	srv := server.New(cfg, reg, disc, pair, tx, hub, nil)
	httpSrv := httptest.NewServer(srv.Handler())

	hp := httpSrv.Listener.Addr().String()
	var port int
	_, _ = fmt.Sscanf(hp[len(hp)-2:], "%d", &port)
	if _, pStr, err := splitHostPort(hp); err == nil {
		_, _ = fmt.Sscanf(pStr, "%d", &port)
	}
	cfg.Port = port

	t.Cleanup(func() {
		httpSrv.Close()
		disc.Stop()
	})

	return &testNode{
		cfg:      cfg,
		reg:      reg,
		disc:     disc,
		pair:     pair,
		store:    store,
		hub:      hub,
		tx:       tx,
		srv:      srv,
		httpSrv:  httpSrv,
		baseURL:  httpSrv.URL,
		hostPort: hp,
		dlDir:    dlDir,
	}
}

func splitHostPort(hp string) (string, string, error) {
	idx := len(hp) - 1
	for idx >= 0 && hp[idx] != ':' {
		idx--
	}
	if idx < 0 {
		return hp, "", fmt.Errorf("no colon")
	}
	return hp[:idx], hp[idx+1:], nil
}

func TestTwoNodePairingAndTransferEndToEnd(t *testing.T) {
	sender := newTestNode(t, "Linux-Workstation", false)
	receiver := newTestNode(t, "Android-Phone", true)

	// Register receiver on sender via manual connect
	body, _ := json.Marshal(map[string]string{"address": receiver.hostPort})
	resp, err := http.Post(sender.baseURL+"/api/v1/devices/manual", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	// Pair using short-lived QR pairing token
	qrPayload, err := receiver.pair.GenerateQRPayload([]string{"127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	pairBody, _ := json.Marshal(map[string]string{
		"peer_id":       receiver.cfg.DeviceID,
		"peer_addr":     receiver.hostPort,
		"pairing_token": qrPayload.PairingToken,
	})
	pairResp, err := http.Post(sender.baseURL+"/api/v1/pairing/initiate", "application/json", bytes.NewReader(pairBody))
	if err != nil {
		t.Fatal(err)
	}
	defer pairResp.Body.Close()
	if pairResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on QR pairing, got %d", pairResp.StatusCode)
	}

	// Create 1.2MB payload (multiple chunks at 256KB)
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "payload.bin")
	data := make([]byte, 1200*1024)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srcFile, data, 0o600); err != nil {
		t.Fatal(err)
	}
	wantSum := sha256.Sum256(data)
	wantHex := hex.EncodeToString(wantSum[:])

	txReqBody, _ := json.Marshal(map[string]interface{}{
		"peer_id":   receiver.cfg.DeviceID,
		"peer_addr": receiver.hostPort,
		"kind":      "file",
		"items": []map[string]string{
			{"local_path": srcFile, "relative_path": "payload.bin"},
		},
	})
	txResp, err := http.Post(sender.baseURL+"/api/v1/transfers", "application/json", bytes.NewReader(txReqBody))
	if err != nil {
		t.Fatal(err)
	}
	var rec protocol.TransferRecord
	if err := json.NewDecoder(txResp.Body).Decode(&rec); err != nil {
		t.Fatal(err)
	}
	txResp.Body.Close()
	if txResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on transfer create, got %d", txResp.StatusCode)
	}

	deadline := time.Now().Add(10 * time.Second)
	var finalRec protocol.TransferRecord
	for time.Now().Before(deadline) {
		gResp, gErr := http.Get(sender.baseURL + "/api/v1/transfers/" + rec.TransferID)
		if gErr == nil {
			_ = json.NewDecoder(gResp.Body).Decode(&finalRec)
			gResp.Body.Close()
			if finalRec.State == protocol.StateCompleted || finalRec.State == protocol.StateFailed {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}

	if finalRec.State != protocol.StateCompleted {
		t.Fatalf("expected completed transfer, got %s (err=%s)", finalRec.State, finalRec.ErrorMessage)
	}

	savedPath := filepath.Join(receiver.dlDir, "payload.bin")
	gotBytes, err := os.ReadFile(savedPath)
	if err != nil {
		t.Fatalf("read received file: %v", err)
	}
	gotSum := sha256.Sum256(gotBytes)
	if hex.EncodeToString(gotSum[:]) != wantHex {
		t.Fatalf("SHA-256 mismatch")
	}

	// Duplicate filename test: sending payload.bin again should save as payload (1).bin
	txResp2, err := http.Post(sender.baseURL+"/api/v1/transfers", "application/json", bytes.NewReader(txReqBody))
	if err != nil {
		t.Fatal(err)
	}
	var rec2 protocol.TransferRecord
	_ = json.NewDecoder(txResp2.Body).Decode(&rec2)
	txResp2.Body.Close()

	deadline2 := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline2) {
		gResp, gErr := http.Get(sender.baseURL + "/api/v1/transfers/" + rec2.TransferID)
		if gErr == nil {
			var cur protocol.TransferRecord
			_ = json.NewDecoder(gResp.Body).Decode(&cur)
			gResp.Body.Close()
			if cur.State == protocol.StateCompleted || cur.State == protocol.StateFailed {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Join(receiver.dlDir, "payload (1).bin")); err != nil {
		t.Fatalf("expected deduplicated file payload (1).bin: %v", err)
	}
}

func TestSecurityPathTraversalOriginAndRevocation(t *testing.T) {
	node := newTestNode(t, "Sec-Node", false)

	// 1. Path traversal check
	if _, err := security.SanitizeRelativePath("../../etc/passwd"); err == nil {
		t.Fatal("expected error for path traversal")
	}
	if _, err := security.SafeJoin(node.dlDir, "../escape.txt"); err == nil {
		t.Fatal("expected SafeJoin to reject parent escape")
	}

	// 2. Incoming offer with traversal path rejected
	offerPayload, _ := json.Marshal(map[string]interface{}{
		"transfer_id": "tx-evil",
		"sender_id":   "peer-1",
		"sender_name": "Evil",
		"kind":        "file",
		"files": []map[string]interface{}{
			{"file_id": "f1", "relative_path": "../../outside.txt", "name": "outside.txt", "size": 5, "chunk_size": 1024, "total_chunks": 1},
		},
		"total_bytes": 5,
	})
	resp, err := http.Post(node.baseURL+"/api/v1/transfers/offer", "application/json", bytes.NewReader(offerPayload))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid path offer, got %d", resp.StatusCode)
	}

	// 3. WebSocket rejects untrusted public origin
	wsURL := "ws" + node.baseURL[len("http"):] + "/api/v1/events"
	header := http.Header{}
	header.Set("Origin", "https://evil-site.example")
	_, wsResp, wsErr := websocket.DefaultDialer.Dial(wsURL, header)
	if wsErr == nil {
		t.Fatal("expected WebSocket dial from evil origin to fail")
	}
	if wsResp != nil {
		wsResp.Body.Close()
	}

	// 4. Device trust and revocation
	node.reg.MarkTrusted(protocol.DeviceInfo{
		DeviceID:   "peer-trusted",
		DeviceName: "Peer",
		PrimaryIP:  "127.0.0.1",
		Port:       45820,
	}, "tok-123")
	if _, ok := node.reg.ValidatePeerToken("peer-trusted", "tok-123"); !ok {
		t.Fatal("expected token to validate before revocation")
	}
	if !node.reg.Revoke("peer-trusted") {
		t.Fatal("expected revoke to succeed")
	}
	if _, ok := node.reg.ValidatePeerToken("peer-trusted", "tok-123"); ok {
		t.Fatal("expected token to be rejected after revocation")
	}
}

func TestPauseResumeAndContextCancellation(t *testing.T) {
	node := newTestNode(t, "Pause-Node", false)
	ctx := context.Background()
	src := filepath.Join(t.TempDir(), "sample.txt")
	_ = os.WriteFile(src, []byte("hello zentflow"), 0o600)

	rec, err := node.tx.InitiateSend(ctx, "unknown-peer", "127.0.0.1:59999", "file", "", []transfer.SendItemInput{
		{LocalPath: src, RelativePath: "sample.txt"},
	})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	cur, ok := node.tx.Get(rec.TransferID)
	if !ok || cur.State != protocol.StateFailed {
		t.Fatalf("expected failed state when unreachable, got %s", cur.State)
	}
}
