import React from 'react';
import {
  ArrowUpRight,
  ArrowDownLeft,
  CheckCircle2,
  XCircle,
  Pause,
  Play,
  X,
  Check,
  Shield,
  FileText,
} from 'lucide-react';
import { TransferRecord } from '../types/api';
import { formatBytes, formatETA, formatSpeed } from '../utils/format';

interface TransferItemCardProps {
  transfer: TransferRecord;
  onAccept: (id: string) => void;
  onPause: (id: string) => void;
  onResume: (id: string) => void;
  onCancel: (id: string) => void;
}

export const TransferItemCard: React.FC<TransferItemCardProps> = ({
  transfer,
  onAccept,
  onPause,
  onResume,
  onCancel,
}) => {
  const pct =
    transfer.total_bytes > 0
      ? Math.min(100, Math.round((transfer.transferred_bytes / transfer.total_bytes) * 100))
      : transfer.state === 'completed'
      ? 100
      : 0;

  const isActive =
    transfer.state === 'transferring' ||
    transfer.state === 'connecting' ||
    transfer.state === 'verifying' ||
    transfer.state === 'paused';

  const barColor =
    transfer.state === 'verifying'
      ? 'bg-[#7c3aed]'
      : transfer.state === 'completed'
      ? 'bg-[#ffffff]'
      : transfer.state === 'failed' || transfer.state === 'cancelled'
      ? 'bg-[#7d8187]'
      : 'bg-[#ff7a17]';

  const primaryTitle =
    transfer.kind === 'text'
      ? 'Clipboard Text Snippet'
      : transfer.total_files === 1 && transfer.files[0]
      ? transfer.files[0].name
      : `${transfer.total_files} files (${transfer.kind})`;

  return (
    <div className="rounded-[8px] border border-[#212327] bg-[#191919] p-4">
      <div className="flex items-start justify-between gap-3">
        <div className="flex items-center gap-3 min-w-0">
          <div className="w-9 h-9 rounded-[8px] bg-[#1a1c20] border border-[#212327] flex items-center justify-center shrink-0">
            {transfer.direction === 'send' ? (
              <ArrowUpRight className="w-4 h-4 text-[#ff7a17]" />
            ) : (
              <ArrowDownLeft className="w-4 h-4 text-[#a0c3ec]" />
            )}
          </div>
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <p className="text-[14px] font-medium text-[#ffffff] truncate">
                {primaryTitle}
              </p>
              <span className="font-mono text-[11px] uppercase tracking-[0.06em] px-2 py-0.5 rounded-full bg-[#1a1c20] border border-[#212327] text-[#dadbdf]">
                {transfer.state.replace('_', ' ')}
              </span>
            </div>
            <p className="font-mono text-[12px] text-[#7d8187] tabular-nums mt-0.5">
              {transfer.direction === 'send' ? 'To' : 'From'} {transfer.peer_name || transfer.peer_id} ·{' '}
              {formatBytes(transfer.transferred_bytes)} / {formatBytes(transfer.total_bytes)} ({pct}%)
            </p>
          </div>
        </div>

        <div className="flex items-center gap-1.5 shrink-0">
          {transfer.state === 'awaiting_approval' && transfer.direction === 'receive' && (
            <>
              <button
                type="button"
                onClick={() => onAccept(transfer.transfer_id)}
                className="inline-flex items-center gap-1 px-3.5 py-1.5 rounded-full bg-[#ffffff] text-[#0a0a0a] text-[12px] font-medium hover:bg-[#e5e7eb]"
              >
                <Check className="w-3.5 h-3.5" />
                Accept
              </button>
              <button
                type="button"
                onClick={() => onCancel(transfer.transfer_id)}
                className="inline-flex items-center gap-1 px-3 py-1.5 rounded-full border border-[#ffffff]/80 text-[#ffffff] text-[12px] font-medium hover:bg-white/[0.08]"
              >
                Reject
              </button>
            </>
          )}

          {transfer.direction === 'send' && transfer.state === 'transferring' && (
            <button
              type="button"
              onClick={() => onPause(transfer.transfer_id)}
              title="Pause"
              className="p-1.5 rounded-full bg-[#1a1c20] border border-[#212327] text-[#dadbdf] hover:text-[#ffffff]"
            >
              <Pause className="w-3.5 h-3.5" />
            </button>
          )}

          {transfer.direction === 'send' && transfer.state === 'paused' && (
            <button
              type="button"
              onClick={() => onResume(transfer.transfer_id)}
              title="Resume"
              className="p-1.5 rounded-full bg-[#1a1c20] border border-[#212327] text-[#dadbdf] hover:text-[#ffffff]"
            >
              <Play className="w-3.5 h-3.5" />
            </button>
          )}

          {isActive && (
            <button
              type="button"
              onClick={() => onCancel(transfer.transfer_id)}
              title="Cancel transfer"
              className="p-1.5 rounded-full bg-[#1a1c20] border border-[#212327] text-[#7d8187] hover:text-[#ffffff]"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          )}

          {transfer.state === 'completed' && (
            <span className="inline-flex items-center gap-1 font-mono text-[11px] text-[#ffffff]">
              <CheckCircle2 className="w-4 h-4 text-[#ffffff]" />
              SHA-256 OK
            </span>
          )}

          {transfer.state === 'failed' && (
            <XCircle className="w-4 h-4 text-[#ff7a17]" />
          )}
        </div>
      </div>

      {/* Progress Track */}
      <div className="mt-3 w-full h-[4px] bg-[#1a1c20] rounded-full overflow-hidden">
        <div
          className={`h-full transition-all duration-150 ${barColor}`}
          style={{ width: `${pct}%` }}
        />
      </div>

      {/* Telemetry Row */}
      <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2 font-mono text-[11px] text-[#7d8187] tabular-nums">
        <div className="flex items-center gap-3">
          <span>
            SPEED:{' '}
            <strong className="font-normal text-[#dadbdf]">
              {formatSpeed(
                transfer.state === 'completed'
                  ? transfer.average_speed_bps
                  : transfer.current_speed_bps
              )}
            </strong>
          </span>
          {transfer.peak_speed_bps > 0 && (
            <span>
              PEAK:{' '}
              <strong className="font-normal text-[#dadbdf]">
                {formatSpeed(transfer.peak_speed_bps)}
              </strong>
            </span>
          )}
        </div>

        <div>
          {transfer.state === 'transferring' && (
            <span>ETA: {formatETA(transfer.eta_seconds)}</span>
          )}
          {transfer.state === 'verifying' && (
            <span className="text-[#c4b5fd] inline-flex items-center gap-1">
              <Shield className="w-3 h-3" /> VERIFYING SHA-256
            </span>
          )}
          {transfer.error_message && (
            <span className="text-[#ff7a17]">{transfer.error_message}</span>
          )}
        </div>
      </div>

      {transfer.kind === 'text' && transfer.text_content && (
        <div className="mt-3 p-3 rounded-[8px] bg-[#1a1c20] border border-[#212327] font-mono text-[12px] text-[#dadbdf] break-all flex items-start justify-between gap-2">
          <div className="flex items-start gap-2">
            <FileText className="w-4 h-4 text-[#7d8187] shrink-0 mt-0.5" />
            <span>{transfer.text_content}</span>
          </div>
          <button
            type="button"
            onClick={() => navigator.clipboard?.writeText(transfer.text_content || '')}
            className="px-2.5 py-1 rounded-full bg-[#0a0a0a] border border-[#212327] text-[11px] text-[#ffffff] shrink-0"
          >
            Copy
          </button>
        </div>
      )}
    </div>
  );
};
