import React from 'react';
import {
  Smartphone,
  Monitor,
  ShieldCheck,
  Send,
  Link2,
  Trash2,
} from 'lucide-react';
import { DeviceInfo } from '../types/api';

interface DeviceCardProps {
  device: DeviceInfo;
  selected: boolean;
  onSelect: (device: DeviceInfo) => void;
  onPair: (device: DeviceInfo) => void;
  onQuickSend: (device: DeviceInfo) => void;
  onRevoke: (device: DeviceInfo) => void;
}

export const DeviceCard: React.FC<DeviceCardProps> = ({
  device,
  selected,
  onSelect,
  onPair,
  onQuickSend,
  onRevoke,
}) => {
  const isAndroid = device.platform === 'android';

  return (
    <div
      onClick={() => onSelect(device)}
      role="button"
      tabIndex={0}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          onSelect(device);
        }
      }}
      className={`group rounded-[8px] border p-4 transition-colors cursor-pointer bg-[#191919] ${
        selected
          ? 'border-[#ffffff]'
          : 'border-[#212327] hover:border-[#363940]'
      }`}
    >
      <div className="flex items-start justify-between gap-3">
        <div className="flex items-center gap-3 min-w-0">
          <div className="w-10 h-10 rounded-[8px] bg-[#1a1c20] border border-[#212327] flex items-center justify-center shrink-0">
            {isAndroid ? (
              <Smartphone className="w-5 h-5 text-[#ffffff]" strokeWidth={1.75} />
            ) : (
              <Monitor className="w-5 h-5 text-[#ffffff]" strokeWidth={1.75} />
            )}
          </div>
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <h3 className="text-[15px] font-medium text-[#ffffff] truncate">
                {device.device_name}
              </h3>
              <span
                className={`inline-block w-2 h-2 rounded-full shrink-0 ${
                  device.online ? 'bg-[#a0c3ec]' : 'bg-[#7d8187]'
                }`}
                title={device.online ? 'Online' : 'Offline'}
              />
            </div>
            <p className="font-mono text-[12px] text-[#7d8187] tabular-nums truncate mt-0.5">
              {device.primary_ip ? `${device.primary_ip}:${device.port}` : 'Offline'} ·{' '}
              {device.platform.toUpperCase()}
            </p>
          </div>
        </div>

        <div className="flex items-center gap-1.5 shrink-0">
          {device.trusted ? (
            <span className="inline-flex items-center gap-1 px-2.5 py-1 rounded-full bg-[#1a1c20] border border-[#212327] font-mono text-[11px] font-medium text-[#c4b5fd] tracking-[0.06em]">
              <ShieldCheck className="w-3 h-3" />
              TRUSTED
            </span>
          ) : (
            <span className="inline-flex items-center px-2.5 py-1 rounded-full bg-[#1a1c20] border border-[#212327] font-mono text-[11px] font-medium text-[#7d8187] tracking-[0.06em]">
              UNPAIRED
            </span>
          )}
        </div>
      </div>

      <div
        className="mt-4 pt-3 border-t border-[#212327] flex items-center justify-between gap-2"
        onClick={(e) => e.stopPropagation()}
      >
        {device.trusted ? (
          <>
            <button
              type="button"
              disabled={!device.online}
              onClick={() => onQuickSend(device)}
              className="inline-flex items-center gap-1.5 px-4 py-1.5 rounded-full bg-[#ffffff] text-[#0a0a0a] text-[13px] font-medium hover:bg-[#e5e7eb] disabled:opacity-40 disabled:cursor-not-allowed transition-colors"
            >
              <Send className="w-3.5 h-3.5" />
              Send Files
            </button>
            <button
              type="button"
              onClick={() => onRevoke(device)}
              title="Revoke device trust"
              className="inline-flex items-center gap-1 px-3 py-1.5 rounded-full bg-[#1a1c20] border border-[#212327] text-[#7d8187] hover:text-[#ffffff] hover:border-[#363940] text-[12px] transition-colors"
            >
              <Trash2 className="w-3.5 h-3.5" />
              Revoke
            </button>
          </>
        ) : (
          <button
            type="button"
            disabled={!device.online}
            onClick={() => onPair(device)}
            className="inline-flex items-center gap-1.5 px-4 py-1.5 rounded-full border border-[#ffffff]/85 text-[#ffffff] text-[13px] font-medium hover:bg-white/[0.08] disabled:opacity-40 disabled:cursor-not-allowed transition-colors"
          >
            <Link2 className="w-3.5 h-3.5" />
            Pair Device
          </button>
        )}
      </div>
    </div>
  );
};
