#!/usr/bin/env bash
# Gera dist/ControleRemoto.exe (Windows 64 bits) a partir de qualquer sistema com Go + Node/pnpm.
set -euo pipefail
cd "$(dirname "$0")"
VERSION="${VERSION:-dev}"

echo "→ interface web"
(cd web && pnpm install --frozen-lockfile --silent && pnpm build >/dev/null)

echo "→ ícone do .exe"
(cd server && go run . -write-icon ../dist-icon.ico \
  && go run github.com/akavel/rsrc@v0.10.2 -ico ../dist-icon.ico -arch amd64 -o rsrc_windows_amd64.syso \
  && go run github.com/akavel/rsrc@v0.10.2 -ico ../dist-icon.ico -arch arm64 -o rsrc_windows_arm64.syso)
rm -f dist-icon.ico

echo "→ executáveis"
mkdir -p dist
(cd server && GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H=windowsgui -s -w -X main.version=$VERSION" -o ../dist/ControleRemoto.exe .)
(cd server && GOOS=windows GOARCH=arm64 go build -trimpath -ldflags "-H=windowsgui -s -w -X main.version=$VERSION" -o ../dist/ControleRemoto-arm64.exe .)
ls -lh dist
