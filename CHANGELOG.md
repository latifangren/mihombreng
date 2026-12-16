# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.2.8] - 2026-12-16

### Added
- **Routing mode design implemented (stages 1-5, `docs/routing-mode-design.md`)**: mode switching is a transaction (desired/installed/healthy state recorded + persisted, cleanup error aborts, final invariant mandatory, rollback restores the full previous config); honest per-mode invariants (TUN auto-route table 2022 + fw4 zone, TProxy table/chains/policy rule/local route/core port/bridge sysctl, Disable negative invariant, no hardcoded health fields); AGH-front as an orthogonal dimension (TProxy DNS chain respects it, DNS port from core config, `dns-hijack` restored when AGH-front is turned off, DHCP option 6 also in Disable mode, AGH answering probe); preflight (`mihomo -t` before start, `tproxy-port`/`routing-mark` aligned, OpenWrt kmod + mark-conflict checks, policy-routing errors returned); precise self-healing (repair only the state named by the invariant, fast TUN device watcher, installed-vs-desired in health details, AGH-front toggle + TUN bypass warning in Settings). Stage 6 live matrix on router remains: `scripts/live-routing-matrix.sh`.

### Security
- **Safe defaults**: Mihomo `external-controller` now binds `127.0.0.1:9090` (was `0.0.0.0`), the hardcoded default Mihomo secret and public dashboard CORS origins / `allow-private-network` were removed from the shipped config, Swagger is off by default everywhere, and example credentials were blanked. Auth token / Mihomo secret are generated per-install on first run instead of shipping shared defaults.
- **Pinned build assets**: Mihomo core bumped to `v1.19.35`; core, geo data, Zashboard (`v3.30.0`), MetaCubeXD (`v1.280.2`) and Yacd (pinned commit) downloads are version- + sha256-pinned and verified before unpacking in the root Makefile, OpenWrt script/package, and Dockerfile. Geo data is pinned to an immutable `meta-rules-dat` `release`-branch commit (`GEO_COMMIT`) plus sha256, with fail-hard verification in every build path (the OpenWrt package Makefile previously chained downloads with `;`, letting a geo hash mismatch pass silently). See `docs/openwrt/03-build-system.md` for the update procedure.

### Fixed
- **AGH-front deadlock**: the AGH answering probe no longer gates `SetupRouting`/mode-switch final invariant. AGH's upstream is Mihomo's DNS port, which exists only after the core starts, and the core starts only after setup passes — gating on AGH answering timed out, rolled back the TUN zone, and the core never started (live 2026-12-16). AGH health is now post-start only (`agh_answering`/`agh_detail` in health details; dead AGH turns health red, core still starts).
- **OpenWrt TUN fw4 zone**: TUN mode now registers the TUN device (`Meta`) in the `lan` fw4 zone via UCI (idempotent, removed on stop/disable) and the health invariant verifies the live `accept_to_lan` chain. Previously fw4's drop forward policy rejected LAN->TUN on stock OpenWrt — Wi-Fi clients had no internet while health stayed green (live incident 2026-12-16).
- **AdGuard Home in front (`agh_front`)**: new `mihomo.routing.agh_front` option removes `tun.dns-hijack` (which bypassed AGH filtering) and makes the DHCP DNS advertisement explicit (`dhcp.lan.dhcp_option=6,<lan-ip>`) when dnsmasq is moved off `:53` — otherwise clients received no DNS server in their lease.
- **Postinst no longer starts the service**: fresh install only enables; upgrades respect the previous enable/disable state. Installing no longer takes over LAN routing unasked.
- **Auth token prompt**: the WebUI now asks for the API auth token when the backend returns 401 (fresh installs generate one on first run), stores it in `localStorage`, and retries; a rejected token prompts again. Previously the UI only read a stored token that nothing ever set, leaving fresh installs stuck on "unauthorized / SYSTEM OFFLINE".
- **OpenWrt procd triggers**: parameterized respawn (`3600 5 5`), `wan` interface-up trigger with 15s debounce re-applies routing after reconnect/fw4 reload, and the dead UCI reload trigger (config is YAML) was removed.
- **OpenWrt 25.12 docs**: README/install docs now distinguish `.ipk`/`opkg` (<= 24.10) from `.apk`/`apk add --allow-untrusted` (25.12).
- **Local SDK builds**: OpenWrt `Build/Prepare` source root is overridable via `MIHOMOMBRENG_SRC_DIR` (default `/feed` for gh-action-sdk) instead of a hardcoded absolute path.

