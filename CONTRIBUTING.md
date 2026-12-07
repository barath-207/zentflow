# Contributing to ZentFlow 2.0

## Development Prerequisites
- **Go:** 1.23 or newer (`go version`)
- **Node.js:** 20 LTS or newer + npm (`node -v`)
- **Android (Optional):** JDK 17, Android SDK 34, and `gomobile` (`go install golang.org/x/mobile/cmd/gomobile@latest`)

## Running Locally
1. Install frontend dependencies and build static bundle:
   ```bash
   cd frontend && npm ci && npm run build
   ```
2. Run Go test suite with race detector:
   ```bash
   cd backend && go test -race -v ./...
   ```
3. Start the ZentFlow node:
   ```bash
   cd backend && go run ./cmd/zentflow --name "Dev-Workstation" --port 45820
   ```

## Design Compliance
All UI contributions must strictly adhere to `DESIGN.md` (`#0a0a0a` primary canvas, `#191919` cards, `#212327` hairline borders, `8px` card corners, white-filled/white-outline pill buttons, `Inter` + `Geist Mono`).
