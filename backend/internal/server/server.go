package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/barath-207/zentflow/backend/internal/config"
	"github.com/barath-207/zentflow/backend/internal/devices"
	"github.com/barath-207/zentflow/backend/internal/discovery"
	"github.com/barath-207/zentflow/backend/internal/events"
	"github.com/barath-207/zentflow/backend/internal/pairing"
	"github.com/barath-207/zentflow/backend/internal/protocol"
	"github.com/barath-207/zentflow/backend/internal/security"
	"github.com/barath-207/zentflow/backend/internal/transfer"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// Server exposes the ZentFlow v1 REST API, WebSocket event stream, and embedded web UI.
type Server struct {
	cfg       *config.Config
	registry  *devices.Registry
	discovery *discovery.Service
	pairing   *pairing.Manager
	transfer  *transfer.Engine
	hub       *events.Hub
	staticFS  fs.FS
	upgrader  websocket.Upgrader
	client    *http.Client
}

// New constructs an HTTP/WebSocket API server with hardened origin & CORS checks.
func New(
	cfg *config.Config,
	reg *devices.Registry,
	disc *discovery.Service,
	pair *pairing.Manager,
	tx *transfer.Engine,
	hub *events.Hub,
	staticFS fs.FS,
) *Server {
	s := &Server{
		cfg:       cfg,
		registry:  reg,
		discovery: disc,
		pairing:   pair,
		transfer:  tx,
		hub:       hub,
		staticFS:  staticFS,
		client:    &http.Client{Timeout: 10 * time.Second},
	}
	s.upgrader = websocket.Upgrader{
		CheckOrigin: s.isAllowedOrigin,
	}
	return s
}

func (s *Server) isAllowedOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		// Non-browser native clients / CLI tools omit Origin
		return true
	}
	return isLocalOrPrivateOrigin(origin)
}

func isLocalOrPrivateOrigin(origin string) bool {
	trimmed := strings.TrimSpace(origin)
	for _, prefix := range []string{"http://", "https://", "capacitor://", "app://"} {
		if strings.HasPrefix(trimmed, prefix) {
			trimmed = strings.TrimPrefix(trimmed, prefix)
			break
		}
	}
	host := trimmed
	if slashIdx := strings.IndexByte(host, '/'); slashIdx >= 0 {
		host = host[:slashIdx]
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

// Handler builds the HTTP routing tree.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Health & Node Identity
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/device", s.handleGetSelf)
	mux.HandleFunc("PATCH /api/v1/device", s.handleUpdateSelf)

	// Discovery & Peer Devices
	mux.HandleFunc("GET /api/v1/devices", s.handleListDevices)
	mux.HandleFunc("POST /api/v1/devices/manual", s.handleManualConnect)
	mux.HandleFunc("PATCH /api/v1/devices/{id}", s.handleRenameDevice)
	mux.HandleFunc("DELETE /api/v1/devices/{id}", s.handleRevokeDevice)

	// Pairing & QR Handshake
	mux.HandleFunc("GET /api/v1/pairing/qr", s.handleGetQR)
	mux.HandleFunc("GET /api/v1/pairing/pending", s.handleListPendingPairing)
	mux.HandleFunc("POST /api/v1/pairing/initiate", s.handleInitiatePairing)
	mux.HandleFunc("POST /api/v1/pairing/request", s.handleIncomingPairingRequest)
	mux.HandleFunc("POST /api/v1/pairing/approve", s.handleApprovePairing)
	mux.HandleFunc("POST /api/v1/pairing/reject", s.handleRejectPairing)
	mux.HandleFunc("GET /api/v1/pairing/sessions/{id}", s.handleGetPairingSession)

	// Transfers & Binary Chunk Streaming
	mux.HandleFunc("GET /api/v1/transfers", s.handleListTransfers)
	mux.HandleFunc("POST /api/v1/transfers", s.handleCreateTransfer)
	mux.HandleFunc("POST /api/v1/transfers/upload", s.handleBrowserMultipartSend)
	mux.HandleFunc("POST /api/v1/transfers/offer", s.handleIncomingOffer)
	mux.HandleFunc("GET /api/v1/transfers/{id}", s.handleGetTransfer)
	mux.HandleFunc("POST /api/v1/transfers/{id}/accept", s.handleAcceptTransfer)
	mux.HandleFunc("POST /api/v1/transfers/{id}/pause", s.handlePauseTransfer)
	mux.HandleFunc("POST /api/v1/transfers/{id}/resume", s.handleResumeTransfer)
	mux.HandleFunc("POST /api/v1/transfers/{id}/retry", s.handleRetryTransfer)
	mux.HandleFunc("DELETE /api/v1/transfers/{id}", s.handleCancelTransfer)
	mux.HandleFunc("PUT /api/v1/transfers/{id}/chunks/{fileId}/{chunkIndex}", s.handlePutChunk)
	mux.HandleFunc("POST /api/v1/transfers/{id}/finalize", s.handleFinalizeTransfer)

	// Real-time WebSocket Event Stream
	mux.HandleFunc("GET /api/v1/events", s.handleEventsWS)

	// Frontend SPA static files
	if s.staticFS != nil {
		fileServer := http.FileServer(http.FS(s.staticFS))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "endpoint not found"})
				return
			}
			clean := strings.TrimPrefix(r.URL.Path, "/")
			if clean == "" {
				clean = "index.html"
			}
			if _, err := fs.Stat(s.staticFS, clean); err != nil {
				r.URL.Path = "/"
			}
			fileServer.ServeHTTP(w, r)
		})
	}

	return s.withSecurityHeadersAndCORS(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":           "ok",
		"protocol_version": protocol.ProtocolVersion,
		"device_id":        s.cfg.DeviceID,
		"timestamp":        time.Now().UTC(),
	})
}

