import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  ChevronRight,
  FolderUp,
  HardDrive,
  Laptop,
  Pause,
  Play,
  Plus,
  QrCode,
  RefreshCw,
  RotateCcw,
  Send,
  Settings as SettingsIcon,
  ShieldCheck,
  Smartphone,
  Upload,
  Wifi,
  X,
  XCircle,
} from 'lucide-react';

export interface DeviceInfo {
  device_id: string;
  device_name: string;
  platform: string;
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
  mdns_active: boolean;
  discovery_port: number;
  service_type: string;
  local_addresses: string[];
  last_error?: string;
}

export interface SelfResponse {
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
  status: string;
  expires_at: string;
}

export interface QRPairingPayload {
  protocol_version: string;
  device_id: string;
  device_name: string;
  platform: string;
  addresses: string[];
  port: number;
  pairing_token: string;
  expires_at_unix: number;
}

export interface FileManifestItem {
  file_id: string;
  relative_path: string;
  name: string;
  size: number;
  mime_type: string;
  sha256: string;
  completed?: boolean;
}

export interface TransferRecord {
  transfer_id: string;
  direction: 'send' | 'receive';
  peer_id: string;
  peer_name: string;
  peer_addr: string;
  kind: string;
  text_content?: string;
  files: FileManifestItem[];
  total_files: number;
  total_bytes: number;
  transferred_bytes: number;
  current_speed_bps: number;
  average_speed_bps: number;
  eta_seconds: number;
  state: string;
  error_message?: string;
  save_dir?: string;
  created_at: string;
  updated_at: string;
}

export type TabKey = 'dashboard' | 'devices' | 'transfers' | 'settings';

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  const idx = Math.min(units.length - 1, Math.floor(Math.log(bytes) / Math.log(1024)));
  const val = bytes / Math.pow(1024, idx);
  return `${val >= 100 || idx === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[idx]}`;
}

export function formatSpeed(bps: number): string {
  if (!Number.isFinite(bps) || bps <= 0) return '0 B/s';
  return `${formatBytes(bps)}/s`;
}

export function formatETA(sec: number): string {
  if (!Number.isFinite(sec) || sec <= 0) return '—';
  if (sec < 60) return `${Math.ceil(sec)}s`;
  const m = Math.floor(sec / 60);
  const s = Math.ceil(sec % 60);
  return `${m}m ${s}s`;
}

export function computeTransferPercent(tx: TransferRecord): number {
  if (tx.state === 'completed') return 100;
  if (!Number.isFinite(tx.total_bytes) || tx.total_bytes <= 0) return 0;
  return Math.max(0, Math.min(100, Math.round((tx.transferred_bytes / tx.total_bytes) * 100)));
}

export function upsertTransferList(prev: TransferRecord[], incoming: TransferRecord): TransferRecord[] {
  if (!incoming?.transfer_id) return prev;
  const idx = prev.findIndex((item) => item.transfer_id === incoming.transfer_id);
  if (idx >= 0) {
    const updated = [...prev];
    updated[idx] = incoming;
    return updated;
  }
  return [incoming, ...prev];
}

