package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	ErrPathTraversal = errors.New("path traversal or invalid relative path detected")
	ErrReplayAttack  = errors.New("replay request detected or timestamp outside window")
	ErrUnauthorized  = errors.New("unauthorized peer token")
)

// ReplayGuard prevents duplicate nonce execution within a bounded time window.
type ReplayGuard struct {
	mu     sync.Mutex
	seen   map[string]time.Time
	window time.Duration
}

// NewReplayGuard constructs a replay detector with the given validity window.
func NewReplayGuard(window time.Duration) *ReplayGuard {
	if window <= 0 {
		window = 2 * time.Minute
	}
	return &ReplayGuard{
		seen:   make(map[string]time.Time),
		window: window,
	}
}

// CheckAndRecord verifies that timestamp is fresh and nonce has not been seen before.
func (rg *ReplayGuard) CheckAndRecord(nonce string, timestampUnix int64) error {
	if len(nonce) < 8 || len(nonce) > 128 {
		return ErrReplayAttack
	}
	now := time.Now()
	ts := time.Unix(timestampUnix, 0)
	diff := now.Sub(ts)
	if diff < -rg.window || diff > rg.window {
		return ErrReplayAttack
	}

	rg.mu.Lock()
	defer rg.mu.Unlock()

	for k, exp := range rg.seen {
		if now.After(exp) {
			delete(rg.seen, k)
		}
	}

	if _, exists := rg.seen[nonce]; exists {
		return ErrReplayAttack
	}
	rg.seen[nonce] = now.Add(rg.window)
	return nil
}

// GenerateToken produces a cryptographically secure random hex token.
func GenerateToken(byteLen int) (string, error) {
	if byteLen <= 0 {
		byteLen = 32
	}
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// GeneratePinCode returns a 6-digit human-readable verification code.
func GeneratePinCode() (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	num := (uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])) % 1000000
	return fmt.Sprintf("%06d", num), nil
}

// DerivePeerToken computes a deterministic HMAC-SHA256 credential bound to peerID and masterSecret.
func DerivePeerToken(masterSecret, peerID, salt string) string {
	mac := hmac.New(sha256.New, []byte(masterSecret))
	mac.Write([]byte(peerID))
	mac.Write([]byte(":"))
	mac.Write([]byte(salt))
	return hex.EncodeToString(mac.Sum(nil))
}

// ConstantTimeEqual compares two strings in constant time to prevent timing side-channels.
func ConstantTimeEqual(a, b string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	return hmac.Equal([]byte(a), []byte(b))
}

// SanitizeRelativePath validates and cleans an incoming relative file path, rejecting traversal.
func SanitizeRelativePath(rel string) (string, error) {
	if strings.TrimSpace(rel) == "" {
		return "", ErrPathTraversal
	}
	if strings.ContainsRune(rel, '\x00') {
		return "", ErrPathTraversal
	}
	normalized := strings.ReplaceAll(rel, "\\", "/")
	if strings.HasPrefix(normalized, "/") || strings.HasPrefix(normalized, "~") {
		return "", ErrPathTraversal
	}
	// Reject Windows drive prefixes like C:/
	if len(normalized) >= 2 && normalized[1] == ':' {
		return "", ErrPathTraversal
	}
	cleaned := filepath.Clean(filepath.FromSlash(normalized))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", ErrPathTraversal
	}
	for _, part := range strings.Split(filepath.ToSlash(cleaned), "/") {
		if part == ".." {
			return "", ErrPathTraversal
		}
	}
	return cleaned, nil
}

// SafeJoin confines a relative path strictly inside baseDir.
func SafeJoin(baseDir, relPath string) (string, error) {
	cleanRel, err := SanitizeRelativePath(relPath)
	if err != nil {
		return "", err
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	target := filepath.Join(absBase, cleanRel)
	relCheck, err := filepath.Rel(absBase, target)
	if err != nil {
		return "", err
	}
	if relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", ErrPathTraversal
	}
	return target, nil
}
