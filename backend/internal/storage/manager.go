package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/barath-207/zentflow/backend/internal/protocol"
	"github.com/barath-207/zentflow/backend/internal/security"
)

// ChunkMeta records the state of a transfer's chunks on disk for crash-safe resumption.
type ChunkMeta struct {
	TransferID      string         `json:"transfer_id"`
	FileID          string         `json:"file_id"`
	RelativePath    string         `json:"relative_path"`
	ExpectedSize    int64          `json:"expected_size"`
	ExpectedSHA256  string         `json:"expected_sha256"`
	ChunkSize       int64          `json:"chunk_size"`
	TotalChunks     int            `json:"total_chunks"`
	CompletedChunks map[int]string `json:"completed_chunks"` // chunkIndex -> chunkSHA256
}

// Manager handles zero-copy chunk writes, pooled buffers, SHA-256 verification, and atomic promotion.
type Manager struct {
	mu         sync.Mutex
	stagingDir string
	bufPool    sync.Pool
}

// NewManager initializes a storage manager with a reusable buffer pool.
func NewManager(dataDir string, bufferSize int) (*Manager, error) {
	if bufferSize <= 0 {
		bufferSize = 1024 * 1024
	}
	staging := filepath.Join(dataDir, "staging")
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return nil, err
	}
	return &Manager{
		stagingDir: staging,
		bufPool: sync.Pool{
			New: func() interface{} {
				b := make([]byte, bufferSize)
				return &b
			},
		},
	}, nil
}

func (m *Manager) transferStageDir(transferID string) string {
	return filepath.Join(m.stagingDir, filepath.Base(transferID))
}

func (m *Manager) partFilePath(transferID, fileID string) string {
	return filepath.Join(m.transferStageDir(transferID), filepath.Base(fileID)+".part")
}

func (m *Manager) metaFilePath(transferID, fileID string) string {
	return filepath.Join(m.transferStageDir(transferID), filepath.Base(fileID)+".meta.json")
}

// PrepareFile initializes or loads existing resume state for a staged file.
func (m *Manager) PrepareFile(transferID string, item protocol.FileManifestItem) (*ChunkMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	dir := m.transferStageDir(transferID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}

	metaPath := m.metaFilePath(transferID, item.FileID)
	if raw, err := os.ReadFile(metaPath); err == nil {
		var existing ChunkMeta
		if json.Unmarshal(raw, &existing) == nil && existing.ExpectedSize == item.Size {
			if existing.CompletedChunks == nil {
				existing.CompletedChunks = make(map[int]string)
			}
			return &existing, nil
		}
	}

	meta := &ChunkMeta{
		TransferID:      transferID,
		FileID:          item.FileID,
		RelativePath:    item.RelativePath,
		ExpectedSize:    item.Size,
		ExpectedSHA256:  item.SHA256,
		ChunkSize:       item.ChunkSize,
		TotalChunks:     item.TotalChunks,
		CompletedChunks: make(map[int]string),
	}

	partPath := m.partFilePath(transferID, item.FileID)
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if item.Size > 0 {
		if err := f.Truncate(item.Size); err != nil {
			_ = f.Close()
			return nil, err
		}
	}
	_ = f.Close()

	if err := m.writeMetaLocked(meta); err != nil {
		return nil, err
	}
	return meta, nil
}

func (m *Manager) writeMetaLocked(meta *ChunkMeta) error {
	data, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	metaPath := m.metaFilePath(meta.TransferID, meta.FileID)
	tmp := metaPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, metaPath)
}

