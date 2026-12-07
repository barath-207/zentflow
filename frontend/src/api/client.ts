import {
  DeviceInfo,
  DiscoveryStatus,
  PairingSession,
  QRPairingPayload,
  SelfNodeInfo,
  TransferRecord,
} from '../types/api';

const API_BASE = '/api/v1';

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${API_BASE}${path}`, {
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers || {}),
    },
    ...init,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error(data.error || `Request failed (${res.status})`);
  }
  return data as T;
}

export const api = {
  getSelf: () => request<SelfNodeInfo>('/device'),
  updateSelf: (payload: {
    device_name?: string;
    download_dir?: string;
    auto_accept_trusted?: boolean;
  }) =>
    request<SelfNodeInfo>('/device', {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),

  listDevices: () =>
    request<{ devices: DeviceInfo[]; discovery: DiscoveryStatus }>('/devices'),

  manualConnect: (address: string) =>
    request<{ device: DeviceInfo }>('/devices/manual', {
      method: 'POST',
      body: JSON.stringify({ address }),
    }),

  renameDevice: (id: string, device_name: string) =>
    request<{ device: DeviceInfo }>(`/devices/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify({ device_name }),
    }),

  revokeDevice: (id: string) =>
    request<{ status: string }>(`/devices/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  getQR: () => request<QRPairingPayload>('/pairing/qr'),

  listPendingPairing: () =>
    request<{ sessions: PairingSession[] }>('/pairing/pending'),

  initiatePairing: (peer_id: string, peer_addr?: string, pairing_token?: string) =>
    request<PairingSession>('/pairing/initiate', {
      method: 'POST',
      body: JSON.stringify({ peer_id, peer_addr, pairing_token }),
    }),

  approvePairing: (session_id: string) =>
    request<PairingSession>('/pairing/approve', {
      method: 'POST',
      body: JSON.stringify({ session_id }),
    }),

  rejectPairing: (session_id: string) =>
    request<PairingSession>('/pairing/reject', {
      method: 'POST',
      body: JSON.stringify({ session_id }),
    }),

  listTransfers: () =>
    request<{ transfers: TransferRecord[] }>('/transfers'),

  sendFilesMultipart: async (
    peerId: string,
    peerAddr: string | undefined,
    files: File[],
    kind: 'file' | 'folder' = 'file'
  ): Promise<TransferRecord> => {
    const fd = new FormData();
    fd.append('peer_id', peerId);
    if (peerAddr) fd.append('peer_addr', peerAddr);
    fd.append('kind', kind);
    for (const file of files) {
      const rel = (file as any).webkitRelativePath || file.name;
      fd.append('files', file, rel);
    }
    const res = await fetch(`${API_BASE}/transfers/upload`, {
      method: 'POST',
      body: fd,
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      throw new Error(data.error || `Upload failed (${res.status})`);
    }
    return data as TransferRecord;
  },

  sendText: (peer_id: string, peer_addr: string | undefined, text_content: string) =>
    request<TransferRecord>('/transfers', {
      method: 'POST',
      body: JSON.stringify({
        peer_id,
        peer_addr,
        kind: 'text',
        text_content,
      }),
    }),

  acceptTransfer: (id: string, save_dir?: string) =>
    request<TransferRecord>(`/transfers/${encodeURIComponent(id)}/accept`, {
      method: 'POST',
      body: JSON.stringify({ save_dir }),
    }),

  pauseTransfer: (id: string) =>
    request<TransferRecord>(`/transfers/${encodeURIComponent(id)}/pause`, {
      method: 'POST',
    }),

  resumeTransfer: (id: string) =>
    request<TransferRecord>(`/transfers/${encodeURIComponent(id)}/resume`, {
      method: 'POST',
    }),

  cancelTransfer: (id: string) =>
    request<{ status: string }>(`/transfers/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
};
