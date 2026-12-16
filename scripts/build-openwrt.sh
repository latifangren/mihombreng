#!/bin/bash
# Build script for OpenWrt packages
# Reuses main Makefile targets for consistency

set -euo pipefail

# ── Parameters ──────────────────────────────────────────────

ARCH=""
BUILD_DIR=""
# Aset pihak ketiga dipin versi + sha256, diverifikasi SEBELUM unpack;
# mismatch = build gagal keras. Update hash: docs/openwrt/03-build-system.md.
# Geo dipin commit immutable branch 'release' meta-rules-dat (GEO_COMMIT) + sha256.
MIHOMO_VERSION="v1.19.35"
GEO_COMMIT="cb89c024b7c3158f33889bef9ca569b0ac2c0eeb"
ZASHBOARD_VERSION="v3.30.0"
METACUBEXD_VERSION="v1.280.2"
SHA256_AMD64_V1="9380a643f794c115f4ac25ee6a78267e88992290222dea2b3e3523ae5e622ccb"
SHA256_AMD64="1230ba33f77f9da3a79583a4ebaacf12c4fb61884a4e9f178e96ced3f685f72a"
SHA256_ARM64="c905e5b269be631c0b0335ea23e26693d168f01ffc6bedcd818f6e7fa86fcf94"
SHA256_ARMV5="5456e9fc3c8c5abb2be08a47caf86daabc382ee21ed4ddfad2df70b063bd9295"
SHA256_ARMV6="8d9f5d278b079f70aa220c481deb9500b6dc66008f45e93d78bb1d677d9e5bc6"
SHA256_ARMV7="d25c93042cbb908e84b48a02eb048fd134954d275b79fbe60d1da726614c8a68"
SHA256_MIPS_SOFTFLOAT="5bd5836bfc92e0637da0921aae8615a9968b0a6f583cd290aba9a712587e1924"
SHA256_MIPSLE_SOFTFLOAT="3637b2b72c87cd38a5769ea01214226893e115bfd91af817f2e07f7cd1958c0d"
SHA256_386="139ca52dd4514cbe27e49643885005e82058e9a52ec966d71ee4bf971a901423"
SHA256_GEO_COUNTRY_MMDB="c03dce77031b24ae3fe1aa1c2206cedf8cbbbd0b563002f6e83f71d72a8584aa"
SHA256_GEO_GEOIP_DAT="51f2d65dc6427334235b09e1477963c087241d25f0c16bbf9da744d1f4b51013"
SHA256_GEO_GEOSITE_DAT="3f8b92242820a1a3a21c5f6f6b826bbf5164c492120d7eb4555a3e5f06f67401"
SHA256_GEO_GEOIP_METADB="d86a5b7c669dc1563a7bae8bf34168bd01024d2ff18f919e9a416027bc8e610a"
SHA256_ZASHBOARD="1f91c014e61e768240a86ad0a9bd565b247ec5a0e26b125fb5d19076682905b7"
SHA256_METACUBEXD="feeae9a2fbd9fe63cb7ce9aafc009e4ddfc2fb51fedbb552848d827c4caec565"

# verify_sha256 <file> <expected> — gagal keras bila mismatch/kosong
verify_sha256() {
  local file="$1" expected="$2"
  if [[ -z "$expected" ]]; then
    echo "ERROR: pin sha256 kosong untuk $file" >&2; exit 1
  fi
  echo "$expected  $file" | sha256sum -c -
}

# Hash core per suffix arsitektur Mihomo; arsitektur tanpa pin = gagal keras
mihomo_sha256() {
  case "$1" in
    amd64-v1)       echo "$SHA256_AMD64_V1" ;;
    amd64)          echo "$SHA256_AMD64" ;;
    arm64)          echo "$SHA256_ARM64" ;;
    armv5)          echo "$SHA256_ARMV5" ;;
    armv6)          echo "$SHA256_ARMV6" ;;
    armv7)          echo "$SHA256_ARMV7" ;;
    mips-softfloat) echo "$SHA256_MIPS_SOFTFLOAT" ;;
    mipsle-softfloat) echo "$SHA256_MIPSLE_SOFTFLOAT" ;;
    386)            echo "$SHA256_386" ;;
    *) echo "ERROR: tidak ada pin sha256 Mihomo untuk arsitektur '$1'; tambahkan pin dulu (docs/openwrt/03-build-system.md)" >&2; exit 1 ;;
  esac
}
MIHOMO_ARCH=""
GOARM=""

while [[ $# -gt 0 ]]; do
  case $1 in
    --arch=*)        ARCH="${1#*=}" ;;
    --build-dir=*)   BUILD_DIR="${1#*=}" ;;
    --mihomo-version=*) MIHOMO_VERSION="${1#*=}" ;;
    --mihomo-arch=*) MIHOMO_ARCH="${1#*=}" ;;
    --goarm=*)       GOARM="${1#*=}" ;;
    *)               echo "Unknown parameter: $1"; exit 1 ;;
  esac
  shift
done

# ── Validate ────────────────────────────────────────────────

if [[ -z "$ARCH" || -z "$BUILD_DIR" ]]; then
  echo "Usage: $0 --arch=<arch> --build-dir=<dir> [--mihomo-version=<ver>] [--mihomo-arch=<arch>] [--goarm=<5|6|7>]"
  exit 1
fi

echo "Building for arch: $ARCH"
echo "Build directory: $BUILD_DIR"
echo "Mihomo version: $MIHOMO_VERSION"

