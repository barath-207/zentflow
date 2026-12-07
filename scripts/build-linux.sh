#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-2.0.0}"
OUT_DIR="${2:-dist}"
mkdir -p "${OUT_DIR}"

echo "Building frontend bundle..."
(
  cd frontend
  npm install --no-audit --no-fund
  npm run build
)

rm -rf backend/cmd/zentflow/webdist
mkdir -p backend/cmd/zentflow/webdist
cp -r frontend/dist/* backend/cmd/zentflow/webdist/

for GOARCH_TARGET in amd64 arm64; do
  echo "Building Linux ${GOARCH_TARGET} binary..."
  CGO_ENABLED=0 GOOS=linux GOARCH="${GOARCH_TARGET}" \
    go -C backend build -trimpath -ldflags="-s -w -X main.Version=${VERSION}" \
    -o "../${OUT_DIR}/zentflow-linux-${GOARCH_TARGET}" ./cmd/zentflow

  tar -czf "${OUT_DIR}/zentflow-${VERSION}-linux-${GOARCH_TARGET}.tar.gz" \
    -C "${OUT_DIR}" "zentflow-linux-${GOARCH_TARGET}"
done

(
  cd "${OUT_DIR}"
  sha256sum zentflow-${VERSION}-linux-*.tar.gz zentflow-linux-* > SHA256SUMS.linux.txt
)
echo "Linux artifacts built in ${OUT_DIR}"
