# Development and Installation

## Web frontend

```bash
cd frontend
npm install
npm run dev
```

The Vite development server proxies `/api` requests to `http://127.0.0.1:45820`. Start the Go backend separately.

## Go backend

```bash
cd backend
go test ./...
go run ./cmd/zentflow
```

## Linux builds

From the repository root:

```bash
./scripts/build-linux.sh 2.0.0 dist
```

The script builds Linux AMD64 and ARM64 artifacts. Run the binary matching the host architecture.

## Android

The Android Gradle project requires JDK 17, Android SDK platform 35 and build tools 35.0.0. A debug APK can be attempted with:

```bash
cd android
gradle --no-daemon assembleDebug
```

The current Android host still needs the Go engine startup/binding integration described in [architecture.md](architecture.md). Do not treat an APK build as proof of functioning transfers.