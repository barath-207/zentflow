package transfer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/barath-207/zentflow/backend/internal/config"
	"github.com/barath-207/zentflow/backend/internal/devices"
	"github.com/barath-207/zentflow/backend/internal/events"
	"github.com/barath-207/zentflow/backend/internal/protocol"
	"github.com/barath-207/zentflow/backend/internal/security"
	"github.com/barath-207/zentflow/backend/internal/storage"
	"github.com/google/uuid"
)

var (
	ErrTransferNotFound = errors.New("transfer not found")
	ErrInvalidState     = errors.New("invalid transfer state transition")
)

type activeTransfer struct {
	record      protocol.TransferRecord
	localPaths  map[string]string // fileID -> local source path (sender side)
	cancelFunc  context.CancelFunc
	paused      atomic.Bool
	bytesAtomic atomic.Int64
	startTime   time.Time
	lastSample  time.Time
	lastBytes   int64
}

// Engine manages sending, receiving, chunk scheduling, resume state, and SHA-256 verification.
type Engine struct {
	mu           sync.RWMutex
	cfg          *config.Config
	registry     *devices.Registry
	storage      *storage.Manager
	hub          *events.Hub
	transfers    map[string]*activeTransfer
	httpClient   *http.Client
	globalSem    chan struct{}
	peerSemMu    sync.Mutex
	peerSemBytes map[string]chan struct{}
}

// NewEngine initializes the high-throughput file transfer engine.
func NewEngine(cfg *config.Config, reg *devices.Registry, store *storage.Manager, hub *events.Hub) *Engine {
	maxConc := cfg.MaxConcurrency
	if maxConc <= 0 {
		maxConc = 4
	}
	transport := &http.Transport{
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     60 * time.Second,
		DisableCompression:  true,
		WriteBufferSize:     256 * 1024,
		ReadBufferSize:      256 * 1024,
	}
	return &Engine{
		cfg:          cfg,
		registry:     reg,
		storage:      store,
		hub:          hub,
		transfers:    make(map[string]*activeTransfer),
		globalSem:    make(chan struct{}, maxConc*2),
		peerSemBytes: make(map[string]chan struct{}),
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   0,
		},
	}
}

func (e *Engine) peerSlot(peerID string) chan struct{} {
	e.peerSemMu.Lock()
	defer e.peerSemMu.Unlock()
	ch, ok := e.peerSemBytes[peerID]
	if !ok {
		limit := e.cfg.MaxConcurrency
		if limit <= 0 {
			limit = 4
		}
		ch = make(chan struct{}, limit)
		e.peerSemBytes[peerID] = ch
	}
	return ch
}

// SendItemInput specifies a local file or relative path to send.
type SendItemInput struct {
	LocalPath    string `json:"local_path"`
	RelativePath string `json:"relative_path,omitempty"`
}

