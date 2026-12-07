package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Config holds runtime configuration for a ZentFlow node.
type Config struct {
	DeviceID          string `json:"device_id"`
	DeviceName        string `json:"device_name"`
	Platform          string `json:"platform"`
	ListenAddr        string `json:"listen_addr"`
	Port              int    `json:"port"`
	DiscoveryPort     int    `json:"discovery_port"`
	DataDir           string `json:"data_dir"`
	DownloadDir       string `json:"download_dir"`
	ChunkSize         int64  `json:"chunk_size"`
	BufferSize        int    `json:"buffer_size"`
	MaxConcurrency    int    `json:"max_concurrency"`
	AutoAcceptTrusted bool   `json:"auto_accept_trusted"`
	OpenBrowser       bool   `json:"open_browser"`
	MasterSecret      string `json:"-"`
}

// DefaultConfig creates a sensible default configuration for the host platform.
func DefaultConfig(baseDir string) (*Config, error) {
	if baseDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = os.TempDir()
		}
		baseDir = filepath.Join(home, ".zentflow")
	}

	downloadDir := filepath.Join(baseDir, "downloads")
	if home, err := os.UserHomeDir(); err == nil && runtime.GOOS == "linux" {
		downloadDir = filepath.Join(home, "Downloads", "ZentFlow")
	}

	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(downloadDir, 0o755); err != nil {
		return nil, err
	}

	cfgPath := filepath.Join(baseDir, "config.json")
	if data, err := os.ReadFile(cfgPath); err == nil {
		var loaded Config
		if json.Unmarshal(data, &loaded) == nil && loaded.DeviceID != "" {
			if loaded.ChunkSize <= 0 {
				loaded.ChunkSize = 4 * 1024 * 1024
			}
			if loaded.BufferSize <= 0 {
				loaded.BufferSize = 1024 * 1024
			}
			if loaded.MaxConcurrency <= 0 {
				loaded.MaxConcurrency = 4
			}
			if loaded.DiscoveryPort <= 0 {
				loaded.DiscoveryPort = 45821
			}
			if loaded.Port <= 0 {
				loaded.Port = 45820
			}
			if loaded.DownloadDir == "" {
				loaded.DownloadDir = downloadDir
			}
			if loaded.MasterSecret == "" {
				secret, sErr := randomHex(32)
				if sErr == nil {
					loaded.MasterSecret = secret
				}
			}
			_ = os.MkdirAll(loaded.DownloadDir, 0o755)
			return &loaded, nil
		}
	}

	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		hostname = "ZentFlow-Node"
	}

	platform := runtime.GOOS
	if platform != "android" && platform != "linux" {
		platform = "linux"
	}

	devID, err := randomHex(12)
	if err != nil {
		return nil, err
	}
	secret, err := randomHex(32)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		DeviceID:          "zf-" + devID,
		DeviceName:        hostname,
		Platform:          platform,
		ListenAddr:        "0.0.0.0",
		Port:              45820,
		DiscoveryPort:     45821,
		DataDir:           baseDir,
		DownloadDir:       downloadDir,
		ChunkSize:         4 * 1024 * 1024,
		BufferSize:        1024 * 1024,
		MaxConcurrency:    4,
		AutoAcceptTrusted: false, // Explicit safe default: user opts in to auto-accept per trusted device/session
		OpenBrowser:       false,
		MasterSecret:      secret,
	}

	_ = cfg.Save()
	return cfg, nil
}

// Save persists the configuration atomically to disk.
func (c *Config) Save() error {
	if c.DataDir == "" {
		return nil
	}
	if err := os.MkdirAll(c.DataDir, 0o700); err != nil {
		return err
	}
	type diskConfig struct {
		DeviceID          string `json:"device_id"`
		DeviceName        string `json:"device_name"`
		Platform          string `json:"platform"`
		ListenAddr        string `json:"listen_addr"`
		Port              int    `json:"port"`
		DiscoveryPort     int    `json:"discovery_port"`
		DataDir           string `json:"data_dir"`
		DownloadDir       string `json:"download_dir"`
		ChunkSize         int64  `json:"chunk_size"`
		BufferSize        int    `json:"buffer_size"`
		MaxConcurrency    int    `json:"max_concurrency"`
		AutoAcceptTrusted bool   `json:"auto_accept_trusted"`
		OpenBrowser       bool   `json:"open_browser"`
		MasterSecret      string `json:"master_secret"`
	}
	data, err := json.MarshalIndent(diskConfig{
		DeviceID:          c.DeviceID,
		DeviceName:        c.DeviceName,
		Platform:          c.Platform,
		ListenAddr:        c.ListenAddr,
		Port:              c.Port,
		DiscoveryPort:     c.DiscoveryPort,
		DataDir:           c.DataDir,
		DownloadDir:       c.DownloadDir,
		ChunkSize:         c.ChunkSize,
		BufferSize:        c.BufferSize,
		MaxConcurrency:    c.MaxConcurrency,
		AutoAcceptTrusted: c.AutoAcceptTrusted,
		OpenBrowser:       c.OpenBrowser,
		MasterSecret:      c.MasterSecret,
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(c.DataDir, "config.json.tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(c.DataDir, "config.json"))
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
