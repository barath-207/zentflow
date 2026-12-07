package security_test

import (
	"testing"
	"time"

	"github.com/barath-207/zentflow/backend/internal/security"
)

func TestSanitizeRelativePath(t *testing.T) {
	valid := []string{
		"report.pdf",
		"photos/2026/vacation/img01.jpg",
		"sub/dir/archive.tar.gz",
	}
	for _, p := range valid {
		if _, err := security.SanitizeRelativePath(p); err != nil {
			t.Fatalf("expected valid path %q, got error: %v", p, err)
		}
	}

	invalid := []string{
		"",
		"../secret.txt",
		"foo/../../etc/passwd",
		"/etc/shadow",
		"..\\windows\\system32",
		"C:/Windows/win.ini",
		"file\x00name.txt",
	}
	for _, p := range invalid {
		if _, err := security.SanitizeRelativePath(p); err == nil {
			t.Fatalf("expected error for malicious path %q, got nil", p)
		}
	}
}

func TestReplayGuard(t *testing.T) {
	rg := security.NewReplayGuard(1 * time.Minute)
	now := time.Now().UTC().Unix()

	if err := rg.CheckAndRecord("nonce-1234567890", now); err != nil {
		t.Fatalf("first valid nonce rejected: %v", err)
	}
	if err := rg.CheckAndRecord("nonce-1234567890", now); err == nil {
		t.Fatalf("duplicate nonce should be rejected")
	}
	if err := rg.CheckAndRecord("nonce-expired-999", now-300); err == nil {
		t.Fatalf("stale timestamp should be rejected")
	}
}