// WriteChunk streams a chunk from r directly to the target file offset using a pooled buffer and verifies chunk SHA-256.
func (m *Manager) WriteChunk(transferID, fileID string, chunkIndex int, offset int64, expectedLength int64, expectedChunkSHA256 string, r io.Reader) (int64, error) {
	partPath := m.partFilePath(transferID, fileID)
	f, err := os.OpenFile(partPath, os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	bufPtr := m.bufPool.Get().(*[]byte)
	defer m.bufPool.Put(bufPtr)
	buf := *bufPtr

	hasher := sha256.New()
	writer := io.NewOffsetWriter(f, offset)
	multiWriter := io.MultiWriter(writer, hasher)

	limited := io.LimitReader(r, expectedLength)
	written, err := io.CopyBuffer(multiWriter, limited, buf)
	if err != nil {
		return written, err
	}
	if written != expectedLength {
		return written, fmt.Errorf("short chunk write: got %d bytes, expected %d", written, expectedLength)
	}

	actualHash := hex.EncodeToString(hasher.Sum(nil))
	if expectedChunkSHA256 != "" && actualHash != expectedChunkSHA256 {
		return written, fmt.Errorf("chunk %d SHA-256 mismatch: expected %s, got %s", chunkIndex, expectedChunkSHA256, actualHash)
	}

	m.mu.Lock()
	metaPath := m.metaFilePath(transferID, fileID)
	if raw, err := os.ReadFile(metaPath); err == nil {
		var meta ChunkMeta
		if json.Unmarshal(raw, &meta) == nil {
			if meta.CompletedChunks == nil {
				meta.CompletedChunks = make(map[int]string)
			}
			meta.CompletedChunks[chunkIndex] = actualHash
			_ = m.writeMetaLocked(&meta)
		}
	}
	m.mu.Unlock()

	return written, nil
}

// GetCompletedChunks returns the map of already-verified chunk indices for resume negotiation.
func (m *Manager) GetCompletedChunks(transferID, fileID string) ([]int, int64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	raw, err := os.ReadFile(m.metaFilePath(transferID, fileID))
	if err != nil {
		return nil, 0
	}
	var meta ChunkMeta
	if json.Unmarshal(raw, &meta) != nil {
		return nil, 0
	}
	indices := make([]int, 0, len(meta.CompletedChunks))
	var bytesDone int64
	for idx := range meta.CompletedChunks {
		indices = append(indices, idx)
		start := int64(idx) * meta.ChunkSize
		end := start + meta.ChunkSize
		if end > meta.ExpectedSize {
			end = meta.ExpectedSize
		}
		if end > start {
			bytesDone += end - start
		}
	}
	return indices, bytesDone
}

// FinalizeFile verifies the full file SHA-256 and moves it atomically into destDir.
func (m *Manager) FinalizeFile(transferID string, item protocol.FileManifestItem, destDir string) (string, error) {
	partPath := m.partFilePath(transferID, item.FileID)
	f, err := os.Open(partPath)
	if err != nil {
		return "", err
	}

	bufPtr := m.bufPool.Get().(*[]byte)
	buf := *bufPtr
	hasher := sha256.New()
	n, err := io.CopyBuffer(hasher, f, buf)
	m.bufPool.Put(bufPtr)
	_ = f.Close()
	if err != nil {
		return "", err
	}
	if n != item.Size {
		return "", fmt.Errorf("file size mismatch: got %d, expected %d", n, item.Size)
	}

	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if item.SHA256 != "" && actualSHA != item.SHA256 {
		return "", fmt.Errorf("final SHA-256 verification failed: expected %s, got %s", item.SHA256, actualSHA)
	}

	targetPath, err := security.SafeJoin(destDir, item.RelativePath)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return "", err
	}

	targetPath = resolveCollision(targetPath)
	if err := os.Rename(partPath, targetPath); err != nil {
		// Cross-device rename fallback (e.g., staging on /tmp, destination on /home or SD card)
		if copyErr := copyAndRemove(partPath, targetPath, buf); copyErr != nil {
			return "", copyErr
		}
	}

	_ = os.Remove(m.metaFilePath(transferID, item.FileID))
	return targetPath, nil
}

// CleanupTransfer removes temporary staging files for cancelled or completed transfers.
func (m *Manager) CleanupTransfer(transferID string) {
	_ = os.RemoveAll(m.transferStageDir(transferID))
}

func resolveCollision(path string) string {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}
	ext := filepath.Ext(path)
	base := path[:len(path)-len(ext)]
	for i := 1; i < 10000; i++ {
		candidate := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return path
}

func copyAndRemove(src, dst string, buf []byte) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.CopyBuffer(out, in, buf); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Remove(src)
}
