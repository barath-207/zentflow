import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest';
import { fireEvent, render, screen, waitFor, act } from '@testing-library/react';
import App, { computeTransferPercent, formatBytes, formatETA, formatSpeed, upsertTransferList, TransferRecord } from './App';

class MockWebSocket {
  static instances: MockWebSocket[] = [];
  url: string;
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;

  constructor(url: string) {
    this.url = url;
    MockWebSocket.instances.push(this);
    setTimeout(() => {
      this.onopen?.(new Event('open'));
    }, 0);
  }

  emitMessage(payload: unknown) {
    this.onmessage?.(new MessageEvent('message', { data: JSON.stringify(payload) }));
  }

  close() {
    this.onclose?.(new CloseEvent('close'));
  }
}

describe('ZentFlow 2.0 Web UI', () => {
  const sampleTransfer: TransferRecord = {
    transfer_id: 'tx-100',
    direction: 'send',
    peer_id: 'peer-1',
    peer_name: 'Pixel-8-Pro',
    peer_addr: '192.168.1.25:45820',
    kind: 'file',
    files: [
      {
        file_id: 'f-1',
        relative_path: 'archive.zip',
        name: 'archive.zip',
        size: 1024 * 1024,
        mime_type: 'application/zip',
        sha256: 'abc123',
      },
    ],
    total_files: 1,
    total_bytes: 1024 * 1024,
    transferred_bytes: 512 * 1024,
    current_speed_bps: 2 * 1024 * 1024,
    average_speed_bps: 1.5 * 1024 * 1024,
    eta_seconds: 0.25,
    state: 'transferring',
    created_at: '2026-12-08T00:00:00Z',
    updated_at: '2026-12-08T00:00:01Z',
  };

  beforeEach(() => {
    MockWebSocket.instances = [];
    vi.stubGlobal('WebSocket', MockWebSocket as unknown as typeof WebSocket);
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith('/api/v1/device')) {
          return Promise.resolve({
            ok: true,
            json: async () => ({
              device: {
                device_id: 'zf-linux-01',
                device_name: 'Fedora-Workstation',
                platform: 'linux',
                addresses: ['192.168.1.10'],
                primary_ip: '192.168.1.10',
                port: 45820,
                protocol_version: '2.0',
                online: true,
                trusted: true,
                last_seen: '2026-12-08T00:00:00Z',
              },
              discovery: {
                running: true,
                multicast_active: true,
                broadcast_active: true,
                mdns_active: true,
                discovery_port: 45821,
                service_type: '_zentflow._tcp',
                local_addresses: ['192.168.1.10'],
              },
              download_dir: '/home/user/Downloads/ZentFlow',
              auto_accept_trusted: false,
              chunk_size: 4194304,
              max_concurrency: 4,
            }),
          } as Response);
        }
        if (url.endsWith('/api/v1/devices')) {
          return Promise.resolve({
            ok: true,
            json: async () => ({
              devices: [
                {
                  device_id: 'peer-1',
                  device_name: 'Pixel-8-Pro',
                  platform: 'android',
                  addresses: ['192.168.1.25'],
                  primary_ip: '192.168.1.25',
                  port: 45820,
                  protocol_version: '2.0',
                  online: true,
                  trusted: true,
                  last_seen: '2026-12-08T00:00:00Z',
                },
              ],
            }),
          } as Response);
        }
        if (url.endsWith('/api/v1/transfers')) {
          return Promise.resolve({
            ok: true,
            json: async () => ({ transfers: [sampleTransfer] }),
          } as Response);
        }
        if (url.endsWith('/api/v1/pairing/pending')) {
          return Promise.resolve({
            ok: true,
            json: async () => ({ sessions: [] }),
          } as Response);
        }
        if (url.endsWith('/api/v1/transfers/upload')) {
          return Promise.resolve({
            ok: true,
            json: async () => ({ ...sampleTransfer, transfer_id: 'tx-uploaded' }),
          } as Response);
        }
        return Promise.resolve({
          ok: true,
          json: async () => ({}),
        } as Response);
      })
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('renders navigation tabs, node identity, and recent transfers', async () => {
    render(<App />);
    expect(screen.getByText('ZentFlow')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: /Dashboard/i }).length).toBeGreaterThan(0);
    expect(screen.getAllByRole('button', { name: /Devices/i }).length).toBeGreaterThan(0);
    expect(screen.getAllByRole('button', { name: /Transfers/i }).length).toBeGreaterThan(0);
    expect(screen.getAllByRole('button', { name: /Settings/i }).length).toBeGreaterThan(0);

    await waitFor(() => {
      expect(screen.getByText('Fedora-Workstation')).toBeInTheDocument();
      expect(screen.getAllByText('archive.zip').length).toBeGreaterThan(0);
    });
  });

  it('updates live transfer progress and pairing requests via WebSocket events', async () => {
    render(<App />);
    await waitFor(() => {
      expect(MockWebSocket.instances.length).toBe(1);
    });

    const ws = MockWebSocket.instances[0];
    act(() => {
      ws.onopen?.(new Event('open'));
      ws.emitMessage({
        type: 'transfer.progress',
        payload: {
          ...sampleTransfer,
          transferred_bytes: 1024 * 1024,
          state: 'completed',
        },
      });
      ws.emitMessage({
        type: 'pairing.requested',
        payload: {
          session_id: 'sess-9',
          requester_id: 'peer-2',
          requester_name: 'OnePlus-Nord-5',
          platform: 'android',
          addresses: ['192.168.1.40'],
          port: 45820,
          pin_code: '482910',
          status: 'pending',
          expires_at: '2026-12-08T01:00:00Z',
        },
      });
    });

    await waitFor(() => {
      expect(screen.getByText('Live')).toBeInTheDocument();
      expect(screen.getByText(/OnePlus-Nord-5/)).toBeInTheDocument();
      expect(screen.getByText('482910')).toBeInTheDocument();
      expect(screen.getAllByText('completed').length).toBeGreaterThan(0);
    });
  });

  it('supports drag-and-drop file queueing and transfer submission on the Transfers tab', async () => {
    render(<App />);
    await waitFor(() => {
      expect(screen.getByText('Fedora-Workstation')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /Transfers/i }));
    const dropzone = screen.getByTestId('dropzone');
    const file = new File(['hello world'], 'notes.txt', { type: 'text/plain' });

    fireEvent.dragOver(dropzone, { dataTransfer: { files: [file] } });
    fireEvent.drop(dropzone, { dataTransfer: { files: [file] } });

    await waitFor(() => {
      expect(screen.getByText('notes.txt')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /Start Transfer/i }));

    await waitFor(() => {
      expect(fetch).toHaveBeenCalledWith(
        '/api/v1/transfers/upload',
        expect.objectContaining({ method: 'POST' })
      );
    });
  });

  it('computes formatting, progress percentage, and list upsert helpers accurately', () => {
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(1024 * 1024)).toBe('1.0 MB');
    expect(formatSpeed(2048)).toBe('2.0 KB/s');
    expect(formatETA(65)).toBe('1m 5s');
    expect(computeTransferPercent(sampleTransfer)).toBe(50);
    expect(computeTransferPercent({ ...sampleTransfer, state: 'completed' })).toBe(100);

    const updated = upsertTransferList([sampleTransfer], {
      ...sampleTransfer,
      state: 'completed',
      transferred_bytes: sampleTransfer.total_bytes,
    });
    expect(updated).toHaveLength(1);
    expect(updated[0].state).toBe('completed');
  });
});
