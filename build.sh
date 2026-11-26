#!/usr/bin/env bash
# Builds dist/ControleRemoto.exe (Windows x64) and the ARM64 variant from any OS with Go + Node/pnpm.
set -euo pipefail
cd "$(dirname "$0")"
VERSION="${VERSION:-dev}"

echo "→ web UI"
(cd web && pnpm install --frozen-lockfile --silent && pnpm build >/dev/null)

echo "→ .exe icon"
(cd server && go run . -write-icon ../dist-icon.ico \
  && go run github.com/akavel/rsrc@v0.10.2 -ico ../dist-icon.ico -arch amd64 -o rsrc_windows_amd64.syso \
  && go run github.com/akavel/rsrc@v0.10.2 -ico ../dist-icon.ico -arch arm64 -o rsrc_windows_arm64.syso)
rm -f dist-icon.ico

echo "→ executables"
mkdir -p dist
(cd server && GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H=windowsgui -s -w -X main.version=$VERSION" -o ../dist/ControleRemoto.exe .)
(cd server && GOOS=windows GOARCH=arm64 go build -trimpath -ldflags "-H=windowsgui -s -w -X main.version=$VERSION" -o ../dist/ControleRemoto-arm64.exe .)
ls -lh dist