if [[ -z "$MIHOMO_ARCH" ]]; then
  case "$ARCH" in
    aarch64*) MIHOMO_ARCH="arm64" ;;
    x86_64)   MIHOMO_ARCH="amd64" ;;
    arm*)     MIHOMO_ARCH="armv7" ;;
    mipsel*)  MIHOMO_ARCH="mipsle-softfloat" ;;
    mips*)    MIHOMO_ARCH="mips-softfloat" ;;
    i386*)    MIHOMO_ARCH="386" ;;
    *) echo "Unsupported architecture: $ARCH (set --mihomo-arch=...)"; exit 1 ;;
  esac
fi

# ── Build Frontend ──────────────────────────────────────────

echo "[1/6] Building frontend..."
cd web
npm install
npm run build
cd ..

# ── Generate Swagger ────────────────────────────────────────

echo "[2/6] Generating Swagger docs..."
cd backend
export PATH="$HOME/go/bin:$PATH"
swag init -g cmd/server/main.go -o docs
cd ..

# ── Prepare Static Files ───────────────────────────────────

echo "[3/6] Preparing static files..."
rm -rf backend/internal/ui/dist
cp -r web/dist backend/internal/ui/dist
chmod -R 755 backend/internal/ui/dist

# ── Cross-compile Go Binary ─────────────────────────────────

echo "[4/6] Compiling Go binary..."
cd backend
mkdir -p bin

GOARCH_MAP=(
  "arm:arm"
  "aarch64:arm64"
  "mips:mips"
  "mipsel:mipsle"
  "x86_64:amd64"
)

TARGET_GOARCH=""
for mapping in "${GOARCH_MAP[@]}"; do
  if [[ "$ARCH" == "${mapping%%:*}" ]]; then
    TARGET_GOARCH="${mapping##*:}"
    break
  fi
done

if [[ -z "$TARGET_GOARCH" ]]; then
  echo "Unsupported architecture: $ARCH"
  exit 1
fi

if [[ "$TARGET_GOARCH" == "arm" ]]; then
  GOOS=linux GOARCH=arm GOARM="${GOARM:-7}" CGO_ENABLED=0 \
    go build -v -trimpath -ldflags="-s -w" -o bin/mihombreng ./cmd/server
else
  GOOS=linux GOARCH="$TARGET_GOARCH" CGO_ENABLED=0 \
    go build -v -trimpath -ldflags="-s -w" -o bin/mihombreng ./cmd/server
fi

cd ..

# ── Download Mihomo ─────────────────────────────────────────

echo "[5/6] Downloading Mihomo $MIHOMO_VERSION ($MIHOMO_ARCH)..."
mkdir -p "$BUILD_DIR"
wget -q -O "$BUILD_DIR/mihomo.gz" \
  "https://github.com/MetaCubeX/mihomo/releases/download/$MIHOMO_VERSION/mihomo-linux-$MIHOMO_ARCH-$MIHOMO_VERSION.gz"
verify_sha256 "$BUILD_DIR/mihomo.gz" "$(mihomo_sha256 "$MIHOMO_ARCH")"
gunzip -f "$BUILD_DIR/mihomo.gz"
chmod +x "$BUILD_DIR/mihomo"

# ── Download Assets ─────────────────────────────────────────

echo "[6/6] Downloading assets (pinned sha256)..."
# GeoIP (commit GEO_COMMIT meta-rules-dat, dipin sha256)
wget -q -O "$BUILD_DIR/country.mmdb" "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$GEO_COMMIT/country.mmdb"
verify_sha256 "$BUILD_DIR/country.mmdb" "$SHA256_GEO_COUNTRY_MMDB"
wget -q -O "$BUILD_DIR/geoip.dat" "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$GEO_COMMIT/geoip.dat"
verify_sha256 "$BUILD_DIR/geoip.dat" "$SHA256_GEO_GEOIP_DAT"
wget -q -O "$BUILD_DIR/geosite.dat" "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$GEO_COMMIT/geosite.dat"
verify_sha256 "$BUILD_DIR/geosite.dat" "$SHA256_GEO_GEOSITE_DAT"
wget -q -O "$BUILD_DIR/geoip.metadb" "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$GEO_COMMIT/geoip.metadb"
verify_sha256 "$BUILD_DIR/geoip.metadb" "$SHA256_GEO_GEOIP_METADB"

# UI Assets
curl -fsSL -o "$BUILD_DIR/zashboard.zip" "https://github.com/Zephyruso/zashboard/releases/download/$ZASHBOARD_VERSION/dist.zip"
verify_sha256 "$BUILD_DIR/zashboard.zip" "$SHA256_ZASHBOARD"
mkdir -p "$BUILD_DIR/ui/zashboard"
unzip -q -o "$BUILD_DIR/zashboard.zip" -d "$BUILD_DIR/temp_zashboard"
mv "$BUILD_DIR/temp_zashboard/dist/"* "$BUILD_DIR/ui/zashboard/"
rm -rf "$BUILD_DIR/temp_zashboard" "$BUILD_DIR/zashboard.zip"

curl -fsSL -o "$BUILD_DIR/metacubexd.tgz" "https://github.com/MetaCubeX/metacubexd/releases/download/$METACUBEXD_VERSION/compressed-dist.tgz"
verify_sha256 "$BUILD_DIR/metacubexd.tgz" "$SHA256_METACUBEXD"
mkdir -p "$BUILD_DIR/ui/metacubexd"
tar --no-same-owner -xzf "$BUILD_DIR/metacubexd.tgz" -C "$BUILD_DIR/ui/metacubexd"
rm "$BUILD_DIR/metacubexd.tgz"

echo "Build complete!"