export default function App() {
  const [activeTab, setActiveTab] = useState<TabKey>('dashboard');
  const [selfInfo, setSelfInfo] = useState<SelfResponse | null>(null);
  const [devices, setDevices] = useState<DeviceInfo[]>([]);
  const [transfers, setTransfers] = useState<TransferRecord[]>([]);
  const [pendingSessions, setPendingSessions] = useState<PairingSession[]>([]);
  const [qrPayload, setQrPayload] = useState<QRPairingPayload | null>(null);
  const [wsConnected, setWsConnected] = useState(false);
  const [loading, setLoading] = useState(true);
  const [bannerError, setBannerError] = useState<string | null>(null);
  const [bannerNotice, setBannerNotice] = useState<string | null>(null);

  // Pairing & manual connection state
  const [manualAddr, setManualAddr] = useState('');
  const [qrInputRaw, setQrInputRaw] = useState('');
  const [pairingInFlight, setPairingInFlight] = useState<string | null>(null);

  // Transfer composer state
  const [selectedPeerId, setSelectedPeerId] = useState('');
  const [manualPeerAddr, setManualPeerAddr] = useState('');
  const [queuedFiles, setQueuedFiles] = useState<File[]>([]);
  const [textSnippet, setTextSnippet] = useState('');
  const [sending, setSending] = useState(false);
  const [isDragging, setIsDragging] = useState(false);
  const [transferFilter, setTransferFilter] = useState<'all' | 'active' | 'completed' | 'failed'>('all');

  // Settings form state
  const [deviceNameInput, setDeviceNameInput] = useState('');
  const [downloadDirInput, setDownloadDirInput] = useState('');
  const [concurrencyInput, setConcurrencyInput] = useState(4);
  const [autoAcceptInput, setAutoAcceptInput] = useState(false);
  const [savingSettings, setSavingSettings] = useState(false);

  const fileInputRef = useRef<HTMLInputElement>(null);
  const folderInputRef = useRef<HTMLInputElement>(null);
  const dragCounterRef = useRef(0);

  const apiBase = useMemo(() => '', []);

  const notifyError = useCallback((msg: string) => {
    setBannerError(msg);
    setBannerNotice(null);
  }, []);

  const notifySuccess = useCallback((msg: string) => {
    setBannerNotice(msg);
    setBannerError(null);
  }, []);

  const refreshAll = useCallback(async () => {
    try {
      const [selfRes, devRes, txRes, pairRes] = await Promise.all([
        fetch(`${apiBase}/api/v1/device`),
        fetch(`${apiBase}/api/v1/devices`),
        fetch(`${apiBase}/api/v1/transfers`),
        fetch(`${apiBase}/api/v1/pairing/pending`),
      ]);
      if (selfRes.ok) {
        const s: SelfResponse = await selfRes.json();
        setSelfInfo(s);
        setDeviceNameInput((prev) => prev || s.device.device_name);
        setDownloadDirInput((prev) => prev || s.download_dir);
        setConcurrencyInput(s.max_concurrency || 4);
        setAutoAcceptInput(Boolean(s.auto_accept_trusted));
      }
      if (devRes.ok) {
        const d = await devRes.json();
        const list: DeviceInfo[] = Array.isArray(d.devices) ? d.devices : [];
        setDevices(list);
        if (list.length > 0) {
          setSelectedPeerId((prev) => prev || list[0].device_id);
        }
      }
      if (txRes.ok) {
        const t = await txRes.json();
        setTransfers(Array.isArray(t.transfers) ? t.transfers : []);
      }
      if (pairRes.ok) {
        const p = await pairRes.json();
        setPendingSessions(Array.isArray(p.sessions) ? p.sessions : []);
      }
      setBannerError(null);
    } catch (err) {
      notifyError(err instanceof Error ? err.message : 'Unable to reach ZentFlow daemon');
    } finally {
      setLoading(false);
    }
  }, [apiBase, notifyError]);

  const refreshQR = useCallback(async () => {
    try {
      const res = await fetch(`${apiBase}/api/v1/pairing/qr`);
      if (res.ok) {
        const payload: QRPairingPayload = await res.json();
        setQrPayload(payload);
      }
    } catch {
      // non-fatal
    }
  }, [apiBase]);

  useEffect(() => {
    refreshAll();
    refreshQR();
  }, [refreshAll, refreshQR]);

  useEffect(() => {
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const ws = new WebSocket(`${proto}//${window.location.host}/api/v1/events`);
    ws.onopen = () => setWsConnected(true);
    ws.onclose = () => setWsConnected(false);
    ws.onerror = () => setWsConnected(false);
    ws.onmessage = (evt) => {
      try {
        const msg = JSON.parse(evt.data);
        if (msg.type === 'state.snapshot') {
          if (Array.isArray(msg.payload?.devices)) setDevices(msg.payload.devices);
          if (Array.isArray(msg.payload?.transfers)) setTransfers(msg.payload.transfers);
          if (Array.isArray(msg.payload?.pending)) setPendingSessions(msg.payload.pending);
        } else if (
          msg.type === 'transfer.updated' ||
          msg.type === 'transfer.progress' ||
          msg.type === 'transfer.completed' ||
          msg.type === 'transfer.failed'
        ) {
          const rec: TransferRecord = msg.payload;
          setTransfers((prev) => upsertTransferList(prev, rec));
        } else if (msg.type === 'pairing.requested') {
          const sess: PairingSession = msg.payload;
          if (sess?.session_id) {
            setPendingSessions((prev) => {
              if (prev.some((s) => s.session_id === sess.session_id)) return prev;
              return [sess, ...prev];
            });
          }
        } else if (msg.type === 'pairing.approved' || msg.type === 'pairing.rejected') {
          const sess: PairingSession = msg.payload;
          if (sess?.session_id) {
            setPendingSessions((prev) => prev.filter((s) => s.session_id !== sess.session_id));
          }
          refreshAll();
        }
      } catch {
        // ignore malformed frame
      }
    };
    return () => {
      ws.close();
    };
  }, [refreshAll]);

  const handleManualConnect = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!manualAddr.trim()) return;
    try {
      const res = await fetch(`${apiBase}/api/v1/devices/manual`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ address: manualAddr.trim() }),
      });
      const data = await res.json();
      if (!res.ok) {
        notifyError(data.error || 'Manual connection failed');
        return;
      }
      setManualAddr('');
      notifySuccess(`Connected to ${data.device?.device_name || 'peer device'}`);
      refreshAll();
    } catch (err) {
      notifyError(err instanceof Error ? err.message : 'Network error');
    }
  };

  const handlePairDevice = async (dev: DeviceInfo) => {
    setPairingInFlight(dev.device_id);
    try {
      const addr = dev.primary_ip ? `${dev.primary_ip}:${dev.port || 45820}` : '';
      const res = await fetch(`${apiBase}/api/v1/pairing/initiate`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ peer_id: dev.device_id, peer_addr: addr }),
      });
      const data = await res.json();
      if (!res.ok && res.status !== 202) {
        notifyError(data.error || 'Pairing request failed');
      } else if (data.pin_code) {
        notifySuccess(`Pairing PIN for ${dev.device_name}: ${data.pin_code} — confirm on target device`);
      } else {
        notifySuccess(`Paired with ${dev.device_name}`);
      }
      refreshAll();
    } catch (err) {
      notifyError(err instanceof Error ? err.message : 'Pairing error');
    } finally {
      setPairingInFlight(null);
    }
  };

  const handlePairViaQRPayload = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      const parsed: QRPairingPayload = JSON.parse(qrInputRaw.trim());
      const addr = parsed.addresses?.[0] ? `${parsed.addresses[0]}:${parsed.port || 45820}` : '';
      const res = await fetch(`${apiBase}/api/v1/pairing/initiate`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          peer_id: parsed.device_id,
          peer_addr: addr,
          pairing_token: parsed.pairing_token,
        }),
      });
      const data = await res.json();
      if (!res.ok && res.status !== 202) {
        notifyError(data.error || 'QR pairing rejected');
        return;
      }
      setQrInputRaw('');
      notifySuccess(`Paired via QR token with ${parsed.device_name || parsed.device_id}`);
      refreshAll();
    } catch {
      notifyError('Invalid QR payload JSON');
    }
  };

  const handleApproveSession = async (sessionId: string) => {
    await fetch(`${apiBase}/api/v1/pairing/approve`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ session_id: sessionId }),
    });
    notifySuccess('Pairing request approved');
    refreshAll();
  };

  const handleRejectSession = async (sessionId: string) => {
    await fetch(`${apiBase}/api/v1/pairing/reject`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ session_id: sessionId }),
    });
    notifySuccess('Pairing request rejected');
    refreshAll();
  };

  const handleRevokeDevice = async (deviceId: string) => {
    const res = await fetch(`${apiBase}/api/v1/devices/${encodeURIComponent(deviceId)}`, {
      method: 'DELETE',
    });
    if (res.ok) {
      notifySuccess('Device trust revoked');
      refreshAll();
    }
  };

  const addSelectedFiles = useCallback((fileList: FileList | File[] | null) => {
    if (!fileList) return;
    const arr = Array.from(fileList);
    if (arr.length === 0) return;
    setQueuedFiles((prev) => [...prev, ...arr]);
  }, []);

  const removeQueuedFile = useCallback((index: number) => {
    setQueuedFiles((prev) => prev.filter((_, idx) => idx !== index));
  }, []);

  const startTransferWithFiles = useCallback(
    async (filesToSend: File[], textToSend: string, targetPeer?: string, targetAddrOverride?: string) => {
      if (filesToSend.length === 0 && !textToSend.trim()) {
        notifyError('Select at least one file or enter text to send');
        return;
      }
      const chosenPeerId = targetPeer ?? selectedPeerId;
      const targetDev = devices.find((d) => d.device_id === chosenPeerId);
      const resolvedAddr =
        (targetAddrOverride ?? manualPeerAddr).trim() ||
        (targetDev?.primary_ip ? `${targetDev.primary_ip}:${targetDev.port || 45820}` : '');

      if (!resolvedAddr && !chosenPeerId) {
        notifyError('Choose a target device or enter an IP:Port address');
        return;
      }

      setSending(true);
      try {
        const form = new FormData();
        form.append('peer_id', chosenPeerId || targetDev?.device_id || '');
        if (resolvedAddr) form.append('peer_addr', resolvedAddr);
        if (textToSend.trim() && filesToSend.length === 0) {
          form.append('kind', 'text');
          form.append('text_content', textToSend.trim());
        } else {
          form.append('kind', 'file');
          for (const f of filesToSend) {
            const rel = (f as File & { webkitRelativePath?: string }).webkitRelativePath || f.name;
            form.append('files', f, rel);
          }
        }

        const res = await fetch(`${apiBase}/api/v1/transfers/upload`, {
          method: 'POST',
          body: form,
        });
        const data = await res.json();
        if (!res.ok) {
          notifyError(data.error || 'Failed to initiate transfer');
          return;
        }
        setQueuedFiles([]);
        setTextSnippet('');
        notifySuccess(`Transfer ${data.transfer_id} started`);
        setActiveTab('transfers');
        refreshAll();
      } catch (err) {
        notifyError(err instanceof Error ? err.message : 'Transfer error');
      } finally {
        setSending(false);
      }
    },
    [apiBase, devices, manualPeerAddr, notifyError, notifySuccess, refreshAll, selectedPeerId]
  );

  const handleStartTransfer = async (e: React.FormEvent) => {
    e.preventDefault();
    await startTransferWithFiles(queuedFiles, textSnippet);
  };

  const handleTransferAction = async (id: string, action: 'accept' | 'pause' | 'resume' | 'retry' | 'cancel') => {
    if (action === 'cancel') {
      await fetch(`${apiBase}/api/v1/transfers/${encodeURIComponent(id)}`, { method: 'DELETE' });
    } else {
      await fetch(`${apiBase}/api/v1/transfers/${encodeURIComponent(id)}/${action}`, { method: 'POST' });
    }
    refreshAll();
  };

  const handleSaveSettings = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingSettings(true);
    try {
      const res = await fetch(`${apiBase}/api/v1/device`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          device_name: deviceNameInput.trim(),
          download_dir: downloadDirInput.trim(),
          max_concurrency: Number(concurrencyInput),
          auto_accept_trusted: Boolean(autoAcceptInput),
        }),
      });
      if (!res.ok) {
        const errData = await res.json();
        notifyError(errData.error || 'Could not update settings');
      } else {
        notifySuccess('Node settings saved');
        refreshAll();
      }
    } catch (err) {
      notifyError(err instanceof Error ? err.message : 'Failed to save settings');
    } finally {
      setSavingSettings(false);
    }
  };

  const trustedDevices = devices.filter((d) => d.trusted);
  const activeTransfers = transfers.filter((t) =>
    ['queued', 'connecting', 'awaiting_approval', 'transferring', 'paused', 'verifying'].includes(t.state)
  );
  const filteredTransfers = transfers.filter((tx) => {
    if (transferFilter === 'active') {
      return ['queued', 'connecting', 'awaiting_approval', 'transferring', 'paused', 'verifying'].includes(tx.state);
    }
    if (transferFilter === 'completed') return tx.state === 'completed';
    if (transferFilter === 'failed') return tx.state === 'failed' || tx.state === 'cancelled';
    return true;
  });

  const queuedTotalBytes = queuedFiles.reduce((acc, f) => acc + f.size, 0);

  return (
    <div
      data-testid="zentflow-shell"
      onDragEnter={(e) => {
        if (e.dataTransfer?.types?.includes('Files')) {
          dragCounterRef.current += 1;
          setIsDragging(true);
        }
      }}
      onDragLeave={() => {
        dragCounterRef.current = Math.max(0, dragCounterRef.current - 1);
        if (dragCounterRef.current === 0) {
          setIsDragging(false);
        }
      }}
      onDragOver={(e) => {
        if (e.dataTransfer?.types?.includes('Files')) {
          e.preventDefault();
        }
      }}
      onDrop={(e) => {
        if (e.dataTransfer?.files && e.dataTransfer.files.length > 0 && activeTab !== 'transfers') {
          e.preventDefault();
          dragCounterRef.current = 0;
          setIsDragging(false);
          addSelectedFiles(e.dataTransfer.files);
          setActiveTab('transfers');
        }
      }}
      className="min-h-screen bg-[#09090b] text-[#fafafa] flex flex-col"
    >
      {/* Top Bar */}
      <header className="sticky top-0 z-30 border-b border-[#27272a] bg-[#09090b]/90 backdrop-blur-md">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 h-14 flex items-center justify-between gap-4">
          <div className="flex items-center gap-3 min-w-0">
            <img src="/icon.svg" alt="ZentFlow" className="w-7 h-7 rounded-md shrink-0" />
            <span className="font-semibold tracking-tight text-sm sm:text-base">ZentFlow</span>
            <span className="text-[11px] font-mono px-2 py-0.5 rounded bg-[#18181b] text-[#a1a1aa] border border-[#27272a]">
              v2.0
            </span>
          </div>

          <nav aria-label="Primary Navigation" className="hidden md:flex items-center gap-1 overflow-x-auto">
            {(
              [
                { id: 'dashboard', label: 'Dashboard', icon: Activity },
                { id: 'devices', label: 'Devices', icon: Wifi },
                { id: 'transfers', label: 'Transfers', icon: Upload },
                { id: 'settings', label: 'Settings', icon: SettingsIcon },
              ] as const
            ).map(({ id, label, icon: Icon }) => {
              const selected = activeTab === id;
              return (
                <button
                  key={id}
                  type="button"
                  onClick={() => setActiveTab(id)}
                  className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md text-xs sm:text-sm font-medium transition-colors whitespace-nowrap ${
                    selected
                      ? 'bg-[#18181b] text-white border border-[#3f3f46]'
                      : 'text-[#a1a1aa] hover:text-white hover:bg-[#111113]'
                  }`}
                >
                  <Icon className="w-3.5 h-3.5" />
                  <span>{label}</span>
                </button>
              );
            })}
          </nav>

          <div className="flex items-center gap-2 shrink-0">
            <span
              data-testid="live-status-badge"
              className={`inline-flex items-center gap-1.5 text-xs font-mono px-2.5 py-1 rounded-full border ${
                wsConnected
                  ? 'border-[#10b981]/30 bg-[#10b981]/10 text-[#10b981]'
                  : 'border-[#27272a] bg-[#111113] text-[#71717a]'
              }`}
            >
              <span className={`w-1.5 h-1.5 rounded-full ${wsConnected ? 'bg-[#10b981]' : 'bg-[#71717a]'}`} />
              {wsConnected ? 'Live' : 'Sync'}
            </span>
            <button
              type="button"
              onClick={refreshAll}
              aria-label="Refresh status"
              className="p-1.5 rounded-md border border-[#27272a] bg-[#111113] text-[#a1a1aa] hover:text-white transition-colors"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            </button>
          </div>
        </div>
      </header>

      {/* Mobile bottom navigation */}
      <nav aria-label="Mobile navigation" className="md:hidden fixed bottom-0 inset-x-0 z-40 border-t border-[#27272a] bg-[#09090b]/95 backdrop-blur-md pb-[env(safe-area-inset-bottom)]">
        <div className="grid grid-cols-4 h-16">
          {([
            { id: 'dashboard', label: 'Home', icon: Activity },
            { id: 'devices', label: 'Devices', icon: Wifi },
            { id: 'transfers', label: 'Transfer', icon: Upload },
            { id: 'settings', label: 'Settings', icon: SettingsIcon },
          ] as const).map(({ id, label, icon: Icon }) => {
            const selected = activeTab === id;
            return (
              <button
                key={id}
                type="button"
                onClick={() => setActiveTab(id)}
                aria-current={selected ? 'page' : undefined}
                className={`flex flex-col items-center justify-center gap-1 text-[10px] font-medium transition-colors ${selected ? 'text-white' : 'text-[#71717a]'}`}
              >
                <Icon className={`w-5 h-5 ${selected ? 'text-[#3b82f6]' : ''}`} />
                <span>{label}</span>
              </button>
            );
          })}
        </div>
      </nav>

      {/* Alerts & Incoming Pairing Banners */}
      <div className="max-w-7xl w-full mx-auto px-4 sm:px-6 pt-4 space-y-2">
        {bannerError && (
          <div
            role="alert"
            className="flex items-center justify-between gap-3 px-4 py-2.5 rounded-lg border border-[#ef4444]/40 bg-[#ef4444]/10 text-xs sm:text-sm text-[#fca5a5]"
          >
            <span>{bannerError}</span>
            <button type="button" onClick={() => setBannerError(null)} className="text-[#fca5a5] hover:text-white">
              <X className="w-4 h-4" />
            </button>
          </div>
        )}
        {bannerNotice && (
          <div
            role="status"
            className="flex items-center justify-between gap-3 px-4 py-2.5 rounded-lg border border-[#3b82f6]/40 bg-[#3b82f6]/10 text-xs sm:text-sm text-[#93c5fd]"
          >
            <span>{bannerNotice}</span>
            <button type="button" onClick={() => setBannerNotice(null)} className="text-[#93c5fd] hover:text-white">
              <X className="w-4 h-4" />
            </button>
          </div>
        )}

        {pendingSessions.map((sess) => (
          <div
            key={sess.session_id}
            className="flex flex-wrap items-center justify-between gap-4 px-4 py-3 rounded-lg border border-[#3b82f6]/50 bg-[#111113]"
          >
            <div>
              <p className="text-sm font-medium text-white">
                Incoming Pairing Request from <span className="font-mono">{sess.requester_name}</span> ({sess.platform})
              </p>
              <p className="text-xs text-[#a1a1aa] mt-0.5">
                Verification PIN: <span className="font-mono text-white font-semibold tracking-wider">{sess.pin_code}</span>
              </p>
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => handleApproveSession(sess.session_id)}
                className="px-3 py-1.5 rounded-md bg-[#3b82f6] hover:bg-[#2563eb] text-white text-xs font-medium"
              >
                Approve
              </button>
              <button
                type="button"
                onClick={() => handleRejectSession(sess.session_id)}
                className="px-3 py-1.5 rounded-md border border-[#27272a] bg-[#18181b] hover:bg-[#27272a] text-[#e4e4e7] text-xs font-medium"
              >
                Reject
              </button>
            </div>
          </div>
        ))}
      </div>

      {/* Main Content */}
      <main className="flex-1 max-w-7xl w-full mx-auto px-4 sm:px-6 py-6 pb-24 md:pb-6">
        {activeTab === 'dashboard' && (
          <div className="space-y-6">
            {/* Hero Identity + KPI Strip */}
            <section className="grid grid-cols-1 md:grid-cols-4 gap-4">
              <div className="md:col-span-2 rounded-xl border border-[#27272a] bg-[#111113] p-5">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-mono uppercase tracking-wider text-[#a1a1aa]">Node Identity</span>
                  <span className="text-xs font-mono text-[#3b82f6]">{selfInfo?.device.platform || 'linux'}</span>
                </div>
                <h1 className="text-xl font-semibold mt-2 tracking-tight">
                  {selfInfo?.device.device_name || 'ZentFlow Node'}
                </h1>
                <p className="text-xs font-mono text-[#71717a] mt-1">{selfInfo?.device.device_id || 'Connecting...'}</p>
                <div className="mt-4 flex flex-wrap gap-2">
                  {(selfInfo?.discovery.local_addresses || []).length > 0 ? (
                    selfInfo?.discovery.local_addresses.map((ip) => (
                      <span
                        key={ip}
                        className="text-xs font-mono px-2.5 py-1 rounded bg-[#18181b] border border-[#27272a] text-[#e4e4e7]"
                      >
                        {ip}:{selfInfo.device.port}
                      </span>
                    ))
                  ) : (
                    <span className="text-xs text-[#71717a]">No non-loopback LAN IPv4 detected</span>
                  )}
                </div>
              </div>

              <div className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
                <span className="text-xs font-mono uppercase tracking-wider text-[#a1a1aa]">Discovered Peers</span>
                <p className="text-3xl font-semibold mt-2 font-mono">{devices.length}</p>
                <p className="text-xs text-[#71717a] mt-2">{trustedDevices.length} trusted devices</p>
              </div>

              <div className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
                <span className="text-xs font-mono uppercase tracking-wider text-[#a1a1aa]">Active Transfers</span>
                <p className="text-3xl font-semibold mt-2 font-mono">{activeTransfers.length}</p>
                <p className="text-xs text-[#71717a] mt-2">{transfers.length} total recorded</p>
              </div>
            </section>

            {/* Quick Send & Recent Activity */}
            <div className="grid grid-cols-1 lg:grid-cols-3 gap-6">
              <section className="lg:col-span-2 rounded-xl border border-[#27272a] bg-[#111113] p-5">
                <div className="flex items-center justify-between mb-4">
                  <h2 className="text-sm font-semibold tracking-tight">Recent Transfers</h2>
                  <button
                    type="button"
                    onClick={() => setActiveTab('transfers')}
                    className="text-xs text-[#3b82f6] hover:underline inline-flex items-center gap-1"
                  >
                    Open Transfer Queue <ChevronRight className="w-3.5 h-3.5" />
                  </button>
                </div>

                {transfers.length === 0 ? (
                  <div className="border border-dashed border-[#27272a] rounded-lg p-8 text-center">
                    <HardDrive className="w-6 h-6 text-[#71717a] mx-auto mb-2" />
                    <p className="text-sm text-[#a1a1aa]">No transfers yet</p>
                    <p className="text-xs text-[#71717a] mt-1">
                      Pair a device on the LAN and send files or folders directly.
                    </p>
                  </div>
                ) : (
                  <div className="space-y-3">
                    {transfers.slice(0, 6).map((tx) => {
                      const pct = computeTransferPercent(tx);
                      return (
                        <div
                          key={tx.transfer_id}
                          className="p-3.5 rounded-lg border border-[#27272a] bg-[#09090b] space-y-2"
                        >
                          <div className="flex items-center justify-between gap-2">
                            <div className="min-w-0">
                              <p className="text-sm font-medium truncate">
                                {tx.kind === 'text'
                                  ? 'Text Note'
                                  : tx.files[0]?.name || `${tx.total_files} file(s)`}
                              </p>
                              <p className="text-xs text-[#71717a] font-mono">
                                {tx.direction.toUpperCase()} · {tx.peer_name || tx.peer_addr || tx.peer_id}
                              </p>
                            </div>
                            <span className="text-xs font-mono px-2 py-0.5 rounded bg-[#18181b] border border-[#27272a] text-[#e4e4e7]">
                              {tx.state}
                            </span>
                          </div>
                          <div className="w-full h-1.5 rounded-full bg-[#18181b] overflow-hidden">
                            <div
                              className="h-full bg-[#3b82f6] transition-all duration-200"
                              style={{ width: `${pct}%` }}
                            />
                          </div>
                          <div className="flex items-center justify-between text-[11px] font-mono text-[#a1a1aa]">
                            <span>
                              {formatBytes(tx.transferred_bytes)} / {formatBytes(tx.total_bytes)} ({pct}%)
                            </span>
                            <span>
                              {tx.state === 'transferring'
                                ? `${formatSpeed(tx.current_speed_bps)} · ETA ${formatETA(tx.eta_seconds)}`
                                : formatSpeed(tx.average_speed_bps)}
                            </span>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </section>

              <section className="rounded-xl border border-[#27272a] bg-[#111113] p-5 space-y-4">
                <h2 className="text-sm font-semibold tracking-tight">Quick Connection Guide</h2>
                <ol className="space-y-3 text-xs text-[#a1a1aa] list-decimal list-inside">
                  <li>Connect both Linux, Android, or browser clients to the same local network or subnet.</li>
                  <li>Open <strong className="text-white">Devices</strong> to discover peers automatically or connect via IP:Port.</li>
                  <li>Approve the 6-digit PIN or scan the short-lived QR token to establish a trusted token.</li>
                  <li>Switch to <strong className="text-white">Transfers</strong> to stream files or folders with SHA-256 verification.</li>
                </ol>
                <div className="pt-2 border-t border-[#27272a] space-y-1.5 text-xs font-mono text-[#71717a]">
                  <div>mDNS / Multicast: {selfInfo?.discovery.multicast_active ? 'Active' : 'Fallback'}</div>
                  <div>Subnet Broadcast: {selfInfo?.discovery.broadcast_active ? 'Active' : 'Inactive'}</div>
                  <div>Chunk Size: {formatBytes(selfInfo?.chunk_size || 4194304)}</div>
                </div>
              </section>
            </div>
          </div>
        )}

        {activeTab === 'devices' && (
          <div className="grid grid-cols-1 lg:grid-cols-3 gap-6">
            {/* Discovered & Trusted Devices */}
            <section className="lg:col-span-2 rounded-xl border border-[#27272a] bg-[#111113] p-5 space-y-4">
              <div className="flex items-center justify-between">
                <h2 className="text-base font-semibold">Discovered & Trusted Devices</h2>
                <button
                  type="button"
                  onClick={refreshAll}
                  className="inline-flex items-center gap-1.5 text-xs px-3 py-1.5 rounded-md border border-[#27272a] bg-[#18181b] hover:bg-[#27272a]"
                >
                  <RefreshCw className="w-3.5 h-3.5" /> Scan LAN
                </button>
              </div>

              {devices.length === 0 ? (
                <div className="border border-dashed border-[#27272a] rounded-lg p-8 text-center">
                  <Wifi className="w-6 h-6 text-[#71717a] mx-auto mb-2" />
                  <p className="text-sm text-[#a1a1aa]">No peers discovered yet</p>
                  <p className="text-xs text-[#71717a] mt-1">
                    Ensure ZentFlow is running on the peer device, or add its IP address manually.
                  </p>
                </div>
              ) : (
                <div className="divide-y divide-[#27272a]">
                  {devices.map((dev) => (
                    <div key={dev.device_id} className="py-3.5 flex flex-wrap items-center justify-between gap-3">
                      <div className="flex items-center gap-3 min-w-0">
                        {dev.platform === 'android' ? (
                          <Smartphone className="w-4 h-4 text-[#3b82f6] shrink-0" />
                        ) : (
                          <Laptop className="w-4 h-4 text-[#a1a1aa] shrink-0" />
                        )}
                        <div className="min-w-0">
                          <div className="flex items-center gap-2">
                            <span className="text-sm font-medium truncate">{dev.device_name}</span>
                            {dev.trusted && (
                              <span className="inline-flex items-center gap-1 text-[11px] font-mono px-2 py-0.5 rounded bg-[#10b981]/10 text-[#10b981] border border-[#10b981]/30">
                                <ShieldCheck className="w-3 h-3" /> Trusted
                              </span>
                            )}
                          </div>
                          <p className="text-xs font-mono text-[#71717a]">
                            {dev.primary_ip || dev.addresses?.[0] || 'unknown'}:{dev.port || 45820} · {dev.platform}
                          </p>
                        </div>
                      </div>

                      <div className="flex items-center gap-2">
                        {!dev.trusted ? (
                          <button
                            type="button"
                            disabled={pairingInFlight === dev.device_id}
                            onClick={() => handlePairDevice(dev)}
                            className="px-3 py-1.5 rounded-md bg-[#3b82f6] hover:bg-[#2563eb] disabled:opacity-50 text-white text-xs font-medium"
                          >
                            {pairingInFlight === dev.device_id ? 'Pairing...' : 'Pair (PIN)'}
                          </button>
                        ) : (
                          <button
                            type="button"
                            onClick={() => handleRevokeDevice(dev.device_id)}
                            className="px-3 py-1.5 rounded-md border border-[#ef4444]/40 bg-[#ef4444]/10 hover:bg-[#ef4444]/20 text-[#fca5a5] text-xs font-medium"
                          >
                            Revoke Trust
                          </button>
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </section>

            {/* Manual IP & QR Pairing */}
            <div className="space-y-6">
              <section className="rounded-xl border border-[#27272a] bg-[#111113] p-5 space-y-3">
                <h3 className="text-sm font-semibold">Manual IP Connection</h3>
                <form onSubmit={handleManualConnect} className="flex gap-2">
                  <input
                    type="text"
                    value={manualAddr}
                    onChange={(e) => setManualAddr(e.target.value)}
                    placeholder="192.168.1.42:45820"
                    aria-label="Peer IP address"
                    className="flex-1 rounded-md border border-[#27272a] bg-[#09090b] px-3 py-1.5 text-xs font-mono text-white placeholder-[#71717a] focus:outline-none focus:border-[#3b82f6]"
                  />
                  <button
                    type="submit"
                    className="px-3 py-1.5 rounded-md bg-[#fafafa] text-[#09090b] hover:bg-[#e4e4e7] text-xs font-semibold"
                  >
                    Connect
                  </button>
                </form>
              </section>

              <section className="rounded-xl border border-[#27272a] bg-[#111113] p-5 space-y-3">
                <div className="flex items-center justify-between">
                  <h3 className="text-sm font-semibold inline-flex items-center gap-1.5">
                    <QrCode className="w-4 h-4 text-[#3b82f6]" /> QR Pairing Payload
                  </h3>
                  <button type="button" onClick={refreshQR} className="text-xs text-[#3b82f6] hover:underline">
                    Rotate Token
                  </button>
                </div>
                {qrPayload ? (
                  <pre className="text-[11px] font-mono bg-[#09090b] border border-[#27272a] rounded-md p-2.5 overflow-x-auto text-[#a1a1aa]">
                    {JSON.stringify(qrPayload, null, 2)}
                  </pre>
                ) : (
                  <p className="text-xs text-[#71717a]">Generating short-lived token...</p>
                )}

                <form onSubmit={handlePairViaQRPayload} className="space-y-2 pt-2 border-t border-[#27272a]">
                  <label className="block text-xs text-[#a1a1aa]">Pair using scanned peer QR JSON</label>
                  <textarea
                    rows={2}
                    value={qrInputRaw}
                    onChange={(e) => setQrInputRaw(e.target.value)}
                    placeholder='{"device_id":"...","pairing_token":"..."}'
                    className="w-full rounded-md border border-[#27272a] bg-[#09090b] p-2 text-[11px] font-mono text-white placeholder-[#71717a]"
                  />
                  <button
                    type="submit"
                    className="w-full py-1.5 rounded-md border border-[#27272a] bg-[#18181b] hover:bg-[#27272a] text-xs font-medium"
                  >
                    Verify & Pair QR
                  </button>
                </form>
              </section>
            </div>
          </div>
        )}

        {activeTab === 'transfers' && (
          <div className="grid grid-cols-1 lg:grid-cols-3 gap-6">
            {/* Send Composer */}
            <section className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
              <h2 className="text-base font-semibold mb-4">Send Files or Text</h2>
              <form onSubmit={handleStartTransfer} className="space-y-4">
                <div>
                  <label htmlFor="target-peer-select" className="block text-xs font-medium text-[#a1a1aa] mb-1">
                    Target Device
                  </label>
                  <select
                    id="target-peer-select"
                    value={selectedPeerId}
                    onChange={(e) => setSelectedPeerId(e.target.value)}
                    className="w-full rounded-md border border-[#27272a] bg-[#09090b] px-3 py-2 text-xs text-white"
                  >
                    <option value="">Select discovered peer...</option>
                    {devices.map((d) => (
                      <option key={d.device_id} value={d.device_id}>
                        {d.device_name} ({d.primary_ip || 'manual'})
                      </option>
                    ))}
                  </select>
                </div>

                <div>
                  <label htmlFor="manual-peer-addr" className="block text-xs font-medium text-[#a1a1aa] mb-1">
                    Or Direct IP:Port
                  </label>
                  <input
                    id="manual-peer-addr"
                    type="text"
                    value={manualPeerAddr}
                    onChange={(e) => setManualPeerAddr(e.target.value)}
                    placeholder="192.168.1.50:45820"
                    className="w-full rounded-md border border-[#27272a] bg-[#09090b] px-3 py-1.5 text-xs font-mono text-white placeholder-[#71717a]"
                  />
                </div>

                <div
                  data-testid="dropzone"
                  onDragEnter={(e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    dragCounterRef.current += 1;
                    setIsDragging(true);
                  }}
                  onDragLeave={(e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    dragCounterRef.current = Math.max(0, dragCounterRef.current - 1);
                    if (dragCounterRef.current === 0) {
                      setIsDragging(false);
                    }
                  }}
                  onDragOver={(e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    setIsDragging(true);
                  }}
                  onDrop={(e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    dragCounterRef.current = 0;
                    setIsDragging(false);
                    addSelectedFiles(e.dataTransfer.files);
                  }}
                  className={`border border-dashed rounded-lg p-5 text-center transition-colors ${
                    isDragging ? 'border-[#3b82f6] bg-[#3b82f6]/10' : 'border-[#27272a] bg-[#09090b]'
                  }`}
                >
                  <Upload className="w-5 h-5 text-[#a1a1aa] mx-auto mb-1.5" />
                  <p className="text-xs text-[#e4e4e7]">Drag & drop files here</p>
                  <p className="text-[11px] text-[#71717a] mt-0.5">
                    {isDragging ? 'Release to queue files' : 'Chunked SHA-256 streaming'}
                  </p>
                  <div className="mt-3 flex flex-wrap justify-center gap-2">
                    <button
                      type="button"
                      onClick={() => fileInputRef.current?.click()}
                      className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-[#18181b] hover:bg-[#27272a] border border-[#27272a] text-xs"
                    >
                      <Plus className="w-3.5 h-3.5" /> Files
                    </button>
                    <button
                      type="button"
                      onClick={() => folderInputRef.current?.click()}
                      className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-[#18181b] hover:bg-[#27272a] border border-[#27272a] text-xs"
                    >
                      <FolderUp className="w-3.5 h-3.5" /> Folder
                    </button>
                  </div>
                  <input
                    ref={fileInputRef}
                    data-testid="file-input"
                    type="file"
                    multiple
                    className="hidden"
                    onChange={(e) => addSelectedFiles(e.target.files)}
                  />
                  <input
                    ref={folderInputRef}
                    data-testid="folder-input"
                    type="file"
                    multiple
                    // @ts-expect-error webkitdirectory is standard in Chromium/WebKit
                    webkitdirectory=""
                    className="hidden"
                    onChange={(e) => addSelectedFiles(e.target.files)}
                  />
                </div>

                {queuedFiles.length > 0 && (
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between text-[11px] font-mono text-[#a1a1aa]">
                      <span>{queuedFiles.length} queued</span>
                      <span>{formatBytes(queuedTotalBytes)}</span>
                    </div>
                    <div className="space-y-1.5 max-h-36 overflow-y-auto">
                      {queuedFiles.map((f, idx) => (
                        <div
                          key={`${f.name}-${idx}`}
                          className="flex items-center justify-between text-xs bg-[#09090b] border border-[#27272a] rounded px-2.5 py-1.5"
                        >
                          <span className="truncate font-mono">{f.name}</span>
                          <div className="flex items-center gap-2 shrink-0 ml-2">
                            <span className="text-[#71717a]">{formatBytes(f.size)}</span>
                            <button
                              type="button"
                              aria-label={`Remove ${f.name}`}
                              onClick={() => removeQueuedFile(idx)}
                              className="text-[#71717a] hover:text-[#fca5a5]"
                            >
                              <X className="w-3.5 h-3.5" />
                            </button>
                          </div>
                        </div>
                      ))}
                    </div>
                  </div>
                )}

                <div>
                  <label htmlFor="text-snippet-input" className="block text-xs font-medium text-[#a1a1aa] mb-1">
                    Optional Text Note
                  </label>
                  <textarea
                    id="text-snippet-input"
                    rows={2}
                    value={textSnippet}
                    onChange={(e) => setTextSnippet(e.target.value)}
                    placeholder="Send text or clipboard snippet..."
                    className="w-full rounded-md border border-[#27272a] bg-[#09090b] p-2 text-xs text-white placeholder-[#71717a]"
                  />
                </div>

                <button
                  type="submit"
                  disabled={sending}
                  className="w-full inline-flex items-center justify-center gap-2 py-2 rounded-md bg-[#3b82f6] hover:bg-[#2563eb] disabled:opacity-50 text-white text-xs font-semibold"
                >
                  <Send className="w-3.5 h-3.5" /> {sending ? 'Dispatching...' : 'Start Transfer'}
                </button>
              </form>
            </section>

            {/* Transfer Queue */}
            <section className="lg:col-span-2 rounded-xl border border-[#27272a] bg-[#111113] p-5 space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-base font-semibold">Transfer Queue & History</h2>
                <div className="flex items-center gap-1" role="group" aria-label="Transfer filter">
                  {(
                    [
                      { id: 'all', label: 'All' },
                      { id: 'active', label: 'Active' },
                      { id: 'completed', label: 'Completed' },
                      { id: 'failed', label: 'Failed' },
                    ] as const
                  ).map((flt) => (
                    <button
                      key={flt.id}
                      type="button"
                      onClick={() => setTransferFilter(flt.id)}
                      className={`px-2.5 py-1 rounded text-xs font-medium ${
                        transferFilter === flt.id
                          ? 'bg-[#27272a] text-white'
                          : 'text-[#a1a1aa] hover:text-white hover:bg-[#18181b]'
                      }`}
                    >
                      {flt.label}
                    </button>
                  ))}
                </div>
              </div>

              {filteredTransfers.length === 0 ? (
                <div className="border border-dashed border-[#27272a] rounded-lg p-8 text-center text-xs text-[#71717a]">
                  No active or historical transfers.
                </div>
              ) : (
                <div className="space-y-3">
                  {filteredTransfers.map((tx) => {
                    const pct = computeTransferPercent(tx);
                    return (
                      <div key={tx.transfer_id} className="p-4 rounded-lg border border-[#27272a] bg-[#09090b] space-y-2.5">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div>
                            <p className="text-sm font-medium">
                              {tx.kind === 'text' ? 'Text Snippet' : tx.files[0]?.name || `${tx.total_files} files`}
                            </p>
                            <p className="text-xs font-mono text-[#71717a]">
                              {tx.direction.toUpperCase()} · {tx.peer_name || tx.peer_addr} · {formatBytes(tx.total_bytes)}
                            </p>
                          </div>

                          <div className="flex items-center gap-1.5">
                            {tx.direction === 'receive' && tx.state === 'awaiting_approval' && (
                              <button
                                type="button"
                                onClick={() => handleTransferAction(tx.transfer_id, 'accept')}
                                className="px-2.5 py-1 rounded bg-[#10b981]/20 text-[#10b981] border border-[#10b981]/40 text-xs font-medium"
                              >
                                Accept
                              </button>
                            )}
                            {tx.direction === 'send' && tx.state === 'transferring' && (
                              <button
                                type="button"
                                onClick={() => handleTransferAction(tx.transfer_id, 'pause')}
                                className="p-1.5 rounded bg-[#18181b] hover:bg-[#27272a] border border-[#27272a]"
                                title="Pause"
                              >
                                <Pause className="w-3.5 h-3.5" />
                              </button>
                            )}
                            {tx.direction === 'send' && tx.state === 'paused' && (
                              <button
                                type="button"
                                onClick={() => handleTransferAction(tx.transfer_id, 'resume')}
                                className="p-1.5 rounded bg-[#18181b] hover:bg-[#27272a] border border-[#27272a]"
                                title="Resume"
                              >
                                <Play className="w-3.5 h-3.5" />
                              </button>
                            )}
                            {tx.direction === 'send' && (tx.state === 'failed' || tx.state === 'cancelled') && (
                              <button
                                type="button"
                                onClick={() => handleTransferAction(tx.transfer_id, 'retry')}
                                className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-[#3b82f6]/20 text-[#93c5fd] border border-[#3b82f6]/40 text-xs"
                              >
                                <RotateCcw className="w-3 h-3" /> Retry
                              </button>
                            )}
                            {!['completed', 'cancelled', 'failed'].includes(tx.state) && (
                              <button
                                type="button"
                                onClick={() => handleTransferAction(tx.transfer_id, 'cancel')}
                                className="p-1.5 rounded bg-[#18181b] hover:bg-[#ef4444]/20 border border-[#27272a] text-[#fca5a5]"
                                title="Cancel"
                              >
                                <XCircle className="w-3.5 h-3.5" />
                              </button>
                            )}
                          </div>
                        </div>

                        <div className="w-full h-1.5 rounded-full bg-[#18181b] overflow-hidden">
                          <div
                            className={`h-full transition-all duration-200 ${
                              tx.state === 'failed' ? 'bg-[#ef4444]' : 'bg-[#3b82f6]'
                            }`}
                            style={{ width: `${pct}%` }}
                          />
                        </div>

                        <div className="flex flex-wrap items-center justify-between text-xs font-mono text-[#a1a1aa]">
                          <span>
                            State: <strong className="text-white">{tx.state}</strong> ({pct}%)
                          </span>
                          <span>
                            {tx.state === 'transferring'
                              ? `${formatSpeed(tx.current_speed_bps)} · ETA ${formatETA(tx.eta_seconds)}`
                              : `Avg ${formatSpeed(tx.average_speed_bps)}`}
                          </span>
                        </div>

                        {tx.kind === 'text' && tx.text_content && (
                          <pre className="text-xs bg-[#111113] border border-[#27272a] rounded p-2.5 text-[#e4e4e7] whitespace-pre-wrap">
                            {tx.text_content}
                          </pre>
                        )}
                        {tx.error_message && (
                          <p className="text-xs text-[#fca5a5] font-mono">{tx.error_message}</p>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}
            </section>
          </div>
        )}

        {activeTab === 'settings' && (
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
            <section className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
              <h2 className="text-base font-semibold mb-4">Node & Transfer Configuration</h2>
              <form onSubmit={handleSaveSettings} className="space-y-4">
                <div>
                  <label className="block text-xs font-medium text-[#a1a1aa] mb-1">Device Name</label>
                  <input
                    type="text"
                    value={deviceNameInput}
                    onChange={(e) => setDeviceNameInput(e.target.value)}
                    className="w-full rounded-md border border-[#27272a] bg-[#09090b] px-3 py-2 text-sm text-white"
                  />
                </div>

                <div>
                  <label className="block text-xs font-medium text-[#a1a1aa] mb-1">Download Directory</label>
                  <input
                    type="text"
                    value={downloadDirInput}
                    onChange={(e) => setDownloadDirInput(e.target.value)}
                    className="w-full rounded-md border border-[#27272a] bg-[#09090b] px-3 py-2 text-xs font-mono text-white"
                  />
                </div>

                <div>
                  <label className="block text-xs font-medium text-[#a1a1aa] mb-1">
                    Max Concurrent Transfers ({concurrencyInput})
                  </label>
                  <input
                    type="range"
                    min={1}
                    max={12}
                    value={concurrencyInput}
                    onChange={(e) => setConcurrencyInput(Number(e.target.value))}
                    className="w-full"
                  />
                </div>

                <label className="flex items-center gap-2.5 text-xs text-[#e4e4e7] cursor-pointer">
                  <input
                    type="checkbox"
                    checked={autoAcceptInput}
                    onChange={(e) => setAutoAcceptInput(e.target.checked)}
                    className="rounded border-[#27272a] bg-[#09090b]"
                  />
                  <span>Auto-accept incoming transfers from verified trusted devices</span>
                </label>

                <button
                  type="submit"
                  disabled={savingSettings}
                  className="px-4 py-2 rounded-md bg-[#3b82f6] hover:bg-[#2563eb] text-white text-xs font-semibold"
                >
                  {savingSettings ? 'Saving...' : 'Save Settings'}
                </button>
              </form>
            </section>

            <section className="rounded-xl border border-[#27272a] bg-[#111113] p-5 space-y-4">
              <h2 className="text-base font-semibold">Browser & Platform Capabilities</h2>
              <div className="space-y-2.5 text-xs text-[#a1a1aa]">
                <p>
                  <strong className="text-white">Browser PWA:</strong> Runs the React interface and streams files over HTTP/WebSocket to a ZentFlow Go backend. Browsers cannot broadcast raw UDP discovery beacons or run background foreground daemons when closed.
                </p>
                <p>
                  <strong className="text-white">Linux & Android Companion:</strong> Runs the native Go engine with LAN discovery, chunked SHA-256 verification, and persistent device trust.
                </p>
              </div>
              <div className="pt-3 border-t border-[#27272a] text-xs font-mono text-[#71717a] space-y-1">
                <div>Device ID: {selfInfo?.device.device_id || '—'}</div>
                <div>Protocol: {selfInfo?.device.protocol_version || '2.0'}</div>
                <div>HTTP Port: {selfInfo?.device.port || 45820}</div>
              </div>
            </section>
          </div>
        )}
      </main>
    </div>
  );
}
