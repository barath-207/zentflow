import '@testing-library/jest-dom';
import { vi } from 'vitest';

class MockWebSocket {
  url: string;
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  constructor(url: string) {
    this.url = url;
    setTimeout(() => this.onopen?.(new Event('open')), 0);
  }
  close() {}
}

vi.stubGlobal('WebSocket', MockWebSocket as unknown as typeof WebSocket);