func (s *Server) handleGetSelf(w http.ResponseWriter, r *http.Request) {
	discStatus := s.discovery.GetStatus()
	primaryIP := ""
	if len(discStatus.LocalAddresses) > 0 {
		primaryIP = discStatus.LocalAddresses[0]
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"device": protocol.DeviceInfo{
			DeviceID:        s.cfg.DeviceID,
			DeviceName:      s.cfg.DeviceName,
			Platform:        s.cfg.Platform,
			Addresses:       discStatus.LocalAddresses,
			PrimaryIP:       primaryIP,
			Port:            s.cfg.Port,
			ProtocolVersion: protocol.ProtocolVersion,
			Online:          true,
			Trusted:         true,
			LastSeen:        time.Now().UTC(),
		},
		"discovery":           discStatus,
		"download_dir":        s.cfg.DownloadDir,
		"auto_accept_trusted": s.cfg.AutoAcceptTrusted,
		"chunk_size":          s.cfg.ChunkSize,
		"max_concurrency":     s.cfg.MaxConcurrency,
	})
}

func (s *Server) handleUpdateSelf(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DeviceName        *string `json:"device_name"`
		DownloadDir       *string `json:"download_dir"`
		AutoAcceptTrusted *bool   `json:"auto_accept_trusted"`
		MaxConcurrency    *int    `json:"max_concurrency"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if body.DeviceName != nil && strings.TrimSpace(*body.DeviceName) != "" {
		s.cfg.DeviceName = strings.TrimSpace(*body.DeviceName)
	}
	if body.DownloadDir != nil && strings.TrimSpace(*body.DownloadDir) != "" {
		dir := strings.TrimSpace(*body.DownloadDir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		s.cfg.DownloadDir = dir
	}
	if body.AutoAcceptTrusted != nil {
		s.cfg.AutoAcceptTrusted = *body.AutoAcceptTrusted
	}
	if body.MaxConcurrency != nil && *body.MaxConcurrency >= 1 && *body.MaxConcurrency <= 16 {
		s.cfg.MaxConcurrency = *body.MaxConcurrency
	}
	_ = s.cfg.Save()
	s.handleGetSelf(w, r)
}

func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"devices":   s.registry.List(),
		"discovery": s.discovery.GetStatus(),
	})
}

func (s *Server) handleManualConnect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Address string `json:"address"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil || strings.TrimSpace(body.Address) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "address (ip:port) is required"})
		return
	}
	addr := strings.TrimSpace(body.Address)
	if !strings.Contains(addr, ":") {
		addr = fmt.Sprintf("%s:%d", addr, protocol.DefaultHTTPPort)
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "http://"+addr+"/api/v1/device", nil)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	resp, err := s.client.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("unable to reach peer at %s: %v", addr, err)})
		return
	}
	defer resp.Body.Close()

	var remote struct {
		Device protocol.DeviceInfo `json:"device"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&remote); err != nil || remote.Device.DeviceID == "" {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "invalid peer response"})
		return
	}

	host := strings.Split(addr, ":")[0]
	remote.Device.PrimaryIP = host
	remote.Device.Addresses = append([]string{host}, remote.Device.Addresses...)
	s.registry.UpsertDiscovered(remote.Device)

	dev, _ := s.registry.Get(remote.Device.DeviceID)
	writeJSON(w, http.StatusOK, map[string]interface{}{"device": dev})
}

func (s *Server) handleRenameDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		DeviceName string `json:"device_name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil || strings.TrimSpace(body.DeviceName) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "device_name required"})
		return
	}
	if !s.registry.Rename(id, strings.TrimSpace(body.DeviceName)) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "device not found"})
		return
	}
	dev, _ := s.registry.Get(id)
	writeJSON(w, http.StatusOK, map[string]interface{}{"device": dev})
}

