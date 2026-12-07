package storage_test

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/barath-207/zentflow/backend/internal/protocol"
	"github.com/barath-207/zentflow/backend/internal/storage"
)

func TestChunkedWriteResumeAndFinalize(t *testing.T) {
	tmpDir := t.TempDir()
	destDir := filepath.Join(tmpDir, "downloads")
	mgr, err := storage.NewManager(tmpDir, 64*1024)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// 1 MiB + 123 bytes random payload split into 256 KiB chunks
	payload := make([]byte, 1024*1024+123)
	if _, err := rand.Read(payload); err != nil {
		t.Fatal(err)
	}
	fullSum := sha256.Sum256(payload)
	fullHex := hex.EncodeToString(fullSum[:])

	chunkSize := int64(256 * 1024)
	totalChunks := int((int64(len(payload)) + chunkSize - 1) / chunkSize)
	item := protocol.FileManifestItem{
		FileID:       "file-1",
		RelativePath: "nested/test.bin",
		Name:         "test.bin",
		Size:         int64(len(payload)),
		SHA256:       fullHex,
		ChunkSize:    chunkSize,
		TotalChunks:  totalChunks,
	}

	if _, err := mgr.PrepareFile("tx-1", item); err != nil {
		t.Fatalf("PrepareFile: %v", err)
	}

	// Write first 2 chunks, simulate interruption, check resume state
	for c := 0; c < 2; c++ {
		start := int64(c) * chunkSize
		end := start + chunkSize
		chunk := payload[start:end]
		cSum := sha256.Sum256(chunk)
		if _, err := mgr.WriteChunk("tx-1", "file-1", c, start, int64(len(chunk)), hex.EncodeToString(cSum[:]), bytes.NewReader(chunk)); err != nil {
			t.Fatalf("WriteChunk %d: %v", c, err)
		}
	}

	completed, bytesDone := mgr.GetCompletedChunks("tx-1", "file-1")
	if len(completed) != 2 || bytesDone != 2*chunkSize {
		t.Fatalf("unexpected resume state: chunks=%v bytes=%d", completed, bytesDone)
	}

	// Write remaining chunks
	for c := 2; c < totalChunks; c++ {
		start := int64(c) * chunkSize
		end := start + chunkSize
		if end > int64(len(payload)) {
			end = int64(len(payload))
		}
		chunk := payload[start:end]
		cSum := sha256.Sum256(chunk)
		if _, err := mgr.WriteChunk("tx-1", "file-1", c, start, int64(len(chunk)), hex.EncodeToString(cSum[:]), bytes.NewReader(chunk)); err != nil {
			t.Fatalf("WriteChunk %d: %v", c, err)
		}
	}

	finalPath, err := mgr.FinalizeFile("tx-1", item, destDir)
	if err != nil {
		t.Fatalf("FinalizeFile: %v", err)
	}

	gotBytes, err := os.ReadFile(finalPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !bytes.Equal(gotBytes, payload) {
		t.Fatalf("final file content mismatch")
	}
}
