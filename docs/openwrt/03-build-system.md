# Build System

Build system design for OpenWrt packages.

## Design Philosophy

Current implementation is no longer "thin SDK Makefiles + heavy external build script".

Current reality:

- SDK Makefiles contain real build logic
- source is copied from mounted CI workspace (`/feed/...`)
- frontend is built inside SDK package build with `npm ci`
- Swagger docs are treated as pre-generated tracked artifacts
- smoke CI can skip heavy runtime asset downloads with placeholders

This design favors CI portability and removes the need to clone source during SDK builds.

## Current Build Flow

```
make openwrt-build ARCH=aarch64
      │
      ▼
GitHub Actions or local OpenWrt build flow
      │
      ├── Prepare local feed layout
      │     ├── mihombreng/Makefile
      │     ├── defaults/*
      │     └── luci-app-mihombreng/root/*
      │
      ├── openwrt/gh-action-sdk@v11 mounts repo as /feed
      │
      ├── Build/Prepare copies source from:
      │     ├── /feed/web
      │     ├── /feed/backend
      │     └── /feed/defaults
      │
      ├── Build/Compile
      │     ├── npm ci && npm run build
      │     ├── copy web/dist into backend/internal/ui/dist
      │     ├── use pre-generated backend/docs/*
      │     ├── cross-compile Go binary
      │     └── fetch or synthesize runtime assets
      │
      └── Package/install assembles final package
```

## Core Package Design

### `deploy/openwrt/mihombreng/Makefile`

Key points in current Makefile:

- no `PKG_SOURCE_URL` clone from GitHub
- `Build/Prepare` copies source from mounted `/feed`
- frontend build uses `npm ci`
- Swagger docs are **not** regenerated in package build
- `SMOKE_BUILD=1` switches heavy runtime assets to placeholders

### Source Preparation

```makefile
define Build/Prepare
	cp -a /feed/web $(PKG_BUILD_DIR)/web
	cp -a /feed/backend $(PKG_BUILD_DIR)/backend
	mkdir -p $(PKG_BUILD_DIR)/files
	cp -a /feed/defaults/* $(PKG_BUILD_DIR)/files/
endef
```

Why this matters:

- works for private or public repos
- avoids SDK-time GitHub auth issues
- guarantees build uses checked-out commit exactly

### Compile Phase

Current compile stage does:

1. Build frontend with `npm ci && npm run build`
2. Copy SPA into `backend/internal/ui/dist`
3. Use pre-generated Swagger docs already in `backend/docs/`
4. Cross-compile `backend/cmd/server`
5. Either:
   - download real runtime assets for full build
   - or generate placeholders for smoke build

### Smoke Build Mode

Smoke build is enabled via environment variable:

```makefile
SMOKE_BUILD=1
```

When enabled, package build skips real downloads for:

- Mihomo binary
- `country.mmdb`
- `geoip.dat`
- `geosite.dat`
- `geoip.metadb`
- Zashboard UI bundle
- MetaCubeXD UI bundle

Instead it creates lightweight placeholders so package assembly still validates.

This is meant for:

- fast dev CI
- PR validation
- package rule sanity checks

It is **not** meant as release-quality payload validation.

### Full Build Mode

Full build keeps real downloads for all runtime assets.

This is the production-faithful path used on:

- `master`
- manual `workflow_dispatch`

## LuCI Package Design

### `deploy/openwrt/luci-app-mihombreng/Makefile`

LuCI package remains simple:

- init script install
- menu JSON install
- ACL JSON install
- LuCI JS view install

No heavy compile step is required there.

## Local Build Commands

```bash
make openwrt-build ARCH=aarch64
make openwrt-clean
```

`ARCH=` is required.

Examples of current OpenWrt SDK arch names:

- `x86_64`
- `aarch64_generic`
- `arm_cortex-a7`
- `mips_24kc`

## Current Architecture Mapping

| OpenWrt Arch | Go Arch | Mihomo Arch |
|--------------|---------|-------------|
| x86_64 | amd64 | amd64 |
| aarch64_generic | arm64 | arm64 |
| arm_cortex-a7 / arm_cortex-a9 | arm (GO_ARM=5) | armv5 |
| arm_cortex-a15_neon-vfpv4 | arm (GO_ARM=7) | armv7 |
| mips_24kc | mips | mips-softfloat |

## Dependencies

### Host / SDK Tools

