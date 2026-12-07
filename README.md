# ZentFlow 2.0

**Ultra-Fast Local Wi-Fi File Transfer Platform for Android and Linux**

ZentFlow 2.0 is a local-first, peer-to-peer file-transfer engine written in Go with a responsive React + TypeScript interface and a native Kotlin Android wrapper. It transfers single files, batches, folders, and clipboard text across Android and Linux over local Wi-Fi or Ethernet with zero cloud servers, zero accounts, and zero internet dependency.

---

## Core Architecture

- **Control Plane (HTTP/1.1 + WebSocket `/api/v1/events`):** Device metadata, cryptographic pairing handshakes, HMAC-SHA256 bearer session tokens, transfer negotiation, and batched real-time telemetry events.
- **Data Plane (Chunked Binary HTTP Streaming `/api/v1/transfers/{id}/chunks/{index}`):** Zero-copy `io.CopyBuffer` streaming using `sync.Pool` reusable 1 MiB buffers, deterministic 4 MiB chunks, SHA-256 per-chunk and end-to-end file verification, and atomic `.part` resumption across network drops or restarts.
- **Discovery Engine:** Dual-stack UDP LAN beacon (`239.255.77.77:45821` multicast + subnet broadcast) paired with mDNS/DNS-SD (`_zentflow._tcp.local.`), automatic interface hot-reload, deduplication, QR code pairing, and manual `IP:Port` fallback.
- **Android Native Integration:** Kotlin foreground service (`ZentFlowService`), Android `WifiManager.MulticastLock`, Storage Access Framework (SAF) file/folder picker, runtime notifications, and embedded WebView bound to the local Go engine (`gomobile` / `libzentflow` JNI bridge).

---

## Quick Start

### Linux (AMD64 & ARM64)

```bash
# Build backend + embedded web UI
./scripts/build-linux.sh

# Run ZentFlow (opens http://127.0.0.1:45820 automatically)
./dist/zentflow-linux-amd64
```

### Android

```bash
# Build Go AAR via gomobile & assemble Android APK
./scripts/build-android.sh
```

---

## Repository Layout

```text
zentflow/
├── backend/              # Go transfer engine, discovery, pairing, security & REST/WS API
│   ├── cmd/zentflow/     # Standalone Linux daemon & embedded frontend server
│   ├── mobile/           # gomobile-compatible Android Go bridge package
│   └── internal/         # Modular engine packages (transfer, discovery, pairing, security, etc.)
├── frontend/             # React + TypeScript + Vite + Tailwind UI (x.ai DESIGN.md)
├── android/              # Native Kotlin Android app, ForegroundService, MulticastLock & SAF
├── docs/                 # Architecture, API, Protocol, Security, Performance & Guides
├── scripts/              # Build, benchmark, design setup & Linux systemd installer scripts
├── .github/workflows/    # CI, Android APK build, and multi-arch GitHub Release workflows
└── DESIGN.md             # Mandatory x.ai-inspired visual design system
```

---

## Documentation

- [Architecture & Protocol Tradeoffs](docs/architecture.md)
- [REST & WebSocket API Reference](docs/api.md)
- [Wire Protocol & Resumable Chunking](docs/protocol.md)
- [Security & Threat Model](docs/security.md)
- [Linux Installation & systemd Setup](docs/installation.md)
- [Android Integration & Permissions](docs/android.md)
- [Performance Benchmarks & Methodology](docs/performance.md)
- [Troubleshooting LAN & Multicast](docs/troubleshooting.md)
