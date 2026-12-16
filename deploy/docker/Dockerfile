# ── Stage 1: Build frontend ──────────────────────────────
FROM node:22-alpine AS frontend

WORKDIR /build/web
COPY web/package.json web/package-lock.json* ./
RUN npm ci
COPY web/ .
RUN npm run build

# ── Stage 2: Build Go backend (with embedded frontend) ──
FROM golang:1.25-alpine AS backend

RUN apk add --no-cache swig git

WORKDIR /build/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download

# Copy frontend dist for Go embed
COPY --from=frontend /build/web/dist/ internal/ui/dist/

COPY backend/ .
RUN go build -ldflags="-s -w" -o /build/mihombreng ./cmd/server

# ── Stage 3: Download Mihomo + assets ──────────────────
FROM alpine:latest AS downloader

RUN apk add --no-cache wget curl unzip tar gzip

WORKDIR /downloads

ARG MIHOMO_VERSION=v1.19.35
ARG GEO_COMMIT=cb89c024b7c3158f33889bef9ca569b0ac2c0eeb
ARG ZASHBOARD_VERSION=v3.30.0
ARG METACUBEXD_VERSION=v1.280.2
ARG YACD_COMMIT=2d67ebfab3a8cd6cda6bd938366565d457f34768
# Pin sha256 aset (verifikasi sebelum unpack, mismatch = build gagal).
# Update: docs/openwrt/03-build-system.md. Geo dipin commit GEO_COMMIT + sha256.
ARG SHA256_AMD64_V1=9380a643f794c115f4ac25ee6a78267e88992290222dea2b3e3523ae5e622ccb
ARG SHA256_ARM64=c905e5b269be631c0b0335ea23e26693d168f01ffc6bedcd818f6e7fa86fcf94
ARG SHA256_ARMV5=5456e9fc3c8c5abb2be08a47caf86daabc382ee21ed4ddfad2df70b063bd9295
ARG SHA256_ARMV6=8d9f5d278b079f70aa220c481deb9500b6dc66008f45e93d78bb1d677d9e5bc6
ARG SHA256_ARMV7=d25c93042cbb908e84b48a02eb048fd134954d275b79fbe60d1da726614c8a68
ARG SHA256_GEO_COUNTRY_MMDB=c03dce77031b24ae3fe1aa1c2206cedf8cbbbd0b563002f6e83f71d72a8584aa
ARG SHA256_GEO_GEOIP_DAT=51f2d65dc6427334235b09e1477963c087241d25f0c16bbf9da744d1f4b51013
ARG SHA256_GEO_GEOSITE_DAT=3f8b92242820a1a3a21c5f6f6b826bbf5164c492120d7eb4555a3e5f06f67401
ARG SHA256_GEO_GEOIP_METADB=d86a5b7c669dc1563a7bae8bf34168bd01024d2ff18f919e9a416027bc8e610a
ARG SHA256_ZASHBOARD=1f91c014e61e768240a86ad0a9bd565b247ec5a0e26b125fb5d19076682905b7
ARG SHA256_METACUBEXD=feeae9a2fbd9fe63cb7ce9aafc009e4ddfc2fb51fedbb552848d827c4caec565
ARG SHA256_YACD=d11fc561f7ee1fd3de107534a885bdf15d2e2c68c4620e46055f1dc72eaeb034
ARG TARGETARCH

RUN case ${TARGETARCH} in \
    amd64) MIHOMO_ARCH="mihomo-linux-amd64-v1"; MIHOMO_SHA256="${SHA256_AMD64_V1}" ;; \
    arm64) MIHOMO_ARCH="mihomo-linux-arm64"; MIHOMO_SHA256="${SHA256_ARM64}" ;; \
    armv5) MIHOMO_ARCH="mihomo-linux-armv5"; MIHOMO_SHA256="${SHA256_ARMV5}" ;; \
    armv6) MIHOMO_ARCH="mihomo-linux-armv6"; MIHOMO_SHA256="${SHA256_ARMV6}" ;; \
    arm|armv7) MIHOMO_ARCH="mihomo-linux-armv7"; MIHOMO_SHA256="${SHA256_ARMV7}" ;; \
    *) echo "Unsupported architecture: ${TARGETARCH}" && exit 1 ;; \
    esac && \
    wget -q -O mihomo.gz "https://github.com/MetaCubeX/mihomo/releases/download/${MIHOMO_VERSION}/${MIHOMO_ARCH}-${MIHOMO_VERSION}.gz" && \
    echo "${MIHOMO_SHA256}  mihomo.gz" | sha256sum -c - && \
    gunzip mihomo.gz && \
    chmod +x mihomo

