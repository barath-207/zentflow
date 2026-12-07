package pairing

import (
	"errors"
	"sync"
	"time"

	"github.com/barath-207/zentflow/backend/internal/config"
	"github.com/barath-207/zentflow/backend/internal/devices"
	"github.com/barath-207/zentflow/backend/internal/events"
	"github.com/barath-207/zentflow/backend/internal/protocol"
	"github.com/barath-207/zentflow/backend/internal/security"
	"github.com/google/uuid"
)

var (
	ErrSessionNotFound = errors.New("pairing session not found")
	ErrSessionExpired  = errors.New("pairing session expired")
	ErrRateLimited     = errors.New("too many pairing attempts; try again later")
)

const maxPairingAttemptsPerMinute = 10

// Manager orchestrates short-lived pairing sessions, PIN verification with rate-limiting, and QR handshakes.
type Manager struct {
	mu          sync.Mutex
	cfg         *config.Config
	registry    *devices.Registry
	hub         *events.Hub
	replay      *security.ReplayGuard
	sessions    map[string]*protocol.PairingSession
	attempts    []time.Time
	qrToken     string
	qrExpiresAt time.Time
}

// NewManager initializes a pairing manager.
func NewManager(cfg *config.Config, reg *devices.Registry, hub *events.Hub) *Manager {
	return &Manager{
		cfg:      cfg,
		registry: reg,
		hub:      hub,
		replay:   security.NewReplayGuard(3 * time.Minute),
		sessions: make(map[string]*protocol.PairingSession),
	}
}

func (m *Manager) allowAttemptLocked(now time.Time) bool {
	cutoff := now.Add(-1 * time.Minute)
	kept := m.attempts[:0]
	for _, t := range m.attempts {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	m.attempts = kept
	if len(m.attempts) >= maxPairingAttemptsPerMinute {
		return false
	}
	m.attempts = append(m.attempts, now)
	return true
}

// GenerateQRPayload issues a short-lived (5 minute) QR payload with an ephemeral pairing token.
func (m *Manager) GenerateQRPayload(localAddrs []string) (protocol.QRPairingPayload, error) {
	tok, err := security.GenerateToken(24)
	if err != nil {
		return protocol.QRPairingPayload{}, err
	}
	exp := time.Now().UTC().Add(5 * time.Minute)

	m.mu.Lock()
	m.qrToken = tok
	m.qrExpiresAt = exp
	m.mu.Unlock()

	return protocol.QRPairingPayload{
		ProtocolVersion: protocol.ProtocolVersion,
		DeviceID:        m.cfg.DeviceID,
		DeviceName:      m.cfg.DeviceName,
		Platform:        m.cfg.Platform,
		Addresses:       localAddrs,
		Port:            m.cfg.Port,
		PairingToken:    tok,
		ExpiresAtUnix:   exp.Unix(),
	}, nil
}

// CreateIncomingRequest validates an incoming pairing request and creates an approval session (or auto-approves valid QR token).
func (m *Manager) CreateIncomingRequest(req protocol.PairingRequest) (*protocol.PairingSession, error) {
	now := time.Now().UTC()

	m.mu.Lock()
	if !m.allowAttemptLocked(now) {
		m.mu.Unlock()
		return nil, ErrRateLimited
	}
	m.mu.Unlock()

	if req.RequesterID == "" || req.RequesterName == "" {
		return nil, errors.New("requester_id and requester_name are required")
	}
	if err := m.replay.CheckAndRecord(req.Nonce, req.Timestamp); err != nil {
		return nil, err
	}

	pin, err := security.GeneratePinCode()
	if err != nil {
		return nil, err
	}

	sess := &protocol.PairingSession{
		SessionID:     uuid.NewString(),
		RequesterID:   req.RequesterID,
		RequesterName: req.RequesterName,
		Platform:      req.Platform,
		Addresses:     req.Addresses,
		Port:          req.Port,
		PinCode:       pin,
		Status:        "pending",
		CreatedAt:     now,
		ExpiresAt:     now.Add(2 * time.Minute),
	}

	primary := ""
	if len(req.Addresses) > 0 {
		primary = req.Addresses[0]
	}
	m.registry.UpsertDiscovered(protocol.DeviceInfo{
		DeviceID:   req.RequesterID,
		DeviceName: req.RequesterName,
		Platform:   req.Platform,
		Addresses:  req.Addresses,
		PrimaryIP:  primary,
		Port:       req.Port,
	})

	m.mu.Lock()
	qrMatch := req.PairingToken != "" &&
		m.qrToken != "" &&
		now.Before(m.qrExpiresAt) &&
		security.ConstantTimeEqual(req.PairingToken, m.qrToken)
	if qrMatch {
		m.qrToken = ""
	}
	m.sessions[sess.SessionID] = sess
	m.mu.Unlock()

	if qrMatch {
		return m.ApproveSession(sess.SessionID)
	}

	if m.hub != nil {
		m.hub.Publish("pairing.requested", sess)
	}
	return sess, nil
}

// ApproveSession approves a pending pairing request, derives a mutual bearer token, and persists trust.
func (m *Manager) ApproveSession(sessionID string) (*protocol.PairingSession, error) {
	m.mu.Lock()
	sess, ok := m.sessions[sessionID]
	if !ok {
		m.mu.Unlock()
		return nil, ErrSessionNotFound
	}
	if time.Now().UTC().After(sess.ExpiresAt) {
		sess.Status = "expired"
		m.mu.Unlock()
		return nil, ErrSessionExpired
	}

	token := security.DerivePeerToken(m.cfg.MasterSecret, sess.RequesterID, sess.SessionID)
	sess.Status = "approved"
	sess.AuthToken = token
	cp := *sess
	m.mu.Unlock()

	primary := ""
	if len(cp.Addresses) > 0 {
		primary = cp.Addresses[0]
	}
	m.registry.MarkTrusted(protocol.DeviceInfo{
		DeviceID:   cp.RequesterID,
		DeviceName: cp.RequesterName,
		Platform:   cp.Platform,
		Addresses:  cp.Addresses,
		PrimaryIP:  primary,
		Port:       cp.Port,
	}, token)

	if m.hub != nil {
		m.hub.Publish("pairing.approved", cp)
	}
	return &cp, nil
}

// RejectSession denies a pending pairing request.
func (m *Manager) RejectSession(sessionID string) (*protocol.PairingSession, error) {
	m.mu.Lock()
	sess, ok := m.sessions[sessionID]
	if !ok {
		m.mu.Unlock()
		return nil, ErrSessionNotFound
	}
	sess.Status = "rejected"
	cp := *sess
	m.mu.Unlock()

	if m.hub != nil {
		m.hub.Publish("pairing.rejected", cp)
	}
	return &cp, nil
}

// GetSession fetches the current state of a pairing session.
func (m *Manager) GetSession(sessionID string) (*protocol.PairingSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sess, ok := m.sessions[sessionID]
	if !ok {
		return nil, false
	}
	if sess.Status == "pending" && time.Now().UTC().After(sess.ExpiresAt) {
		sess.Status = "expired"
	}
	cp := *sess
	return &cp, true
}

// ListPending returns all active non-expired pending pairing sessions.
func (m *Manager) ListPending() []protocol.PairingSession {
	now := time.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []protocol.PairingSession
	for _, sess := range m.sessions {
		if sess.Status == "pending" {
			if now.After(sess.ExpiresAt) {
				sess.Status = "expired"
			} else {
				out = append(out, *sess)
			}
		}
	}
	return out
}
