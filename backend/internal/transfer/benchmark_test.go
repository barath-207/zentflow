package transfer_test

import (
	"context"
	"crypto/rand"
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

func BenchmarkLoopbackTransfer10MB(b *testing.B) {
	benchmarkTransferSize(b, 10*1024*1024)
}

func BenchmarkLoopbackTransfer100MB(b *testing.B) {
	benchmarkTransferSize(b, 100*1024*1024)
}

func benchmarkTransferSize(b *testing.B, sizeBytes int64) {
	sDir := b.TempDir()
	rDir := b.TempDir()

	sCfg, _ := config.DefaultConfig(sDir)
	rCfg, _ := config.DefaultConfig(rDir)
	rCfg.AutoAcceptTrusted = true

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	rCfg.Port = ln.Addr().(*net.TCPAddr).Port

	rHub := events.NewHub(100 * time.Millisecond)
	rReg := devices.NewRegistry(rCfg.DeviceID, rCfg.DataDir, rHub)
	rDisc := discovery.NewService(rCfg, rReg)
	rPair := pairing.NewManager(rCfg, rReg, rHub)
	rStore, _ := storage.NewManager(rCfg.DataDir, rCfg.BufferSize)
	rTx := transfer.NewEngine(rCfg, rReg, rStore, rHub)
	rSrv := server.New(rCfg, rReg, rDisc, rPair, rTx, rHub, nil)
	httpSrv := &http.Server{Handler: rSrv.Handler()}
	go func() { _ = httpSrv.Serve(ln) }()
	defer httpSrv.Close()

	sHub := events.NewHub(100 * time.Millisecond)
	sReg := devices.NewRegistry(sCfg.DeviceID, sCfg.DataDir, sHub)
	sStore, _ := storage.NewManager(sCfg.DataDir, sCfg.BufferSize)
	sTx := transfer.NewEngine(sCfg, sReg, sStore, sHub)

	// Pre-authorize pair
	token := "bench-token-0123456789abcdef0123456789abcdef"
	rReg.MarkTrusted(protocol.DeviceInfo{DeviceID: sCfg.DeviceID, DeviceName: "BenchSender"}, token)
	sReg.MarkTrusted(protocol.DeviceInfo{
		DeviceID:   rCfg.DeviceID,
		DeviceName: "BenchReceiver",
		PrimaryIP:  "127.0.0.1",
		Port:       rCfg.Port,
	}, token)

	srcFile := filepath.Join(sDir, "bench-payload.bin")
	buf := make([]byte, sizeBytes)
	_, _ = rand.Read(buf)
	_ = os.WriteFile(srcFile, buf, 0o600)

	b.SetBytes(sizeBytes)
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		rec, err := sTx.InitiateSend(
			context.Background(),
			rCfg.DeviceID,
			fmt.Sprintf("127.0.0.1:%d", rCfg.Port),
			"file",
			"",
			[]transfer.SendItemInput{{LocalPath: srcFile}},
		)
		if err != nil {
			b.Fatal(err)
		}
		for {
			cur, ok := sTx.Get(rec.TransferID)
			if ok && cur.State == protocol.StateCompleted {
				break
			}
			if ok && cur.State == protocol.StateFailed {
				b.Fatalf("bench transfer failed: %s", cur.ErrorMessage)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}