### Changed
- **Single routing mode**: Settings/Dashboard now offer one Mode (TUN / TProxy / Disable) for TCP+UDP instead of separate TCP/UDP selects; TUN device/stack fields show only in TUN mode and bypass lists only in TProxy mode. The `tcp`/`udp` config fields remain for compatibility but must agree: legacy mixed values and the removed `redirect` mode are migrated on load (tun wins, otherwise tproxy) with a warning, the API rejects mixed/redirect submissions, and routing setup normalizes defensively so two routing managers can never be installed at once.
- **CI/toolchain**: Node 20 (EOL) replaced by Node 22 (release/Docker) and a 22/24 CI matrix; CI now runs `go vet`, `govulncheck`, and `go test -race`. AGENTS.md toolchain updated to Go 1.25 / Node 22-24.
- Removed the committed 44 MB `backend/server` binary and `backend/build_errors.txt`; `.gitignore` now covers local build binaries.

## [1.2.7] - 2026-07-27

### Added
- **Decoupled TUN stack & device**: Separated TUN Device Name (Meta, tun0) and TUN Stack Type (system, gvisor, mixed) dropdown configuration params in Settings WebUI to eliminate driver mapping confusion.
- **Monaco Editor Auto-Restart**: Implemented automatic Mihomo core restart triggers on raw editor saves when updating the active configuration slots.

### Fixed
- **Robust Zombie Process Cleanup**: Extended the core daemon startup sequence to perform automatic OS-level wildcard pid cleanup, avoiding port 9090 reservation lockups from orphaned instances.
- **Correct Auto-Restart Settings Validation Route**: Fixed config updates not triggering core restarts when modifying crucial routing/firewall parameters while Auto-Restart watchdog is disabled.

## [1.2.6] - 2026-07-27

### Added
- **Granular Health Check & Diagnostics**: Added kernel-level health check engine for TUN and TPROXY routing modes (`/mihomo/status` API and `/diagnostics` UI).
- **Full WebUI Settings Management**: Exposed all `mihombreng.yaml` configuration parameters in `/settings` (boot behavior `auto_start`, server port/host, API security auth token, log rotation, and backup policies).
- **Expanded OpenWrt Smoke Build Testing Matrix**: Extended target builds in GHA test runners to compile the `aarch64_generic` architecture under both `openwrt-24.10` (.ipk) and `openwrt-25.12` (.apk) target versions, verifying target builds for STB devices on push.
- **Rust Subscription Converter & C-ABI FFI**: Introduced a high-performance Rust crate (`crates/mihombreng-converter`) for SIMD-accelerated Base64 payload decoding and zero-copy proxy link extraction (VMess, VLess, Trojan, Shadowsocks). Integrated with Go via CGO FFI bindings (`ParseSubscriptionRust`) with an automatic native Go fallback when CGO or Rust library is disabled.
- **Interactive YAML Config Auto-Correction**: Implemented backend AST-based auto-correction endpoint (`POST /api/v1/mihomo/configs/autofix`) to inject missing mandatory Mihomo system keys (`external-controller`, `secret`, `mode`) while preserving comments and custom user rules. Added an "Auto-Fix & Format" button in the Monaco Editor toolbar alongside an interactive side-by-side Diff Preview modal for reviewing proposed fixes before applying.
- **Rust IP CIDR & Boundary Merger**: Added FFI capabilities (`parse_and_merge_cidrs`) to the Rust converter crate to parse lists of CIDRs, perform zero-copy sorting, merge adjacent/overlapping subnets, and export boundaries configured with an increment byte matching nftables interval expectations. Integrated seamlessly with the routing service (`tproxy.go`) with build tag isolation and pure Go fallback.
- **Flexible Auto-Restart Settings**: Expanded the Mihomo core auto-restart configurations with granular triggers for unexpectedly stopped processes (watchdog watchdog), configuration document updates, network interface adjustments, and scheduled time-based operations (hourly/daily).
- **Dashboard Recovery Toolbar**: Created a "Quick Maintenance" footer segment inside the Routing Control card on the main dashboard, adding one-click buttons to reload firewall rules, flush DNS resolver caches (`dnsmasq`), and restart the Mihomo core.

