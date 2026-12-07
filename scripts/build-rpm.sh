#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-2.0.0}"
OUT_DIR="${2:-dist}"
BIN_PATH="${OUT_DIR}/zentflow-linux-amd64"

if [ ! -f "${BIN_PATH}" ]; then
  echo "Missing ${BIN_PATH}; run scripts/build-linux.sh first" >&2
  exit 1
fi

if ! command -v rpmbuild >/dev/null 2>&1; then
  echo "rpmbuild not found; cannot build RPM on this host" >&2
  exit 1
fi

RPM_ROOT="$(mktemp -d)"
mkdir -p "${RPM_ROOT}"/{BUILD,RPMS,SOURCES,SPECS,SRPMS}
cp "${BIN_PATH}" "${RPM_ROOT}/SOURCES/zentflow"
cp packaging/rpm/zentflow.spec "${RPM_ROOT}/SPECS/zentflow.spec"

rpmbuild --define "_topdir ${RPM_ROOT}" --define "zentflow_version ${VERSION}" -bb "${RPM_ROOT}/SPECS/zentflow.spec"
find "${RPM_ROOT}/RPMS" -name "*.rpm" -exec cp {} "${OUT_DIR}/" \;
rm -rf "${RPM_ROOT}"
echo "RPM built in ${OUT_DIR}"
