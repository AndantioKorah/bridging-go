#!/bin/bash
# =============================================================================
# build.sh — membuat file program (binary) siap upload ke server
# -----------------------------------------------------------------------------
# Hanya perlu dijalankan kalau Anda MENGUBAH kode Go.
# Butuh Go 1.22 atau lebih baru di komputer Anda.
#
# Cara pakai:   ./build.sh 1.0.1
# Hasil:        folder dist/ berisi
#                 bridging-go-linux-amd64   (server Intel/AMD — paling umum)
#                 bridging-go-linux-arm64   (server ARM)
# =============================================================================
set -e

VERSION="${1:-1.0.0}"
mkdir -p dist

# Jalankan semua pengujian dulu. Kalau ada yang gagal, build dibatalkan.
go test ./...

for ARCH in amd64 arm64; do
  echo "Membuat dist/bridging-go-linux-$ARCH ..."
  # CGO_ENABLED=0 -> program berdiri sendiri, tidak butuh library tambahan di server
  # -mod=vendor   -> pakai library dari folder vendor/ (tidak perlu internet)
  CGO_ENABLED=0 GOOS=linux GOARCH=$ARCH go build -mod=vendor -trimpath \
    -ldflags "-s -w -X main.version=$VERSION" \
    -o "dist/bridging-go-linux-$ARCH" .
done

echo "Selesai. Versi: $VERSION"