### Fixed
- **Dual-Casing Config Serialization**: Implemented client-side dual-casing serialization for configuration updates, preventing backend config overwrites or empty value erasures during mixed-version router updates.
- **CORS Integrity Retention**: Prevented WebUI config updates from wiping API CORS settings (`allowed_origins`, `allowed_methods`) on disk.
- **Accurate TUN Routing Diagnostics**: Replaced netlink table listing with robust shell-based routing table lookups (`ip route show table`) to properly verify gateway paths inside extended routing databases (Table 2022).
- **API JSON Casing Mismatch**: Aligned backend API JSON serialization casing to perfectly match React model schemas, eliminating undefined state crashes when referencing routing and server configuration properties.
- **Transparent Routing Table Verification**: Fixed TUN mode routing table verification and default gateway check to lookup specifically tables 2022 and 200 instead of default main table.
- **Orphaned Policy Rule Garbage Collection**: Fixed transition from TUN to TPROXY mode preventing stale priorities (9000-9010) and detached Meta interface entries from remaining in kernel rule databases.
- **Diagnostics Provider Anti-Bot By-pass**: Fixed HTTP 403 Forbidden on geoip provider lookup by using desktop User-Agent headers.
- **CI CGO Build Tag Isolation**: Isolated Rust CGO FFI bindings behind explicit `//go:build cgo && rust_ffi` tags (and `//go:build !cgo || !rust_ffi` for fallback) to prevent GCC linker errors (`undefined reference to free_proxy_array`) during standard `go test ./...` runs in GitHub Actions CI pipelines.

### Changed
- **Settings Workspace Polish**: Redesigned remaining settings sub-sectors (App Info, Logging, Backup, Raw Editor) with high-end color markers, validation helpers, formatters, and navigational shortcut components.
- **Exposed Auto-Restart Policies**: Decoupled auto-restart triggers from structural master toggles, laying out flat checkboxes for crash watchdog, config change sync, interface transitions, routing failure, and scheduled reboots.
- **Visual Retro Accent Guides**: Added distinct neo-brutalist alert color themes (red, yellow, blue, green) to active reboot triggers inside settings for transparent control visualization.
- **Visual Uptime and Core Sync**: Synchronized Topbar active tunnel mode indicator to read directly from active running kernel states (`status.health.mode`) instead of configuration preview values on disk, preventing visual layout mismatches before daemon restart.
- **TUN Interface Configuration Experience**: Upgraded TUN device input box to an interface/stack dropdown picker selecting common targets (`Meta`, `tun0`, `gvisor`, `mixed`, `system`) natively without typing.

## [1.2.5] - 2026-07-18

### Added
- **User-Mode Config Fallback (XDG)**: When running the binary without an explicit `-c` flag on a system where `/etc/mihombreng/` is not writable (e.g. downloaded binary, non-root user), the application now automatically falls back to `~/.config/mihombreng/mihombreng.yaml`. The fallback config is fully bootstrapped with user-relative paths (`working_dir`, `config_path`, `logging.file`) so mihomo can be run without `sudo` out of the box. Packages (`.deb`, `.ipk`, `.apk`) and `systemd` deployments are unaffected as they always pass `-c` explicitly.

### Changed
- **Mihomo Core v1.19.29**: Updated default bundled Mihomo core version to `v1.19.29` across Dockerfile, docker-compose, and OpenWrt package Makefiles.
- **Dockerfile Go Runtime**: Updated Docker build stage from `golang:1.23-alpine` to `golang:1.25-alpine` to match `go.mod` toolchain requirement.
- **Docker Build MIHOMO_VERSION Propagation**: Fixed `docker-build` Makefile target to pass `--build-arg MIHOMO_VERSION=$(MIHOMO_VERSION)` so the single Makefile variable controls the Mihomo version in Docker builds.
- **OpenWrt ARM GOARM Support**: Added `GOARM` variable support to `scripts/build-openwrt.sh` with default `GOARM=7` for ARM targets (matching OpenWrt Makefile convention). Accepts `--goarm=<5|6|7>` flag for explicit override.
- **Release Workflow Toolchain Alignment**: Updated CI and release workflows to use Go 1.25, matching `backend/go.mod`.
- **OpenWrt Release Artifact Naming**: Fixed OpenWrt 25.12 `.apk` artifact naming to derive release target names from the matrix instead of fragile package filename parsing, preventing duplicated `.apk.apk` filenames.
- **OpenWrt Target Matrix Expansion**: Added `mips_34kc` and `mipsel_24kc` to the OpenWrt release matrix for broader router chipset coverage.
- **Android Release Asset Naming**: Renamed Android raw command-line binary artifact from `.apk` suffix to `mihombreng-<version>-android-arm64` to avoid implying it is an installable Android package.
- **Docker Healthcheck Path**: Corrected Docker healthcheck endpoint from `/api/app/config` to `/api/v1/app/config`.
- **Manual Release Workflow Maintenance**: Updated manual publish workflow release action to `softprops/action-gh-release@v2` and refreshed default release tag metadata.
- **OpenWrt IPK Artifact Naming**: Standardized OpenWrt 24.10 `.ipk` artifact names from matrix targets to preserve full package architecture names such as `aarch64_cortex-a53` and `arm_cortex-a15_neon-vfpv4`.
- **OpenWrt Target Coverage**: Removed `mips_34kc` from release and build matrices after SDK image not found on 24.10 and 25.12.

