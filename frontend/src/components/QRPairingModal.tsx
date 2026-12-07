import React, { useEffect, useState } from 'react';
import { QRCodeSVG } from 'qrcode.react';
import { X, RefreshCw, Shield, Terminal } from 'lucide-react';
import { QRPairingPayload } from '../types/api';
import { api } from '../api/client';

interface QRPairingModalProps {
  open: boolean;
  onClose: () => void;
  onManualConnect: (address: string) => Promise<void>;
  onQRTokenPair: (peerAddr: string, token: string, peerId: string) => Promise<void>;
}

export const QRPairingModal: React.FC<QRPairingModalProps> = ({
  open,
  onClose,
  onManualConnect,
  onQRTokenPair,
}) => {
  const [qr, setQr] = useState<QRPairingPayload | null>(null);
  const [manualIP, setManualIP] = useState('');
  const [qrInput, setQrInput] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const loadQR = async () => {
    try {
      setError('');
      const data = await api.getQR();
      setQr(data);
    } catch (e: any) {
      setError(e.message || 'Failed to generate pairing token');
    }
  };

  useEffect(() => {
    if (open) {
      loadQR();
    }
  }, [open]);

  if (!open) return null;

  const handleManualSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!manualIP.trim()) return;
    setBusy(true);
    setError('');
    try {
      await onManualConnect(manualIP.trim());
      setManualIP('');
      onClose();
    } catch (err: any) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  };

  const handleQRJsonSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!qrInput.trim()) return;
    setBusy(true);
    setError('');
    try {
      const parsed = JSON.parse(qrInput.trim()) as QRPairingPayload;
      const addr = `${parsed.addrs?.[0] || ''}:${parsed.port || 45820}`;
      await onQRTokenPair(addr, parsed.token, parsed.id);
      setQrInput('');
      onClose();
    } catch (err: any) {
      setError(err.message || 'Invalid QR payload JSON');
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4">
      <div className="w-full max-w-lg rounded-[8px] border border-[#212327] bg-[#191919] p-6 shadow-[0_16px_48px_rgba(0,0,0,0.75)]">
        <div className="flex items-center justify-between pb-4 border-b border-[#212327]">
          <div className="flex items-center gap-2">
            <Shield className="w-4 h-4 text-[#7c3aed]" />
            <h2 className="text-[15px] font-medium text-[#ffffff]">
              QR &amp; Direct IP Pairing
            </h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-full bg-[#1a1c20] border border-[#212327] text-[#7d8187] hover:text-[#ffffff]"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="mt-5 grid grid-cols-1 sm:grid-cols-2 gap-5 items-center">
          <div className="flex flex-col items-center justify-center p-4 rounded-[8px] bg-[#ffffff]">
            {qr ? (
              <QRCodeSVG value={JSON.stringify(qr)} size={168} level="M" />
            ) : (
              <div className="w-[168px] h-[168px] flex items-center justify-center text-[#0a0a0a] text-xs font-mono">
                Generating...
              </div>
            )}
          </div>

          <div className="space-y-3">
            <p className="text-[13px] text-[#dadbdf] leading-relaxed">
              Scan this ephemeral QR code from another ZentFlow device to establish an encrypted trusted session without multicast discovery.
            </p>
            {qr && (
              <div className="p-2.5 rounded-[8px] bg-[#1a1c20] border border-[#212327] font-mono text-[11px] text-[#7d8187] space-y-1">
                <div>ADDR: {qr.addrs?.[0] || '127.0.0.1'}:{qr.port}</div>
                <div>TOKEN: {qr.token.slice(0, 12)}… (5m TTL)</div>
              </div>
            )}
            <button
              type="button"
              onClick={loadQR}
              className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-full bg-[#1a1c20] border border-[#212327] text-[12px] text-[#dadbdf] hover:text-[#ffffff]"
            >
              <RefreshCw className="w-3.5 h-3.5" />
              Rotate Token
            </button>
          </div>
        </div>

        <form onSubmit={handleManualSubmit} className="mt-6 pt-5 border-t border-[#212327] space-y-3">
          <label className="block font-mono text-[11px] uppercase tracking-[0.06em] text-[#7d8187]">
            Manual LAN IP:Port Fallback
          </label>
          <div className="flex gap-2">
            <input
              type="text"
              value={manualIP}
              onChange={(e) => setManualIP(e.target.value)}
              placeholder="192.168.1.42:45820"
              className="flex-1 px-3.5 py-2 rounded-[8px] bg-[#1a1c20] border border-[#212327] font-mono text-[13px] text-[#ffffff] placeholder-[#7d8187] focus:outline-none focus:border-[#ffffff]"
            />
            <button
              type="submit"
              disabled={busy}
              className="px-5 py-2 rounded-full bg-[#ffffff] text-[#0a0a0a] text-[13px] font-medium hover:bg-[#e5e7eb] disabled:opacity-50"
            >
              Connect
            </button>
          </div>
        </form>

        <form onSubmit={handleQRJsonSubmit} className="mt-4 space-y-2">
          <label className="flex items-center gap-1.5 font-mono text-[11px] uppercase tracking-[0.06em] text-[#7d8187]">
            <Terminal className="w-3 h-3" /> Paste Scanned QR Payload
          </label>
          <div className="flex gap-2">
            <input
              type="text"
              value={qrInput}
              onChange={(e) => setQrInput(e.target.value)}
              placeholder='{"v":"2.0","id":"zf-...","token":"..."}'
              className="flex-1 px-3.5 py-2 rounded-[8px] bg-[#1a1c20] border border-[#212327] font-mono text-[12px] text-[#ffffff] placeholder-[#7d8187] focus:outline-none focus:border-[#ffffff]"
            />
            <button
              type="submit"
              disabled={busy}
              className="px-4 py-2 rounded-full border border-[#ffffff]/85 text-[#ffffff] text-[13px] font-medium hover:bg-white/[0.08]"
            >
              Pair
            </button>
          </div>
        </form>

        {error && (
          <p className="mt-3 font-mono text-[12px] text-[#ff7a17]">{error}</p>
        )}
      </div>
    </div>
  );
};
