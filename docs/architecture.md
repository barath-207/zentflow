# Architecture

ZentFlow uses a web-app-first interface with a Go networking engine.

- `backend/`: Go service, HTTP API, WebSocket events, discovery, pairing and transfer engine.
- `frontend/`: React + TypeScript interface and PWA assets.
- `android/`: Kotlin Android host project.
- `scripts/`: Linux packaging and build helpers.

## Runtime model

The desktop/Linux executable serves the frontend and API from the Go process. The browser connects to the local service over HTTP and WebSocket. Android is intended to host the same web interface while embedding the Go engine.

## Important implementation gap

The current Android `MainActivity` loads `http://127.0.0.1:45820/`, but the checked-in activity does not invoke `mobile.StartNode` and the Gradle project does not currently declare a generated gomobile AAR/JNI dependency. The foreground service only manages a notification and Wi-Fi multicast lock. Therefore, a successful Android APK compilation alone would not prove that Android transfers work. Complete and verify this engine lifecycle integration before calling Android supported.

## Security boundary

The Go service must authenticate pairing and transfer operations, validate origins, reject unsafe paths and avoid exposing secrets to clients. A local network should be treated as potentially hostile.