#!/usr/bin/env bash
# Cross-compiles the Windows pieces into dist/windows/.
# SumatraPDF portable x64 must be placed at third_party/SumatraPDF.exe
# (download from https://www.sumatrapdfreader.org/download-free-pdf-viewer;
# built and tested with 3.6.1, SumatraPDF-3.6.1-64.zip, zip sha256
# 98b33a518d42986856d225064b0cd2d3643ecf78cbf84ab873d26cc51877a544).
set -euo pipefail
cd "$(dirname "$0")/.."
out=dist/windows
mkdir -p "$out"
GOOS=windows GOARCH=amd64 go build -trimpath -o "$out/sharpbridge.exe" ./cmd/sharpbridge
if [ -d cmd/sharpsetup ]; then
  GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H=windowsgui" -o "$out/SharpPrinterSetup.exe" ./cmd/sharpsetup
fi
if [ -f third_party/SumatraPDF.exe ]; then
  cp third_party/SumatraPDF.exe "$out/"
else
  echo "WARNING: third_party/SumatraPDF.exe missing; the bridge cannot print without it." >&2
fi
ls -l "$out"
