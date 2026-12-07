export interface DeviceInfo {
  device_id: string;
  device_name: string;
  platform: 'android' | 'linux' | 'desktop' | string;
  addresses: string[];
  primary_ip: string;
  port: number;
  protocol_version: string;
  online: boolean;
  trusted: boolean;
  last_seen: string;
}

export interface DiscoveryStatus {
  running: boolean;
  multicast_active: boolean;
  broadcast_active: boolean;
  discovery_port: number;
  local_addresses: string[];
  last_error?: string;
}

export interface SelfNodeInfo {
  device: DeviceInfo;
  discovery: DiscoveryStatus;
  download_dir: string;
  auto_accept_trusted: boolean;
  chunk_size: number;
  max_concurrency: number;
}

export interface PairingSession {
  session_id: string;
  requester_id: string;
  requester_name: string;
  platform: string;
  addresses: string[];
  port: number;
  pin_code: string;
  status: 'pending' | 'approved' | 'rejected' | 'expired';
  auth_token?: string;
  created_at: string;
  expires_at: string;
}

export interface QRPairingPayload {
  v: string;
  id: string;
  name: string;
  platform: string;
  addrs: string[];
  port: number;
  token: string;
  exp: number;
}

export type TransferState =
  | 'queued'
  | 'connecting'
  | 'awaiting_approval'
  | 'transferring'
  | 'paused'
  | 'verifying'
  | 'completed'
  | 'failed'
  | 'cancelled';

export interface FileManifestItem {
  file_id: string;
  relative_path: string;
  name: string;
  size: number;
  mime_type: string;
  sha256: string;
  chunk_size: number;
  total_chunks: number;
  completed: boolean;
}

export interface TransferRecord {
  transfer_id: string;
  direction: 'send' | 'receive';
  peer_id: string;
  peer_name: string;
  peer_addr?: string;
  kind: 'file' | 'folder' | 'text';
  text_content?: string;
  files: FileManifestItem[];
  total_files: number;
  total_bytes: number;
  transferred_bytes: number;
  state: TransferState;
  error_message?: string;
  current_speed_bps: number;
  peak_speed_bps: number;
  average_speed_bps: number;
  eta_seconds: number;
  save_dir?: string;
  created_at: string;
  updated_at: string;
  completed_at?: string;
}

export interface EventMessage {
  type: string;
  timestamp: string;
  payload: any;
}
