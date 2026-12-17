#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
APP_DIR="${ROOT_DIR}/dist/Salter.app"
MACOS_DIR="${APP_DIR}/Contents/MacOS"
RES_DIR="${APP_DIR}/Contents/Resources"

echo "==> SwiftUI menü çubuğu derleniyor (release)..."
swift build -c release --package-path "${ROOT_DIR}/macos"
SWIFT_BIN="$(swift build -c release --package-path "${ROOT_DIR}/macos" --show-bin-path)/SalterMenuBar"

echo "==> Güncel Go çekirdeği derleniyor..."
rm -rf "${APP_DIR}"
mkdir -p "${MACOS_DIR}" "${RES_DIR}"
(cd "${ROOT_DIR}" && go build -o "${RES_DIR}/salter" ./cmd/salter)

echo "==> Salter.app paketi oluşturuluyor..."
cp "${SWIFT_BIN}" "${MACOS_DIR}/SalterMenuBar"
cp "${ROOT_DIR}/macos/Resources/Info.plist" "${APP_DIR}/Contents/Info.plist"
chmod +x "${MACOS_DIR}/SalterMenuBar" "${RES_DIR}/salter"

if command -v codesign >/dev/null 2>&1; then
  echo "==> Ad-hoc kod imzalama uygulanıyor..."
  codesign --force --sign - "${RES_DIR}/salter"
  codesign --force --sign - "${APP_DIR}"
fi

echo "Hazır: ${APP_DIR}"