// InitiateSend prepares manifest hashes and dispatches a transfer to a target peer.
func (e *Engine) InitiateSend(ctx context.Context, peerID, peerAddr, kind, textContent string, items []SendItemInput) (*protocol.TransferRecord, error) {
	peer, ok := e.registry.Get(peerID)
	if !ok && peerAddr == "" {
		return nil, errors.New("target peer not found and no manual address provided")
	}
	if peerAddr == "" {
		peerAddr = fmt.Sprintf("%s:%d", peer.PrimaryIP, peer.Port)
	}
	token, _ := e.registry.GetTrustedToken(peerID)

	transferID := "tx-" + uuid.NewString()
	now := time.Now().UTC()
	localMap := make(map[string]string)
	var manifest []protocol.FileManifestItem
	var totalBytes int64

	if kind == "text" {
		data := []byte(textContent)
		sum := sha256.Sum256(data)
		fid := "f-text-0"
		manifest = append(manifest, protocol.FileManifestItem{
			FileID:       fid,
			RelativePath: "clipboard.txt",
			Name:         "clipboard.txt",
			Size:         int64(len(data)),
			MimeType:     "text/plain; charset=utf-8",
			SHA256:       hex.EncodeToString(sum[:]),
			ChunkSize:    e.cfg.ChunkSize,
			TotalChunks:  1,
		})
		totalBytes = int64(len(data))
	} else {
		for idx, it := range items {
			info, err := os.Stat(it.LocalPath)
			if err != nil {
				return nil, fmt.Errorf("stat %s: %w", it.LocalPath, err)
			}
			if info.IsDir() {
				err = filepath.WalkDir(it.LocalPath, func(p string, d os.DirEntry, walkErr error) error {
					if walkErr != nil || d.IsDir() {
						return walkErr
					}
					rel, rErr := filepath.Rel(filepath.Dir(it.LocalPath), p)
					if rErr != nil {
						rel = d.Name()
					}
					item, fErr := buildManifestItem(fmt.Sprintf("f-%d", len(manifest)), p, filepath.ToSlash(rel), e.cfg.ChunkSize)
					if fErr != nil {
						return fErr
					}
					localMap[item.FileID] = p
					manifest = append(manifest, item)
					totalBytes += item.Size
					return nil
				})
				if err != nil {
					return nil, err
				}
				continue
			}

			rel := it.RelativePath
			if rel == "" {
				rel = filepath.Base(it.LocalPath)
			}
			item, err := buildManifestItem(fmt.Sprintf("f-%d", idx), it.LocalPath, filepath.ToSlash(rel), e.cfg.ChunkSize)
			if err != nil {
				return nil, err
			}
			localMap[item.FileID] = it.LocalPath
			manifest = append(manifest, item)
			totalBytes += item.Size
		}
	}

	if len(manifest) == 0 {
		return nil, errors.New("no files selected for transfer")
	}

	txCtx, cancel := context.WithCancel(context.Background())
	rec := protocol.TransferRecord{
		TransferID:  transferID,
		Direction:   "send",
		PeerID:      peerID,
		PeerName:    peer.DeviceName,
		PeerAddr:    peerAddr,
		Kind:        kind,
		TextContent: textContent,
		Files:       manifest,
		TotalFiles:  len(manifest),
		TotalBytes:  totalBytes,
		State:       protocol.StateQueued,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	at := &activeTransfer{
		record:     rec,
		localPaths: localMap,
		cancelFunc: cancel,
		startTime:  now,
		lastSample: now,
	}

	e.mu.Lock()
	e.transfers[transferID] = at
	e.mu.Unlock()
	e.publishState(rec)

	go e.runOutgoingTransfer(txCtx, at, token)
	return &rec, nil
}

// Retry re-queues a failed or cancelled outgoing transfer using its existing transferID for chunk resumption.
func (e *Engine) Retry(transferID string) (*protocol.TransferRecord, error) {
	e.mu.Lock()
	at, ok := e.transfers[transferID]
	if !ok {
		e.mu.Unlock()
		return nil, ErrTransferNotFound
	}
	if at.record.Direction != "send" {
		e.mu.Unlock()
		return nil, fmt.Errorf("%w: only outgoing transfers can be retried", ErrInvalidState)
	}
	if at.record.State != protocol.StateFailed && at.record.State != protocol.StateCancelled {
		e.mu.Unlock()
		return nil, fmt.Errorf("%w: cannot retry transfer in state %s", ErrInvalidState, at.record.State)
	}
	if at.cancelFunc != nil {
		at.cancelFunc()
	}
	txCtx, cancel := context.WithCancel(context.Background())
	at.cancelFunc = cancel
	at.paused.Store(false)
	at.bytesAtomic.Store(0)
	at.record.TransferredBytes = 0
	at.record.ErrorMessage = ""
	at.record.State = protocol.StateConnecting
	at.record.UpdatedAt = time.Now().UTC()
	cp := at.record
	token, _ := e.registry.GetTrustedToken(cp.PeerID)
	e.mu.Unlock()

	e.publishState(cp)
	go e.runOutgoingTransfer(txCtx, at, token)
	return &cp, nil
}

func (e *Engine) runOutgoingTransfer(ctx context.Context, at *activeTransfer, bearerToken string) {
	select {
	case e.globalSem <- struct{}{}:
		defer func() { <-e.globalSem }()
	case <-ctx.Done():
		e.updateState(at, protocol.StateCancelled)
		return
	}

	peerCh := e.peerSlot(at.record.PeerID)
	select {
	case peerCh <- struct{}{}:
		defer func() { <-peerCh }()
	case <-ctx.Done():
		e.updateState(at, protocol.StateCancelled)
		return
	}

	e.updateState(at, protocol.StateConnecting)
	baseURL := "http://" + at.record.PeerAddr

	offerBody := map[string]interface{}{
		"transfer_id":  at.record.TransferID,
		"sender_id":    e.cfg.DeviceID,
		"sender_name":  e.cfg.DeviceName,
		"kind":         at.record.Kind,
		"text_content": at.record.TextContent,
		"files":        at.record.Files,
		"total_bytes":  at.record.TotalBytes,
	}
	rawOffer, _ := json.Marshal(offerBody)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/transfers/offer", bytes.NewReader(rawOffer))
	if err != nil {
		e.failTransfer(at, err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}

	resp, err := e.httpClient.Do(req)
	if err != nil {
		e.failTransfer(at, fmt.Errorf("connect peer: %w", err))
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		e.failTransfer(at, errors.New("peer rejected authorization: pair devices first"))
		return
	}
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		e.failTransfer(at, fmt.Errorf("offer failed (%d): %s", resp.StatusCode, string(msg)))
		return
	}

	var offerResp struct {
		State     protocol.TransferState `json:"state"`
		Completed map[string][]int       `json:"completed_chunks"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&offerResp)

	if offerResp.State == protocol.StateAwaitingApproval {
		e.updateState(at, protocol.StateAwaitingApproval)
		approved, waitErr := e.waitForRemoteApproval(ctx, baseURL, at.record.TransferID, bearerToken)
		if waitErr != nil {
			e.failTransfer(at, waitErr)
			return
		}
		if !approved {
			e.updateState(at, protocol.StateCancelled)
			return
		}
	}

	if at.record.Kind == "text" {
		at.bytesAtomic.Store(at.record.TotalBytes)
		e.completeTransfer(at)
		return
	}

	e.updateState(at, protocol.StateTransferring)
	at.startTime = time.Now()
	at.lastSample = at.startTime

	type chunkTask struct {
		file       protocol.FileManifestItem
		localPath  string
		chunkIndex int
		offset     int64
		length     int64
	}

	var tasks []chunkTask
	for _, f := range at.record.Files {
		doneSet := make(map[int]bool)
		if offerResp.Completed != nil {
			for _, idx := range offerResp.Completed[f.FileID] {
				doneSet[idx] = true
			}
		}
		lp := at.localPaths[f.FileID]
		if f.Size == 0 {
			tasks = append(tasks, chunkTask{file: f, localPath: lp, chunkIndex: 0, offset: 0, length: 0})
			continue
		}
		for c := 0; c < f.TotalChunks; c++ {
			offset := int64(c) * f.ChunkSize
			length := f.ChunkSize
			if offset+length > f.Size {
				length = f.Size - offset
			}
			if doneSet[c] {
				at.bytesAtomic.Add(length)
				continue
			}
			tasks = append(tasks, chunkTask{
				file:       f,
				localPath:  lp,
				chunkIndex: c,
				offset:     offset,
				length:     length,
			})
		}
	}

	taskCh := make(chan chunkTask, len(tasks))
	for _, t := range tasks {
		taskCh <- t
	}
	close(taskCh)

	workers := e.cfg.MaxConcurrency
	if workers <= 0 {
		workers = 4
	}
	if len(tasks) < workers && len(tasks) > 0 {
		workers = len(tasks)
	}

	var wg sync.WaitGroup
	var firstErr atomic.Value

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for task := range taskCh {
				if ctx.Err() != nil || firstErr.Load() != nil {
					return
				}
				for at.paused.Load() {
					if ctx.Err() != nil {
						return
					}
					time.Sleep(100 * time.Millisecond)
				}
				if err := e.uploadSingleChunk(ctx, baseURL, at, bearerToken, task.file, task.localPath, task.chunkIndex, task.offset, task.length); err != nil {
					firstErr.CompareAndSwap(nil, err)
					return
				}
			}
		}()
	}
	wg.Wait()

	if ctx.Err() != nil {
		e.updateState(at, protocol.StateCancelled)
		return
	}
	if v := firstErr.Load(); v != nil {
		e.failTransfer(at, v.(error))
		return
	}

	e.updateState(at, protocol.StateVerifying)
	finReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/v1/transfers/%s/finalize", baseURL, at.record.TransferID), nil)
	if err != nil {
		e.failTransfer(at, err)
		return
	}
	if bearerToken != "" {
		finReq.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	finResp, err := e.httpClient.Do(finReq)
	if err != nil {
		e.failTransfer(at, fmt.Errorf("finalize request: %w", err))
		return
	}
	defer finResp.Body.Close()

	if finResp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(finResp.Body, 512))
		e.failTransfer(at, fmt.Errorf("integrity verification failed: %s", string(body)))
		return
	}

	e.completeTransfer(at)
}

func (e *Engine) uploadSingleChunk(ctx context.Context, baseURL string, at *activeTransfer, bearerToken string, file protocol.FileManifestItem, localPath string, chunkIndex int, offset, length int64) error {
	f, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer f.Close()

	hasher := sha256.New()
	if length > 0 {
		if _, err := io.CopyBuffer(hasher, io.NewSectionReader(f, offset, length), make([]byte, 128*1024)); err != nil {
			return err
		}
	}
	chunkSHA := hex.EncodeToString(hasher.Sum(nil))

	section := io.NewSectionReader(f, offset, length)
	url := fmt.Sprintf("%s/api/v1/transfers/%s/chunks/%s/%d?offset=%d&length=%d&sha256=%s",
		baseURL, at.record.TransferID, file.FileID, chunkIndex, offset, length, chunkSHA)

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, section)
	if err != nil {
		return err
	}
	req.ContentLength = length
	req.Header.Set("Content-Type", "application/octet-stream")
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}

	resp, err := e.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("chunk %d upload failed (%d): %s", chunkIndex, resp.StatusCode, string(msg))
	}

	newTotal := at.bytesAtomic.Add(length)
	e.recordProgress(at, newTotal, false)
	return nil
}

func (e *Engine) waitForRemoteApproval(ctx context.Context, baseURL, transferID, bearerToken string) (bool, error) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-ticker.C:
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/transfers/%s", baseURL, transferID), nil)
			if err != nil {
				return false, err
			}
			if bearerToken != "" {
				req.Header.Set("Authorization", "Bearer "+bearerToken)
			}
			resp, err := e.httpClient.Do(req)
			if err != nil {
				continue
			}
			var remote protocol.TransferRecord
			_ = json.NewDecoder(resp.Body).Decode(&remote)
			_ = resp.Body.Close()

			switch remote.State {
			case protocol.StateTransferring, protocol.StateCompleted:
				return true, nil
			case protocol.StateCancelled, protocol.StateFailed:
				return false, nil
			}
		}
	}
}

// RegisterIncomingOffer creates or resumes an incoming transfer on the receiver node.
func (e *Engine) RegisterIncomingOffer(senderID, senderName, kind, textContent string, transferID string, files []protocol.FileManifestItem, totalBytes int64, isTrusted bool) (*protocol.TransferRecord, map[string][]int, error) {
	if transferID == "" {
		transferID = "tx-" + uuid.NewString()
	}

	e.mu.Lock()
	if existing, ok := e.transfers[transferID]; ok {
		completed := make(map[string][]int)
		var alreadyBytes int64
		for _, f := range existing.record.Files {
			idxs, done := e.storage.GetCompletedChunks(transferID, f.FileID)
			completed[f.FileID] = idxs
			alreadyBytes += done
		}
		existing.bytesAtomic.Store(alreadyBytes)
		existing.record.TransferredBytes = alreadyBytes
		if existing.record.State == protocol.StateFailed {
			existing.record.State = protocol.StateTransferring
		}
		cp := existing.record
		e.mu.Unlock()
		return &cp, completed, nil
	}
	e.mu.Unlock()

	now := time.Now().UTC()
	initialState := protocol.StateAwaitingApproval
	if isTrusted && e.cfg.AutoAcceptTrusted {
		initialState = protocol.StateTransferring
	}

	completedMap := make(map[string][]int)
	var resumedBytes int64
	if kind != "text" {
		for _, f := range files {
			if _, err := e.storage.PrepareFile(transferID, f); err != nil {
				return nil, nil, err
			}
			idxs, done := e.storage.GetCompletedChunks(transferID, f.FileID)
			completedMap[f.FileID] = idxs
			resumedBytes += done
		}
	} else if initialState == protocol.StateTransferring {
		resumedBytes = totalBytes
		initialState = protocol.StateCompleted
	}

	rec := protocol.TransferRecord{
		TransferID:       transferID,
		Direction:        "receive",
		PeerID:           senderID,
		PeerName:         senderName,
		Kind:             kind,
		TextContent:      textContent,
		Files:            files,
		TotalFiles:       len(files),
		TotalBytes:       totalBytes,
		TransferredBytes: resumedBytes,
		State:            initialState,
		SaveDir:          e.cfg.DownloadDir,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if initialState == protocol.StateCompleted {
		rec.CompletedAt = &now
	}

	at := &activeTransfer{
		record:     rec,
		startTime:  now,
		lastSample: now,
	}
	at.bytesAtomic.Store(resumedBytes)

	e.mu.Lock()
	e.transfers[transferID] = at
	e.mu.Unlock()

	e.publishState(rec)
	return &rec, completedMap, nil
}

// AcceptIncoming approves an incoming transfer awaiting user consent.
func (e *Engine) AcceptIncoming(transferID, customSaveDir string) (*protocol.TransferRecord, error) {
	e.mu.Lock()
	at, ok := e.transfers[transferID]
	if !ok {
		e.mu.Unlock()
		return nil, ErrTransferNotFound
	}
	if customSaveDir != "" {
		at.record.SaveDir = customSaveDir
	}
	now := time.Now().UTC()
	at.startTime = now
	at.lastSample = now
	if at.record.Kind == "text" {
		at.record.State = protocol.StateCompleted
		at.record.TransferredBytes = at.record.TotalBytes
		at.record.CompletedAt = &now
	} else {
		at.record.State = protocol.StateTransferring
	}
	at.record.UpdatedAt = now
	cp := at.record
	e.mu.Unlock()

	e.publishState(cp)
	return &cp, nil
}

// ReceiveChunk writes an incoming binary chunk to disk and updates transfer telemetry.
func (e *Engine) ReceiveChunk(transferID, fileID string, chunkIndex int, offset, length int64, chunkSHA256 string, body io.Reader) error {
	e.mu.RLock()
	at, ok := e.transfers[transferID]
	e.mu.RUnlock()
	if !ok {
		return ErrTransferNotFound
	}
	if at.record.State != protocol.StateTransferring && at.record.State != protocol.StateQueued {
		return fmt.Errorf("%w: state is %s", ErrInvalidState, at.record.State)
	}

	written, err := e.storage.WriteChunk(transferID, fileID, chunkIndex, offset, length, chunkSHA256, body)
	if err != nil {
		return err
	}
	newTotal := at.bytesAtomic.Add(written)
	e.recordProgress(at, newTotal, false)
	return nil
}

// FinalizeIncoming verifies SHA-256 digests of all files in the transfer and moves them into SaveDir.
func (e *Engine) FinalizeIncoming(transferID string) (*protocol.TransferRecord, error) {
	e.mu.Lock()
	at, ok := e.transfers[transferID]
	if !ok {
		e.mu.Unlock()
		return nil, ErrTransferNotFound
	}
	at.record.State = protocol.StateVerifying
	at.record.UpdatedAt = time.Now().UTC()
	destDir := at.record.SaveDir
	if destDir == "" {
		destDir = e.cfg.DownloadDir
	}
	files := append([]protocol.FileManifestItem(nil), at.record.Files...)
	e.mu.Unlock()

	e.publishState(at.record)

	for i := range files {
		if _, err := e.storage.FinalizeFile(transferID, files[i], destDir); err != nil {
			e.failTransfer(at, err)
			return nil, err
		}
		files[i].Completed = true
	}

	e.storage.CleanupTransfer(transferID)

	e.mu.Lock()
	at.record.Files = files
	e.mu.Unlock()

	e.completeTransfer(at)
	rec, _ := e.Get(transferID)
	return &rec, nil
}

// Pause toggles pause on an active outgoing transfer.
func (e *Engine) Pause(transferID string) error {
	e.mu.Lock()
	at, ok := e.transfers[transferID]
	if !ok {
		e.mu.Unlock()
		return ErrTransferNotFound
	}
	if at.record.State != protocol.StateTransferring {
		e.mu.Unlock()
		return fmt.Errorf("%w: cannot pause transfer in state %s", ErrInvalidState, at.record.State)
	}
	at.paused.Store(true)
	at.record.State = protocol.StatePaused
	at.record.UpdatedAt = time.Now().UTC()
	cp := at.record
	e.mu.Unlock()
	e.publishState(cp)
	return nil
}

// Resume clears pause on an outgoing transfer.
func (e *Engine) Resume(transferID string) error {
	e.mu.Lock()
	at, ok := e.transfers[transferID]
	if !ok {
		e.mu.Unlock()
		return ErrTransferNotFound
	}
	if at.record.State != protocol.StatePaused {
		e.mu.Unlock()
		return fmt.Errorf("%w: cannot resume transfer in state %s", ErrInvalidState, at.record.State)
	}
	at.paused.Store(false)
	at.record.State = protocol.StateTransferring
	at.record.UpdatedAt = time.Now().UTC()
	cp := at.record
	e.mu.Unlock()
	e.publishState(cp)
	return nil
}

// Cancel aborts an active transfer and cleans up temporary files.
func (e *Engine) Cancel(transferID string) error {
	e.mu.Lock()
	at, ok := e.transfers[transferID]
	if !ok {
		e.mu.Unlock()
		return ErrTransferNotFound
	}
	if at.cancelFunc != nil {
		at.cancelFunc()
	}
	at.record.State = protocol.StateCancelled
	at.record.UpdatedAt = time.Now().UTC()
	cp := at.record
	e.mu.Unlock()

	e.storage.CleanupTransfer(transferID)
	e.publishState(cp)
	return nil
}

// Get returns a snapshot of a transfer record.
func (e *Engine) Get(transferID string) (protocol.TransferRecord, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	at, ok := e.transfers[transferID]
	if !ok {
		return protocol.TransferRecord{}, false
	}
	cp := at.record
	cp.TransferredBytes = at.bytesAtomic.Load()
	return cp, true
}

// List returns all transfers ordered newest first.
func (e *Engine) List() []protocol.TransferRecord {
	e.mu.RLock()
	out := make([]protocol.TransferRecord, 0, len(e.transfers))
	for _, at := range e.transfers {
		cp := at.record
		cp.TransferredBytes = at.bytesAtomic.Load()
		out = append(out, cp)
	}
	e.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

func (e *Engine) recordProgress(at *activeTransfer, currentBytes int64, force bool) {
	now := time.Now()
	e.mu.Lock()
	dt := now.Sub(at.lastSample).Seconds()
	if dt >= 0.2 || force {
		deltaBytes := currentBytes - at.lastBytes
		if dt > 0 && deltaBytes >= 0 {
			instSpeed := float64(deltaBytes) / dt
			at.record.CurrentSpeedBps = instSpeed
			if instSpeed > at.record.PeakSpeedBps {
				at.record.PeakSpeedBps = instSpeed
			}
		}
		totalElapsed := now.Sub(at.startTime).Seconds()
		if totalElapsed > 0 {
			at.record.AverageSpeedBps = float64(currentBytes) / totalElapsed
		}
		remaining := at.record.TotalBytes - currentBytes
		if at.record.AverageSpeedBps > 0 && remaining > 0 {
			at.record.ETASeconds = float64(remaining) / at.record.AverageSpeedBps
		} else {
			at.record.ETASeconds = 0
		}
		at.lastSample = now
		at.lastBytes = currentBytes
	}
	at.record.TransferredBytes = currentBytes
	at.record.UpdatedAt = now.UTC()
	cp := at.record
	e.mu.Unlock()

	if e.hub != nil {
		e.hub.PublishProgress(cp.TransferID, cp, force)
	}
}

func (e *Engine) updateState(at *activeTransfer, state protocol.TransferState) {
	e.mu.Lock()
	at.record.State = state
	at.record.UpdatedAt = time.Now().UTC()
	cp := at.record
	e.mu.Unlock()
	e.publishState(cp)
}

func (e *Engine) failTransfer(at *activeTransfer, err error) {
	e.mu.Lock()
	at.record.State = protocol.StateFailed
	at.record.ErrorMessage = err.Error()
	at.record.UpdatedAt = time.Now().UTC()
	cp := at.record
	e.mu.Unlock()

	if e.hub != nil {
		e.hub.Publish("transfer.failed", cp)
	}
}

func (e *Engine) completeTransfer(at *activeTransfer) {
	now := time.Now().UTC()
	e.mu.Lock()
	totalBytes := at.record.TotalBytes
	at.bytesAtomic.Store(totalBytes)
	at.record.TransferredBytes = totalBytes
	at.record.State = protocol.StateCompleted
	at.record.ETASeconds = 0
	elapsed := now.Sub(at.startTime).Seconds()
	if elapsed > 0 {
		at.record.AverageSpeedBps = float64(totalBytes) / elapsed
		if at.record.PeakSpeedBps < at.record.AverageSpeedBps {
			at.record.PeakSpeedBps = at.record.AverageSpeedBps
		}
	}
	at.record.CompletedAt = &now
	at.record.UpdatedAt = now
	cp := at.record
	e.mu.Unlock()

	if e.hub != nil {
		e.hub.Publish("transfer.completed", cp)
	}
}

func (e *Engine) publishState(rec protocol.TransferRecord) {
	if e.hub != nil {
		e.hub.Publish("transfer.updated", rec)
	}
}

func buildManifestItem(fileID, fullPath, relPath string, chunkSize int64) (protocol.FileManifestItem, error) {
	f, err := os.Open(fullPath)
	if err != nil {
		return protocol.FileManifestItem{}, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return protocol.FileManifestItem{}, err
	}

	hasher := sha256.New()
	buf := make([]byte, 512*1024)
	if _, err := io.CopyBuffer(hasher, f, buf); err != nil {
		return protocol.FileManifestItem{}, err
	}

	size := info.Size()
	totalChunks := 1
	if size > 0 && chunkSize > 0 {
		totalChunks = int((size + chunkSize - 1) / chunkSize)
	}

	mType := mime.TypeByExtension(filepath.Ext(fullPath))
	if mType == "" {
		mType = "application/octet-stream"
	}

	return protocol.FileManifestItem{
		FileID:       fileID,
		RelativePath: relPath,
		Name:         filepath.Base(fullPath),
		Size:         size,
		MimeType:     mType,
		SHA256:       hex.EncodeToString(hasher.Sum(nil)),
		ChunkSize:    chunkSize,
		TotalChunks:  totalChunks,
	}, nil
}