RUN wget -q -O country.mmdb "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/${GEO_COMMIT}/country.mmdb" && \
    echo "${SHA256_GEO_COUNTRY_MMDB}  country.mmdb" | sha256sum -c - && \
    wget -q -O geoip.dat "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/${GEO_COMMIT}/geoip.dat" && \
    echo "${SHA256_GEO_GEOIP_DAT}  geoip.dat" | sha256sum -c - && \
    wget -q -O geosite.dat "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/${GEO_COMMIT}/geosite.dat" && \
    echo "${SHA256_GEO_GEOSITE_DAT}  geosite.dat" | sha256sum -c - && \
    wget -q -O geoip.metadb "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/${GEO_COMMIT}/geoip.metadb" && \
    echo "${SHA256_GEO_GEOIP_METADB}  geoip.metadb" | sha256sum -c -

RUN mkdir -p ui/zashboard ui/metacubexd ui/yacd

RUN curl -fsSL -o zashboard.zip "https://github.com/Zephyruso/zashboard/releases/download/${ZASHBOARD_VERSION}/dist.zip" && \
    echo "${SHA256_ZASHBOARD}  zashboard.zip" | sha256sum -c - && \
    unzip -q zashboard.zip -d zashboard_temp && \
    mv zashboard_temp/dist/* ui/zashboard/ && \
    rm -rf zashboard_temp zashboard.zip

RUN curl -fsSL -o metacubexd.tgz "https://github.com/MetaCubeX/metacubexd/releases/download/${METACUBEXD_VERSION}/compressed-dist.tgz" && \
    echo "${SHA256_METACUBEXD}  metacubexd.tgz" | sha256sum -c - && \
    tar --no-same-owner -xzf metacubexd.tgz -C ui/metacubexd && \
    rm metacubexd.tgz

RUN curl -fsSL -o yacd.zip "https://github.com/MetaCubeX/Yacd-meta/archive/${YACD_COMMIT}.zip" && \
    echo "${SHA256_YACD}  yacd.zip" | sha256sum -c - && \
    unzip -q yacd.zip -d yacd_temp && \
    mv yacd_temp/Yacd-meta-${YACD_COMMIT}/* ui/yacd/ && \
    rm -rf yacd_temp yacd.zip

# ── Stage 4: Final image ──────────────────────────────
FROM alpine:latest

RUN apk add --no-cache ca-certificates iptables ip6tables iproute2 tzdata wget

RUN mkdir -p /etc/mihombreng/configs \
    /etc/mihombreng/proxy_providers \
    /etc/mihombreng/rule_providers \
    /etc/mihombreng/ui \
    /var/log

# Mihombreng binary (with embedded dashboard)
COPY --from=backend /build/mihombreng /usr/share/mihombreng/mihombreng

# Mihomo binary
COPY --from=downloader /downloads/mihomo /usr/bin/mihomo

# Geo assets
COPY --from=downloader /downloads/*.mmdb /etc/mihombreng/
COPY --from=downloader /downloads/*.dat /etc/mihombreng/
COPY --from=downloader /downloads/*.metadb /etc/mihombreng/

# Third-party dashboards
COPY --from=downloader /downloads/ui /etc/mihombreng/ui

WORKDIR /etc/mihombreng

EXPOSE 7777 9090 7890 7891 9091

HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
    CMD wget --no-verbose --tries=1 --spider http://localhost:7777/api/v1/app/config || exit 1

CMD ["/usr/share/mihombreng/mihombreng", "-c", "/etc/mihombreng/mihombreng.yaml"]