- `node` / `npm` — frontend build
- `golang` — Go cross-compilation
- `wget` / `curl` — runtime asset downloads in full build
- `unzip` / `tar` — archive extraction in full build

### Not used anymore in package build

- `swag` installation at build time
- `go mod tidy` during package build
- GitHub source cloning during package build

## CI Optimizations Already Applied

Current workflow-side optimizations:

- dev/PR smoke build split from full matrix
- Node cache via `web/package-lock.json`
- Go cache via `backend/go.sum`
- `npm ci` instead of `npm install`
- pre-generated Swagger docs
- smoke-mode placeholders for heavy assets

## Runtime Asset Strategy

### Full Build

Downloads real:

- Mihomo
- GeoIP / Geosite assets
- Zashboard
- MetaCubeXD

### Smoke Build

Creates placeholders for those assets.

Tradeoff:

- much faster CI
- lower runtime fidelity
- still validates package structure and install rules

## Troubleshooting

### Common Issues

1. **Source copy fails**: verify `/feed/web`, `/feed/backend`, `/feed/defaults` exist in mounted workspace
2. **Frontend build fails**: inspect `npm ci` output inside SDK step
3. **Go cross-build fails**: verify target `GOARCH`, `GOARM`, `GOMIPS` mapping
4. **Smoke package install phase fails**: ensure placeholder files still satisfy `Package/install`
5. **Full build asset download fails**: check external release URLs and network access

### Debug Tips

- Smoke build proves package logic, not release payload quality
- Full build remains final validation path
- If local test is needed, reproduce with `ARCH=<arch>` and inspect generated `$(PKG_BUILD_DIR)` contents

## Notes on Historical Docs

Some older planning docs still reference:

- `scripts/build-openwrt.sh` as main package build engine
- `PKG_SOURCE_URL` GitHub cloning
- runtime Swagger regeneration

Those describe earlier design intent, not current implementation.


## Pinned third-party assets (supply chain)

Build downloads (Mihomo core, geo data, Zashboard, MetaCubeXD, Yacd) are
pinned by version **and** sha256, and verified before unpacking; a mismatch
fails the build hard. Pin locations (keep all of them in sync):

- `Makefile` (root, deb/arch packages + `download-assets`)
- `scripts/build-openwrt.sh`
- `deploy/docker/Dockerfile` (build args)
- `deploy/openwrt/mihombreng/Makefile` (OpenWrt package; core hash selected
  per `MIHOMO_ARCH`, unknown architecture = hard failure, except
  `SMOKE_BUILD=1` placeholder builds)

Current pins (2026-12-16): Mihomo `v1.19.35`, Zashboard `v3.30.0`,
MetaCubeXD `v1.280.2`, Yacd at gh-pages commit
`2d67ebfab3a8cd6cda6bd938366565d457f34768`. Geo data
(`MetaCubeX/meta-rules-dat`) only publishes a rolling `latest` release with
no dated tags, so it is pinned to an immutable commit of upstream's
`release` branch (`GEO_COMMIT=cb89c024b7c3158f33889bef9ca569b0ac2c0eeb`,
released 2026-12-16) fetched via raw.githubusercontent.com, plus sha256.
To update geo: take the new `release` branch head
(`git ls-remote https://github.com/MetaCubeX/meta-rules-dat.git release`),
download the four files at that commit, and update `GEO_COMMIT` + hashes in
all pin locations. Verification is fail-hard in every build path
(`&&` chaining in the OpenWrt package Makefile/Dockerfile, separate recipe
lines in the root Makefile, `set -e` in the script): a hash mismatch fails
the build before unpacking. Hashes were computed from the official GitHub
assets (Zashboard's also matches the digest published by the GitHub API).

### Updating a pin

1. Download the new asset from the official release page, e.g.
   `curl -fsSLO https://github.com/MetaCubeX/mihomo/releases/download/<ver>/mihomo-linux-arm64-<ver>.gz`
2. `sha256sum <file>` and update the version + every `SHA256_*` for that
   asset in all pin locations above (core: all architectures).
3. Rebuild one target per path (root `make download-assets`, Docker,
   OpenWrt package) and confirm `sha256sum -c` passes before unpacking.

### Local OpenWrt SDK builds

`Build/Prepare` copies sources from `$(MIHOMOMBRENG_SRC_DIR)`, default
`/feed` (the `gh-action-sdk` layout). For a local SDK checkout override it:
`make package/mihombreng/compile MIHOMOMBRENG_SRC_DIR=/path/to/mihombreng`.
