package devices

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/barath-207/zentflow/backend/internal/events"
	"github.com/barath-207/zentflow/backend/internal/protocol"
	"github.com/barath-207/zentflow/backend/internal/security"
)

// TrustedRecord stores persistent trust metadata for a paired peer.
type TrustedRecord struct {
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	Platform   string    `json:"platform"`
	AuthToken  string    `json:"auth_token"`
	LastAddr   string    `json:"last_addr"`
	Port       int       `json:"port"`
	PairedAt   time.Time `json:"paired_at"`
}

// Registry tracks discovered LAN peers and persistent trusted devices.
type Registry struct {
	mu      sync.RWMutex
	selfID  string
	dataDir string
	hub     *events.Hub
	peers   map[string]*protocol.DeviceInfo
	trusted map[string]*TrustedRecord
}

// NewRegistry creates a peer registry backed by persistent trust storage.
func NewRegistry(selfID, dataDir string, hub *events.Hub) *Registry {
	r := &Registry{
		selfID:  selfID,
		dataDir: dataDir,
		hub:     hub,
		peers:   make(map[string]*protocol.DeviceInfo),
		trusted: make(map[string]*TrustedRecord),
	}
	r.loadTrusted()
	return r
}

func (r *Registry) trustFilePath() string {
	return filepath.Join(r.dataDir, "trusted_devices.json")
}

func (r *Registry) loadTrusted() {
	if r.dataDir == "" {
		return
	}
	raw, err := os.ReadFile(r.trustFilePath())
	if err != nil {
		return
	}
	var list []*TrustedRecord
	if json.Unmarshal(raw, &list) != nil {
		return
	}
	for _, rec := range list {
		if rec.DeviceID == "" {
			continue
		}
		r.trusted[rec.DeviceID] = rec
		r.peers[rec.DeviceID] = &protocol.DeviceInfo{
			DeviceID:        rec.DeviceID,
			DeviceName:      rec.DeviceName,
			Platform:        rec.Platform,
			Addresses:       nonEmptySlice(rec.LastAddr),
			PrimaryIP:       rec.LastAddr,
			Port:            rec.Port,
			ProtocolVersion: protocol.ProtocolVersion,
			Online:          false,
			Trusted:         true,
			LastSeen:        rec.PairedAt,
		}
	}
}

func (r *Registry) saveTrustedLocked() {
	if r.dataDir == "" {
		return
	}
	list := make([]*TrustedRecord, 0, len(r.trusted))
	for _, rec := range r.trusted {
		list = append(list, rec)
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(r.dataDir, 0o700)
	tmp := r.trustFilePath() + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, r.trustFilePath())
	}
}

// UpsertDiscovered merges a newly discovered or refreshed peer into the registry.
func (r *Registry) UpsertDiscovered(info protocol.DeviceInfo) {
	if info.DeviceID == "" || info.DeviceID == r.selfID {
		return
	}
	now := time.Now().UTC()

	r.mu.Lock()
	existing, exists := r.peers[info.DeviceID]
	tr, isTrusted := r.trusted[info.DeviceID]

	mergedAddrs := dedupeStrings(append(info.Addresses, info.PrimaryIP))
	if exists {
		mergedAddrs = dedupeStrings(append(existing.Addresses, mergedAddrs...))
	}
	primary := info.PrimaryIP
	if primary == "" && len(mergedAddrs) > 0 {
		primary = mergedAddrs[0]
	}

	name := info.DeviceName
	if isTrusted && tr.DeviceName != "" {
		name = tr.DeviceName
	}

	wasOnline := exists && existing.Online
	dev := &protocol.DeviceInfo{
		DeviceID:        info.DeviceID,
		DeviceName:      name,
		Platform:        info.Platform,
		Addresses:       mergedAddrs,
		PrimaryIP:       primary,
		Port:            info.Port,
		ProtocolVersion: protocol.ProtocolVersion,
		Online:          true,
		Trusted:         isTrusted,
		LastSeen:        now,
	}
	r.peers[info.DeviceID] = dev

	if isTrusted {
		tr.LastAddr = primary
		if info.Port > 0 {
			tr.Port = info.Port
		}
		r.saveTrustedLocked()
	}
	r.mu.Unlock()

	if r.hub != nil {
		if !exists {
			r.hub.Publish("device.discovered", dev)
		} else if !wasOnline {
			r.hub.Publish("device.online", dev)
		}
	}
}