func (s *Server) handleRevokeDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.registry.Revoke(id) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "trusted device not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked", "device_id": id})
}

func (s *Server) handleGetQR(w http.ResponseWriter, r *http.Request) {
	addrs := discovery.LocalIPv4Addresses()
	payload, err := s.pairing.GenerateQRPayload(addrs)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleListPendingPairing(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"sessions": s.pairing.ListPending(),
	})
}

func (s *Server) handleInitiatePairing(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PeerID       string `json:"peer_id"`
		PeerAddr     string `json:"peer_addr"`
		PairingToken string `json:"pairing_token,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}

	targetAddr := body.PeerAddr
	var peer protocol.DeviceInfo
	if body.PeerID != "" {
		if p, ok := s.registry.Get(body.PeerID); ok {
			peer = p
			if targetAddr == "" && p.PrimaryIP != "" {
				targetAddr = fmt.Sprintf("%s:%d", p.PrimaryIP, p.Port)
			}
		}
	}
	if targetAddr == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "peer address unavailable"})
		return
	}

	nonce, err := security.GenerateToken(16)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	outReq := protocol.PairingRequest{
		RequesterID:   s.cfg.DeviceID,
		RequesterName: s.cfg.DeviceName,
		Platform:      s.cfg.Platform,
		Addresses:     discovery.LocalIPv4Addresses(),
		Port:          s.cfg.Port,
		PairingToken:  body.PairingToken,
		Nonce:         nonce,
		Timestamp:     time.Now().UTC().Unix(),
	}
	raw, _ := json.Marshal(outReq)

	httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, "http://"+targetAddr+"/api/v1/pairing/request", bytes.NewReader(raw))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(httpReq)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()

	var sess protocol.PairingSession
	if err := json.NewDecoder(resp.Body).Decode(&sess); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "invalid pairing response"})
		return
	}
	if resp.StatusCode >= 300 {
		writeJSON(w, resp.StatusCode, sess)
		return
	}

	if sess.Status == "approved" && sess.AuthToken != "" {
		if peer.DeviceID == "" {
			peer = protocol.DeviceInfo{
				DeviceID:   body.PeerID,
				DeviceName: "Paired Peer",
				PrimaryIP:  strings.Split(targetAddr, ":")[0],
				Port:       s.cfg.Port,
			}
		}
		s.registry.MarkTrusted(peer, sess.AuthToken)
		writeJSON(w, http.StatusOK, sess)
		return
	}

	go s.pollOutboundPairing(targetAddr, peer, sess.SessionID)
	writeJSON(w, http.StatusAccepted, sess)
}

func (s *Server) pollOutboundPairing(targetAddr string, peer protocol.DeviceInfo, sessionID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	ticker := time.NewTicker(600 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://%s/api/v1/pairing/sessions/%s", targetAddr, sessionID), nil)
			if err != nil {
				return
			}
			resp, err := s.client.Do(req)
			if err != nil {
				continue
			}
			var sess protocol.PairingSession
			_ = json.NewDecoder(resp.Body).Decode(&sess)
			_ = resp.Body.Close()

			if sess.Status == "approved" && sess.AuthToken != "" {
				if peer.DeviceID == "" {
					peer.DeviceID = sess.RequesterID
				}
				if peer.PrimaryIP == "" {
					peer.PrimaryIP = strings.Split(targetAddr, ":")[0]
				}
				if peer.Port == 0 {
					peer.Port = protocol.DefaultHTTPPort
				}
				s.registry.MarkTrusted(peer, sess.AuthToken)
				return
			}
			if sess.Status == "rejected" || sess.Status == "expired" {
				return
			}
		}
	}
}

func (s *Server) handleIncomingPairingRequest(w http.ResponseWriter, r *http.Request) {
	var req protocol.PairingRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid pairing payload"})
		return
	}
	sess, err := s.pairing.CreateIncomingRequest(req)
	if err != nil {
		code := http.StatusBadRequest
		if err == pairing.ErrRateLimited {
			code = http.StatusTooManyRequests
		}
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	status := http.StatusAccepted
	if sess.Status == "approved" {
		status = http.StatusOK
	}
	writeJSON(w, status, sess)
}

func (s *Server) handleApprovePairing(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SessionID string `json:"session_id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil || body.SessionID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "session_id required"})
		return
	}
	sess, err := s.pairing.ApproveSession(body.SessionID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleRejectPairing(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SessionID string `json:"session_id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil || body.SessionID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "session_id required"})
		return
	}
	sess, err := s.pairing.RejectSession(body.SessionID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleGetPairingSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, ok := s.pairing.GetSession(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleListTransfers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"transfers": s.transfer.List(),
	})
}

func (s *Server) handleCreateTransfer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PeerID      string                   `json:"peer_id"`
		PeerAddr    string                   `json:"peer_addr,omitempty"`
		Kind        string                   `json:"kind"`
		TextContent string                   `json:"text_content,omitempty"`
		Items       []transfer.SendItemInput `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid transfer request"})
		return
	}
	if body.Kind == "" {
		body.Kind = "file"
	}
	rec, err := s.transfer.InitiateSend(r.Context(), body.PeerID, body.PeerAddr, body.Kind, body.TextContent, body.Items)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleBrowserMultipartSend(w http.ResponseWriter, r *http.Request) {
	mr, err := r.MultipartReader()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "multipart form required"})
		return
	}

	spoolDir := filepath.Join(s.cfg.DataDir, "outbox", uuid.NewString())
	if err := os.MkdirAll(spoolDir, 0o700); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	var peerID, peerAddr, kind, textContent string
	var items []transfer.SendItemInput
	buf := make([]byte, 512*1024)

	for {
		part, pErr := mr.NextPart()
		if pErr == io.EOF {
			break
		}
		if pErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": pErr.Error()})
			return
		}

		name := part.FormName()
		if part.FileName() == "" {
			valBytes, _ := io.ReadAll(io.LimitReader(part, 1024*1024))
			val := string(valBytes)
			switch name {
			case "peer_id":
				peerID = val
			case "peer_addr":
				peerAddr = val
			case "kind":
				kind = val
			case "text_content":
				textContent = val
			}
			_ = part.Close()
			continue
		}

		relPath := part.FileName()
		safeRel, sErr := security.SanitizeRelativePath(relPath)
		if sErr != nil {
			safeRel = filepath.Base(relPath)
		}
		dstPath, jErr := security.SafeJoin(spoolDir, safeRel)
		if jErr != nil {
			_ = part.Close()
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": jErr.Error()})
			return
		}
		_ = os.MkdirAll(filepath.Dir(dstPath), 0o755)
		f, fErr := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if fErr != nil {
			_ = part.Close()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": fErr.Error()})
			return
		}
		_, cErr := io.CopyBuffer(f, part, buf)
		_ = f.Close()
		_ = part.Close()
		if cErr != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": cErr.Error()})
			return
		}
		items = append(items, transfer.SendItemInput{
			LocalPath:    dstPath,
			RelativePath: filepath.ToSlash(safeRel),
		})
	}

	if kind == "" {
		if textContent != "" && len(items) == 0 {
			kind = "text"
		} else {
			kind = "file"
		}
	}

	rec, err := s.transfer.InitiateSend(r.Context(), peerID, peerAddr, kind, textContent, items)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleIncomingOffer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TransferID  string                      `json:"transfer_id"`
		SenderID    string                      `json:"sender_id"`
		SenderName  string                      `json:"sender_name"`
		Kind        string                      `json:"kind"`
		TextContent string                      `json:"text_content"`
		Files       []protocol.FileManifestItem `json:"files"`
		TotalBytes  int64                       `json:"total_bytes"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2*1024*1024)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid offer payload"})
		return
	}

	for _, f := range body.Files {
		if _, err := security.SanitizeRelativePath(f.RelativePath); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid relative file path in offer"})
			return
		}
	}

	token := extractBearerToken(r)
	_, isTrusted := s.registry.ValidatePeerToken(body.SenderID, token)

	rec, completed, err := s.transfer.RegisterIncomingOffer(
		body.SenderID,
		body.SenderName,
		body.Kind,
		body.TextContent,
		body.TransferID,
		body.Files,
		body.TotalBytes,
		isTrusted,
	)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"transfer":         rec,
		"state":            rec.State,
		"completed_chunks": completed,
	})
}

func (s *Server) handleGetTransfer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, ok := s.transfer.Get(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "transfer not found"})
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleAcceptTransfer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		SaveDir string `json:"save_dir,omitempty"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body)
	rec, err := s.transfer.AcceptIncoming(id, body.SaveDir)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handlePauseTransfer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.transfer.Pause(id); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	rec, _ := s.transfer.Get(id)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleResumeTransfer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.transfer.Resume(id); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	rec, _ := s.transfer.Get(id)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleRetryTransfer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, err := s.transfer.Retry(id)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleCancelTransfer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.transfer.Cancel(id); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "cancelled", "transfer_id": id})
}

