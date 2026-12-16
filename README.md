<div align="center">
  <img src="docs/images/mihombreng.png" alt="Mihombreng Header Banner" width="100%" />
</div>

# Mihombreng

A lightweight, high-performance controller and dashboard for the **Mihomo (Clash Meta)** proxy core on OpenWrt and Linux servers. It features a Go backend API with an embedded React WebUI served as a single compiled binary.

[![Go Version](https://img.shields.io/badge/Go-1.24%2B-00ADD8?style=flat-square&logo=go)](https://golang.org)
[![React Version](https://img.shields.io/badge/React-19.0-61DAFB?style=flat-square&logo=react)](https://react.dev)
[![Vite](https://img.shields.io/badge/Vite-7.0-646CFF?style=flat-square&logo=vite)](https://vite.dev)
[![Tailwind CSS v4](https://img.shields.io/badge/Tailwind_CSS-v4.0-38BDF8?style=flat-square&logo=tailwindcss)](https://tailwindcss.com)
[![Platform Linux](https://img.shields.io/badge/Platform-Linux%20%7C%20OpenWrt-E34F26?style=flat-square&logo=linux)](https://openwrt.org)
[![License MIT](https://img.shields.io/badge/License-MIT-green.svg?style=flat-square)](LICENSE)

---

## ⚡ Key Features

*   **Core Lifecycle Management**: Start, stop, and restart the Mihomo core process programmatically with real-time process indicators.
*   **Routing Modes**: Seamless orchestration for transparent proxying including TUN, TProxy, Redirect, and Mixed packet interception.
*   **Diagnostics & Self-Healing**: Check host paths, filesystem permissions, DNS resolution, and TCP reachability. Self-heal via WebUI triggered automated recovery (DNS configurations reset, firewall flush, daemon restart).
*   **Real-Time Observability**:
    *   **Live Log Streaming**: High-efficiency WebSocket log stream with interactive search filter, pause controls, and multiple export formats (TXT, CSV, JSON).
    *   **Performance Graphs**: Interactive retro-brutalist bandwidth graphs (download/upload speed) using lightweight custom SVG lines, timeline zoom scales (1m, 2m, 5m), and rendering pause controls.
    *   **Connections Inspector**: Real-time traffic inspector displaying detailed routing paths, source IPs, DNS resolutions, and individual TCP flow termination controls.
*   **Config Editor**: Debounced YAML inline linting (squigglies), schema validation gates, and side-by-side Monaco DiffEditor comparison previews before changes are saved.
*   **Provider & Subscription Management**:
    *   **Auto-Scheduler**: Background task runner that periodically updates and pulls proxy profiles and rules subscriptions (daily, weekly, etc.) automatically.
    *   **File Inspector**: Detailed sync tracking with error indicator badges, sync error panels, and manual overrides.
*   **Backup & Restore**: Snapshot local configurations and restore history states from local disk or remote WebDAV cloud sync stores.
*   **Hardened Security**: Token authentication (Bearer & WebSocket subprotocol header authentication) and per-IP rate limiting security layers.
*   **Package Integration**: Configured packing scripts for Linux `systemd` and OpenWrt SDK (`procd` and LuCI package outputs).

---

## ⚖️ Design Philosophy & Comparison

Mihombreng is designed as a focused, lightweight alternative for users who value minimalist controls and rapid system response times over exhaustive, dense feature matrices. Below is an objective overview of how Mihombreng compares to traditional OpenWrt proxy clients such as **OpenClash**:

| Dimension | Traditional OpenClash | Mihombreng (This Project) |
|---|---|---|
| **Architecture** | Large-scale Shell scripts orchestrated by Lua & LuCI hooks on every action. | Single compiled Go binary hosting a Gin REST API + lightweight React SPA. |
| **Start/Stop Latency** | Direct rebuild of extensive configuration and DNS/routing maps (typically 15-30s). | Instantly shifts active kernel rules and restarts daemon processes (<2s). |
| **Resource Profile** | Higher CPU spikes on low-end hardware due to nested shell fork routines. | Exceptionally low footprint; leverages Go raw syscalls and optimized Rust FFI. |
| **Lifecycle State Hygiene** | Leaves intermittent iptables/ip-rule orphans if daemon is ungracefully stopped. | Explicit garbage collection steps on exit to guarantee routing tables are clean. |
| **Scope & Ruleset Depth** | Massive rule-writer interfaces, deep config builders, and multiple core options. | Focused on Clash Meta (Mihomo) essentials, focusing on speed and clean defaults. |

---

## 📸 Screenshots

### Dashboard
<div align="center">
  <img src="docs/images/dashboard.png" alt="Mihombreng Dashboard" width="90%" style="border-radius: 8px; border: 2px solid #000;" />
</div>

### Mihomo Core Status & Logs
<div align="center">
  <img src="docs/images/mihomo.png" alt="Mihomo Status and Logs" width="90%" style="border-radius: 8px; border: 2px solid #000;" />
</div>

### Settings & Backups
<div align="center">
  <img src="docs/images/settings.png" alt="Settings and Backups" width="90%" style="border-radius: 8px; border: 2px solid #000;" />
</div>

---

## 🚀 Quick Start

### Local Build

Compile both frontend and backend assets into a single static executable binary:

```bash
cd backend
make build
```

This pipeline automatically:
1. Builds the React production bundle in `web/`
2. Runs Go swagger documentation gen (`swag init`)
3. Embeds `web/dist` inside the backend assembly
4. Compiles the unified binary file at `backend/bin/mihombreng`

### Run Locally

Start the controller using the default configuration profile:

```bash
cd backend
./bin/mihombreng -c ../defaults/mihombreng.yaml
# Open your browser at http://localhost:7777
```

### Linux Redeployment

To build, install, and restart the systemd service on a remote target host:

```bash
cd /home/<user>/GITHUB/mihombreng/backend
make build
sudo install -m 755 bin/mihombreng /usr/share/mihombreng/mihombreng
sudo systemctl restart mihombreng
```

Verify service endpoint health and status responses:
```bash
# Check version endpoint
curl -i http://127.0.0.1:7777/api/v1/mihomo/api/version

# Query runtime status
curl http://127.0.0.1:7777/api/v1/mihomo/status
```

### OpenWrt Installation

OpenWrt <= 24.10 uses `.ipk` packages via `opkg`; OpenWrt 25.12 uses `.apk`
packages via `apk` (there is no `opkg` on 25.12). Transfer and install the
package matching your firmware:

```bash
# OpenWrt <= 24.10 (.ipk / opkg)
scp mihombreng_*.ipk luci-app-mihombreng_*.ipk root@openwrt:/tmp/
ssh root@openwrt "opkg install /tmp/mihombreng_*.ipk /tmp/luci-app-mihombreng_*.ipk"

# OpenWrt 25.12 (.apk / apk; --allow-untrusted for locally built packages)
scp mihombreng-*.apk luci-app-mihombreng-*.apk root@openwrt:/tmp/
ssh root@openwrt "apk add --allow-untrusted /tmp/mihombreng-*.apk /tmp/luci-app-mihombreng-*.apk"
```

For complete installation steps, troubleshooting tips, and packaging procedures, see the [docs/04-installation.md](docs/04-installation.md) guide.

---

## 📂 Project Structure

```text
mihombreng/
├── backend/                  Go backend (Gin REST API)
│   ├── cmd/server/           Main server entrypoint
│   ├── internal/
│   │   ├── http/
│   │   │   ├── handler/      Domain-specific route handlers (Mihomo, config, etc.)
│   │   │   ├── middleware/   CORS, authentication, rate limits
│   │   │   └── router/       API path declarations
│   │   ├── service/          Mihomo lifecycle, iptables, backup core processes
│   │   ├── domain/           Service interfaces
│   │   ├── converter/        Proxy subscription parser (vmess/vless/trojan/ss)
│   │   └── ui/               Embedded compiled React bundle
│   └── dist/                 Go production build target folder
├── defaults/                 Default configurations & YAML templates
├── deploy/
│   ├── docker/               Docker and Compose configuration setups
│   └── systemd/              Systemd unit file setups (Linux platform)
├── docs/                     Operational documentation and design metrics
├── scripts/                  Packaging and platform-specific helper scripts
└── Makefile                  Main packaging & deployment automation orchestration
```

---

## 📖 Documentation

Explore the detailed architecture and components of the Mihombreng controller:

*   📘 **[System Architecture](docs/01-architecture.md)** — Architectural diagrams, state machines, and lifecycle triggers.
*   🚦 **[API Reference](docs/02-api-reference.md)** — Complete OpenAPI specification documentation.
*   ⚛️ **[Frontend Workspace](docs/03-frontend.md)** — Layout rules, theme systems, and drawing controls.
*   💾 **[Deployment Guide](docs/04-installation.md)** — Installation checklists for Linux/OpenWrt target structures.
*   🗺️ **[Development Roadmap](docs/05-roadmap.md)** — Milestones, pending integrations, and design goals.

---

## 🛠️ Technology Stack

| Layer | Choice |
|---|---|
| **Backend API** | Go 1.25, Gin HTTP Router, Zerolog Structured Logs, Go-YAML |
| **Frontend UI** | React 19, Vite 7 (TSX), Tailwind CSS v4, Lucide Icons, Monaco Editor |
| **Proxy Core** | Mihomo (Clash Meta) Core Process Integration |
| **Deployment Platforms** | OpenWrt SDK (procd, nftables), Linux target platforms (systemd) |

---

## 📃 License

Distributed under the MIT License. See the [LICENSE](LICENSE) file for more information.