## [1.2.4] - 2026-07-15

### Added
- **Multi-Architecture Release Pipeline**: Redesigned CI/CD workflow to support extensive OpenWrt compilation matrix (Cortex A53, A72, MIPS, x86 targets) and Linux architectures.
- **Auto Checksums Generation**: Automatically generates a `SHA256SUMS` file tracking every package build inside the release payload.
- **Update Check Service**: Added `/app/check-update` endpoint in backend linked with a safety warning banner on Dashboard and Settings, reminding of manual backup checks.
- **Conffiles Configuration Guard**: Configured package manifests for OpenWrt, Debian, and Arch systems to protect critical configuration yaml files from being overwritten during firmware upgrades.

### Changed
- **Unified Release Pipeline**: Consolidated GHA jobs into a single pipeline inside `release.yml`, reducing duplicate runs.
- **Artifact Naming Standards**: Standardized artifact outputs across Android (.apk wrapper), Linux binaries, OpenWrt packages (.ipk/.apk), LuCI, and Debian/Ubuntu packages.

## [1.2.3] - 2026-07-15

### Added
- **Read-Only Markdown Files Support**: Implemented read-only rendering mode for Markdown (`.md`) documentation files in the Config Editor and File Manager to prevent users from breaking system documents. This adds special badges, skips Monaco text editor edits, and locks action gates.

### Changed
- **Official GeoIP/Geosite Repositories**: Replaced outdated `rtaserver/meta-rules-dat` download URLs with the official `MetaCubeX/meta-rules-dat` repository across Makefiles and Docker configurations.
- **Unified Config Template**: Consolidated three redundant default config files in package bundles into a single, clean `config.yaml` using optimal Fake-IP, TUN, and Sniffer rules from the official metadata.

### Fixed
- **Backend Documentation Access**: Updated backend file handlers to allow reading and downloading `.md` files without throwing YAML extension enforcement errors.

## [1.2.2] - 2026-07-14

### Fixed
- **Mihomo Config Key Compatibility**: Reverted config keys `proxy-provider` and `rule-provider` back to their mandatory plural forms (`proxy-providers` and `rule-providers`) in all default configuration templates to prevent Mihomo core startup crashes, while maintaining singular URL paths for API consistency.

## [1.2.1] - 2026-07-14

### Added
- **CI Auto-Release Workflow**: Implemented automated release process via GitHub Actions triggered by pushing tags or manual workflow dispatches.
- **Dynamic Package Versioning**: Overhauled Makefiles to extract package versions and releases dynamically from defaults configuration file.

### Fixed
- **Modal Input Focus Loss**: Resolved focus loss on keypress in modal inputs across the application (e.g. create/rename modals) by refactoring hook dependencies.
- **WebSocket Streaming Goroutine Leaks**: Prevented websocket resource leaks by handling client disconnection signals to cleanly shutdown ticker loops and HTTP reader streams in logs, connections, and system log file tailing.
- **MihomoService Concurrency & Data Race**: Locked access with RWMutex to start/stop processes and verify outbound routing status, resolving background data races and concurrent goroutines accumulation.
- **Goroutine-free IP Rate Limiter**: Overhauled rate limiting middleware to clean stale visitor allocations dynamically inline, removing background goroutines leaks entirely.

### Changed
- **Singular Endpoint Paths Uniformity**: Standardized API paths and React components from plural (`proxy-providers` / `rule-providers`) to singular (`proxy-provider` / `rule-provider`) for uniform REST design.

## [1.2.0] - 2026-06-28