// MarkTrusted stores a peer's cryptographic bearer token and marks it trusted.
func (r *Registry) MarkTrusted(info protocol.DeviceInfo, authToken string) {
	r.mu.Lock()
	primary := info.PrimaryIP
	if primary == "" && len(info.Addresses) > 0 {
		primary = info.Addresses[0]
	}
	r.trusted[info.DeviceID] = &TrustedRecord{
		DeviceID:   info.DeviceID,
		DeviceName: info.DeviceName,
		Platform:   info.Platform,
		AuthToken:  authToken,
		LastAddr:   primary,
		Port:       info.Port,
		PairedAt:   time.Now().UTC(),
	}
	existing, ok := r.peers[info.DeviceID]
	if !ok {
		existing = &protocol.DeviceInfo{
			DeviceID:        info.DeviceID,
			DeviceName:      info.DeviceName,
			Platform:        info.Platform,
			Addresses:       dedupeStrings(append(info.Addresses, primary)),
			PrimaryIP:       primary,
			Port:            info.Port,
			ProtocolVersion: protocol.ProtocolVersion,
			Online:          true,
			LastSeen:        time.Now().UTC(),
		}
		r.peers[info.DeviceID] = existing
	}
	existing.Trusted = true
	if info.DeviceName != "" {
		existing.DeviceName = info.DeviceName
	}
	r.saveTrustedLocked()
	snapshot := *existing
	r.mu.Unlock()

	if r.hub != nil {
		r.hub.Publish("device.trusted", snapshot)
	}
}

// Rename updates a device's friendly label locally.
func (r *Registry) Rename(deviceID, newName string) bool {
	r.mu.Lock()
	dev, ok := r.peers[deviceID]
	if !ok {
		r.mu.Unlock()
		return false
	}
	dev.DeviceName = newName
	if tr, isTr := r.trusted[deviceID]; isTr {
		tr.DeviceName = newName
		r.saveTrustedLocked()
	}
	snapshot := *dev
	r.mu.Unlock()

	if r.hub != nil {
		r.hub.Publish("device.updated", snapshot)
	}
	return true
}

// Revoke removes trust credentials for a device.
func (r *Registry) Revoke(deviceID string) bool {
	r.mu.Lock()
	_, existed := r.trusted[deviceID]
	delete(r.trusted, deviceID)
	if dev, ok := r.peers[deviceID]; ok {
		dev.Trusted = false
	}
	r.saveTrustedLocked()
	r.mu.Unlock()

	if existed && r.hub != nil {
		r.hub.Publish("device.revoked", map[string]string{"device_id": deviceID})
	}
	return existed
}

// ValidatePeerToken checks whether a bearer token belongs to any trusted device or matches specific peerID.
func (r *Registry) ValidatePeerToken(peerID, token string) (*TrustedRecord, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if peerID != "" {
		tr, ok := r.trusted[peerID]
		if !ok {
			return nil, false
		}
		if security.ConstantTimeEqual(tr.AuthToken, token) {
			cp := *tr
			return &cp, true
		}
		return nil, false
	}
	for _, tr := range r.trusted {
		if security.ConstantTimeEqual(tr.AuthToken, token) {
			cp := *tr
			return &cp, true
		}
	}
	return nil, false
}

// GetTrustedToken returns the stored bearer token for a trusted peer.
func (r *Registry) GetTrustedToken(deviceID string) (string, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	tr, ok := r.trusted[deviceID]
	if !ok {
		return "", false
	}
	return tr.AuthToken, true
}

// Get returns a snapshot of a single peer.
func (r *Registry) Get(deviceID string) (protocol.DeviceInfo, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	dev, ok := r.peers[deviceID]
	if !ok {
		return protocol.DeviceInfo{}, false
	}
	return *dev, true
}

// List returns all known devices sorted by online status, trust status, and name.
func (r *Registry) List() []protocol.DeviceInfo {
	r.mu.RLock()
	out := make([]protocol.DeviceInfo, 0, len(r.peers))
	for _, dev := range r.peers {
		out = append(out, *dev)
	}
	r.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		if out[i].Trusted != out[j].Trusted {
			return out[i].Trusted
		}
		return out[i].DeviceName < out[j].DeviceName
	})
	return out
}

// PruneStale marks devices not seen within ttl as offline and evicts untrusted stale peers.
func (r *Registry) PruneStale(ttl time.Duration) {
	now := time.Now().UTC()
	var wentOffline []protocol.DeviceInfo

	r.mu.Lock()
	for id, dev := range r.peers {
		if dev.Online && now.Sub(dev.LastSeen) > ttl {
			dev.Online = false
			wentOffline = append(wentOffline, *dev)
			if !dev.Trusted {
				delete(r.peers, id)
			}
		}
	}
	r.mu.Unlock()

	if r.hub != nil {
		for _, dev := range wentOffline {
			r.hub.Publish("device.offline", dev)
		}
	}
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}

func nonEmptySlice(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}