func (s *Server) handlePutChunk(w http.ResponseWriter, r *http.Request) {
	transferID := r.PathValue("id")
	fileID := r.PathValue("fileId")
	chunkIdx, err := strconv.Atoi(r.PathValue("chunkIndex"))
	if err != nil || chunkIdx < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid chunk index"})
		return
	}

	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid offset"})
		return
	}
	length, err := strconv.ParseInt(r.URL.Query().Get("length"), 10, 64)
	if err != nil || length < 0 || length > s.cfg.ChunkSize*2 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid or oversized chunk length"})
		return
	}
	chunkSHA := r.URL.Query().Get("sha256")

	if err := s.transfer.ReceiveChunk(transferID, fileID, chunkIdx, offset, length, chunkSHA, r.Body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"chunk_index": chunkIdx, "status": "ok"})
}

func (s *Server) handleFinalizeTransfer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, err := s.transfer.FinalizeIncoming(id)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleEventsWS(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	subID := uuid.NewString()
	sub := s.hub.Subscribe(subID)
	defer func() {
		s.hub.Unsubscribe(subID)
		_ = conn.Close()
	}()

	_ = conn.WriteJSON(protocol.EventMessage{
		Type:      "state.snapshot",
		Timestamp: time.Now().UTC(),
		Payload: map[string]interface{}{
			"devices":   s.registry.List(),
			"transfers": s.transfer.List(),
			"pending":   s.pairing.ListPending(),
		},
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	pingTicker := time.NewTicker(20 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-done:
			return
		case msg, ok := <-sub.Ch:
			if !ok {
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteJSON(msg); err != nil {
				return
			}
		case <-pingTicker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func extractBearerToken(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	return ""
}

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) withSecurityHeadersAndCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")

		origin := r.Header.Get("Origin")
		if origin != "" && isLocalOrPrivateOrigin(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