### Added
- **Monaco Editor Inline YAML Linting**: Integrated backend error offset parsing with Monaco Editor's model markers to display real-time, on-the-fly syntax validation errors (squigglies) and jump navigation warnings in the config editor workspace.
- **Diagnostics Self-Healing Recovery Actions**: Implemented backend-driven recovery targets accessible through direct WebUI action buttons to execute specific self-healing commands (restarting `mihomo`/`go` controller daemon, resetting DNS server, flushing/reloading `iptables`/`nftables` packet filters).
- **Transactional Routing Orchestration**: Integrated transactional routing status control gates, a pre-flight `/routing/validate` API validation endpoint, post-failure rollbacks, and sequential startup/shutdown Rule cleaning routines.
- **Retro Bandwidth Velocity Charts**: Developed a high-performance bandwidth metrics tracker featuring a sliding window buffer, Pause rendering controls, timeline zoom scopes (1m, 2m, 5m), and light custom SVG speed graphs.
- **Automated Profile Subscription Scheduler**: Added a background worker daemon in Go to periodically fetch and update profile subscriptions automatically on configurable interval ticks (daily, weekly, etc.).
- **Provider Sync Inspector**: Implemented validation error feedback badges and manual sync actions in the provider's side drawer.

## [1.1.0] - 2026-06-28

### Added
- **API Token Authentication**: Added optional `api.auth_token` configuration to authenticate REST APIs and WebSocket endpoints (via Bearer header token, query parameter `?token=...`, or WebSocket Subprotocols).
- **IP-based Rate Limiting**: Added client IP-based token-bucket rate limiter using Go's `golang.org/x/time/rate`, offering global configurable request limits via `api.rate_limit`.
- **Mihomo Core Reverse Proxy**: Overhauled route `/api/v1/mihomo/api/*path` to proxy all standard HTTP methods and WebSocket upgrades using `httputil.ReverseProxy` and Gorilla `websocket` tunnels. Enables secure localhost-only binding (127.0.0.1:9090) of the Mihomo external controller.
- **Frontend Token Integration**: Updated web SPA services (`api.ts` and `ws.ts`) to transparently retrieve and append the authorization token from client local storage.
- **CI Workflow Hardening**: Integrated frontend Vitest execution and backend tests into Git Action checks.

## [1.0.0] - 2026-06-28

### Added
- **Logs Export Formats**: Added client-side export options to download filtered logs in raw TXT, CSV spreadsheet, or structured JSON format.
- **Swagger UI Integration**: Added a direct link in the Settings page to access the built-in Swagger API documentation console served at `/docs/index.html`.
- **Keyboard Shortcuts**: Added Monaco Editor system keyboard shortcuts `Ctrl+S` (Save current), `Ctrl+Shift+S` (Save All), `Ctrl+Alt+Z`/`Ctrl+Alt+R` (Revert Draft), `Alt+D` (Toggle Diff View), and `Alt+V` (Validate Config).
- **Config Editor Diff View**: Added side-by-side Monaco DiffEditor comparison support to preview modified properties against saved disk buffers before persisting configuration changes.

### Changed
- **Backup Retention Hardening**: Hardened Backup service retention cleaning routines. The service now checks for OS file removal errors, logs failures correctly, and automatically executes retention when creating backups.
- **API Error Propagation**: Updated backend Mihomo API proxies to check and return raw connection and IO read errors instead of silent zero-value responses.
- **Config Editor File Layouts**: Corrected config editor update routing on the frontend so configs, proxy providers, and rule providers save to their correct backend directories.
- **Go Version Bump**: Updated backend toolchain compile configuration `go.mod` target to Go 1.24.
- **Code Splitting**: Wrapped all major frontend views in lazy dynamic imports to decrease primary bundle footprint.
- **Smoke Build Separation**: Split OpenWrt SDK image generation workflows in CI into a lightweight `smoke_build` and full release matrices to optimize validation speed.

### Fixed
- **OpenWrt 25.12 Toolchain Compatibility**: Added dynamic Go binary location fallback wrappers to support OpenWrt 25.12's new versioned `go1.26` binary resolution.
- **Infinite Backup Recursion**: Explicitly white-listed active runtime configuration folders for the backup archive to prevent infinite zip recursion when walking working directories.
- **DOMPurify Vulnerability**: Updated npm dependency overrides to patch security package warnings.
- **Empty Catches Audit**: Surfaced 19 previously empty `catch` blocks in frontend calls to proper toast and console logs interface handlers.
