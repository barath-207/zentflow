package protocol

import "time"

const (
	ProtocolVersion = "2.0"
	ServiceType     = "_zentflow._tcp.local."
	MulticastGroup  = "239.255.77.77"
	DefaultHTTPPort = 45820
	DefaultDiscPort = 45821
)

// TransferState represents the strict lifecycle states of a ZentFlow transfer.
type TransferState string

const (
	StateQueued           TransferState = "queued"
	StateConnecting       TransferState = "connecting"
	StateAwaitingApproval TransferState = "awaiting_approval"
	StateTransferring     TransferState = "transferring"
	StatePaused           TransferState = "paused"
	StateVerifying        TransferState = "verifying"
	StateCompleted        TransferState = "completed"
	StateFailed           TransferState = "failed"
	StateCancelled        TransferState = "cancelled"
)

// IsTerminal returns true if the state is a final resting state.
func (s TransferState) IsTerminal() bool {
	return s == StateCompleted || s == StateFailed || s == StateCancelled
}

// DeviceInfo describes a ZentFlow peer on the local network.
type DeviceInfo struct {
	DeviceID        string    `json:"device_id"`
	DeviceName      string    `json:"device_name"`
	Platform        string    `json:"platform"` // "android" | "linux" | "desktop"
	Addresses       []string  `json:"addresses"`
	PrimaryIP       string    `json:"primary_ip"`
	Port            int       `json:"port"`
	ProtocolVersion string    `json:"protocol_version"`
	Online          bool      `json:"online"`
	Trusted         bool      `json:"trusted"`
	LastSeen        time.Time `json:"last_seen"`
}

// DiscoveryBeacon is the compact UDP announcement packet broadcast on the LAN.
type DiscoveryBeacon struct {
	Magic           string   `json:"magic"`
	ProtocolVersion string   `json:"protocol_version"`
	DeviceID        string   `json:"device_id"`
	DeviceName      string   `json:"device_name"`
	Platform        string   `json:"platform"`
	Port            int      `json:"port"`
	Addresses       []string `json:"addresses,omitempty"`
	TimestampUnix   int64    `json:"ts"`
}

// QRPairingPayload encodes short-lived pairing metadata for QR scan fallback.
type QRPairingPayload struct {
	ProtocolVersion string   `json:"v"`
	DeviceID        string   `json:"id"`
	DeviceName      string   `json:"name"`
	Platform        string   `json:"platform"`
	Addresses       []string `json:"addrs"`
	Port            int      `json:"port"`
	PairingToken    string   `json:"token"`
	ExpiresAtUnix   int64    `json:"exp"`
}

// PairingRequest initiates trust negotiation between two peers.
type PairingRequest struct {
	RequesterID   string   `json:"requester_id"`
	RequesterName string   `json:"requester_name"`
	Platform      string   `json:"platform"`
	Addresses     []string `json:"addresses"`
	Port          int      `json:"port"`
	PairingToken  string   `json:"pairing_token,omitempty"`
	Nonce         string   `json:"nonce"`
	Timestamp     int64    `json:"timestamp"`
}

// PairingSession represents a pending or approved pairing handshake.
type PairingSession struct {
	SessionID     string    `json:"session_id"`
	RequesterID   string    `json:"requester_id"`
	RequesterName string    `json:"requester_name"`
	Platform      string    `json:"platform"`
	Addresses     []string  `json:"addresses"`
	Port          int       `json:"port"`
	PinCode       string    `json:"pin_code"`
	Status        string    `json:"status"` // "pending" | "approved" | "rejected" | "expired"
	AuthToken     string    `json:"auth_token,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// FileManifestItem describes a single file or text item inside a transfer batch.
type FileManifestItem struct {
	FileID       string `json:"file_id"`
	RelativePath string `json:"relative_path"`
	Name         string `json:"name"`
	Size         int64  `json:"size"`
	MimeType     string `json:"mime_type"`
	SHA256       string `json:"sha256"`
	ChunkSize    int64  `json:"chunk_size"`
	TotalChunks  int    `json:"total_chunks"`
	Completed    bool   `json:"completed"`
}

// TransferRecord tracks the full state, progress, and telemetry of a transfer.
type TransferRecord struct {
	TransferID       string             `json:"transfer_id"`
	Direction        string             `json:"direction"` // "send" | "receive"
	PeerID           string             `json:"peer_id"`
	PeerName         string             `json:"peer_name"`
	PeerAddr         string             `json:"peer_addr,omitempty"`
	Kind             string             `json:"kind"` // "file" | "folder" | "text"
	TextContent      string             `json:"text_content,omitempty"`
	Files            []FileManifestItem `json:"files"`
	TotalFiles       int                `json:"total_files"`
	TotalBytes       int64              `json:"total_bytes"`
	TransferredBytes int64              `json:"transferred_bytes"`
	State            TransferState      `json:"state"`
	ErrorMessage     string             `json:"error_message,omitempty"`
	CurrentSpeedBps  float64            `json:"current_speed_bps"`
	PeakSpeedBps     float64            `json:"peak_speed_bps"`
	AverageSpeedBps  float64            `json:"average_speed_bps"`
	ETASeconds       float64            `json:"eta_seconds"`
	SaveDir          string             `json:"save_dir,omitempty"`
	CreatedAt        time.Time          `json:"created_at"`
	UpdatedAt        time.Time          `json:"updated_at"`
	CompletedAt      *time.Time         `json:"completed_at,omitempty"`
}

// EventMessage is pushed over WebSocket /api/v1/events for real-time UI updates.
type EventMessage struct {
	Type      string      `json:"type"`
	Timestamp time.Time   `json:"timestamp"`
	Payload   interface{} `json:"payload"`
}
