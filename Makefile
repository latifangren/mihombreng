# Mihombreng Packaging

PKG_NAME:=mihombreng
PKG_VERSION:=$(shell grep -m 1 '^version:' defaults/mihombreng.yaml | awk '{print $$2}' | tr -d '"')
PKG_RELEASE:=1
PKG_MAINTAINER:=latifangren
PKG_DESC:=Mihombreng Core + Mihomo

# Architecture Mappings
PKG_ARCH_AMD64:=amd64
PKG_ARCH_ARM64:=arm64
PKG_ARCH_ARMHF:=armhf
PKG_ARCH_ARCH_X86_64:=x86_64
PKG_ARCH_ARCH_AARCH64:=aarch64
PKG_ARCH_ARCH_ARMV7H:=armv7h

BUILD_DIR:=build
CORE_DIR:=core
FILES_DIR:=defaults
SYSTEMD_DIR:=deploy/systemd

# Binary mappings
BIN_AMD64:=mihombreng-linux-amd64
BIN_ARM64:=mihombreng-linux-arm64
BIN_ARMHF:=mihombreng-linux-armv7

# Mihomo + aset pihak ketiga (pin versi & sha256)
# Aset pihak ketiga dipin versi + sha256 dan diverifikasi SEBELUM unpack;
# mismatch = build gagal keras. Cara update hash: docs/openwrt/03-build-system.md
# (unduh aset rilis resmi, sha256sum, ganti versi+hash di semua tempat pin).
# Geo: upstream meta-rules-dat hanya punya rilis rolling 'latest' (tanpa tag
# bertanggal), jadi dipin ke commit immutable branch 'release' (GEO_COMMIT,
# rilis 2026-12-16) + sha256 di bawah; update = ganti commit+hash sadar.

MIHOMO_VERSION:=v1.19.35
GEO_COMMIT:=cb89c024b7c3158f33889bef9ca569b0ac2c0eeb
ZASHBOARD_VERSION:=v3.30.0
METACUBEXD_VERSION:=v1.280.2
YACD_COMMIT:=2d67ebfab3a8cd6cda6bd938366565d457f34768
SHA256_AMD64_V1:=9380a643f794c115f4ac25ee6a78267e88992290222dea2b3e3523ae5e622ccb
SHA256_AMD64:=1230ba33f77f9da3a79583a4ebaacf12c4fb61884a4e9f178e96ced3f685f72a
SHA256_ARM64:=c905e5b269be631c0b0335ea23e26693d168f01ffc6bedcd818f6e7fa86fcf94
SHA256_ARMV5:=5456e9fc3c8c5abb2be08a47caf86daabc382ee21ed4ddfad2df70b063bd9295
SHA256_ARMV6:=8d9f5d278b079f70aa220c481deb9500b6dc66008f45e93d78bb1d677d9e5bc6
SHA256_ARMV7:=d25c93042cbb908e84b48a02eb048fd134954d275b79fbe60d1da726614c8a68
SHA256_MIPS_SOFTFLOAT:=5bd5836bfc92e0637da0921aae8615a9968b0a6f583cd290aba9a712587e1924
SHA256_MIPSLE_SOFTFLOAT:=3637b2b72c87cd38a5769ea01214226893e115bfd91af817f2e07f7cd1958c0d
SHA256_386:=139ca52dd4514cbe27e49643885005e82058e9a52ec966d71ee4bf971a901423
SHA256_GEO_COUNTRY_MMDB:=c03dce77031b24ae3fe1aa1c2206cedf8cbbbd0b563002f6e83f71d72a8584aa
SHA256_GEO_GEOIP_DAT:=51f2d65dc6427334235b09e1477963c087241d25f0c16bbf9da744d1f4b51013
SHA256_GEO_GEOSITE_DAT:=3f8b92242820a1a3a21c5f6f6b826bbf5164c492120d7eb4555a3e5f06f67401
SHA256_GEO_GEOIP_METADB:=d86a5b7c669dc1563a7bae8bf34168bd01024d2ff18f919e9a416027bc8e610a
SHA256_ZASHBOARD:=1f91c014e61e768240a86ad0a9bd565b247ec5a0e26b125fb5d19076682905b7
SHA256_METACUBEXD:=feeae9a2fbd9fe63cb7ce9aafc009e4ddfc2fb51fedbb552848d827c4caec565
SHA256_YACD:=d11fc561f7ee1fd3de107534a885bdf15d2e2c68c4620e46055f1dc72eaeb034
MIHOMO_URL_BASE:=https://github.com/MetaCubeX/mihomo/releases/download/$(MIHOMO_VERSION)
MIHOMO_ARCH_AMD64:=mihomo-linux-amd64-v1
MIHOMO_ARCH_ARM64:=mihomo-linux-arm64
MIHOMO_ARCH_ARMHF:=mihomo-linux-armv7

# GeoIP / Geosite (commit GEO_COMMIT branch release meta-rules-dat, dipin sha256)
URL_GEOIP_MMDB:=https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$(GEO_COMMIT)/country.mmdb
URL_GEOIP_DAT:=https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$(GEO_COMMIT)/geoip.dat
URL_GEOSITE:=https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$(GEO_COMMIT)/geosite.dat
URL_GEOIP_META:=https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$(GEO_COMMIT)/geoip.metadb
URL_ZASHBOARD:=https://github.com/Zephyruso/zashboard/releases/download/$(ZASHBOARD_VERSION)/dist.zip
URL_METACUBEXD:=https://github.com/MetaCubeX/metacubexd/releases/download/$(METACUBEXD_VERSION)/compressed-dist.tgz
URL_YACD:=https://github.com/MetaCubeX/Yacd-meta/archive/$(YACD_COMMIT).zip

# verify_sha256 <file> <expected-sha256> — gagal keras bila mismatch/kosong
define verify_sha256
	@test -n "$(2)" || { echo "ERROR: pin sha256 kosong untuk $(1)"; exit 1; }
	@echo "$(2)  $(1)" | sha256sum -c -
endef

.PHONY: all clean download-assets build-core build-amd64 build-arm64 build-armhf deb-amd64 deb-arm64 deb-armhf arch-x86_64 arch-aarch64 arch-armv7h build-all build-deb build-arch backend-build web-build docker-build help

help:
	@echo "Mihombreng Build System"
	@echo ""
	@echo "Packaging targets (CI):"
	@echo "  make build-all       - Build all packages (Debian + Arch)"
	@echo "  make build-deb       - Build Debian/Ubuntu packages"
	@echo "  make build-arch      - Build Arch Linux packages"
	@echo ""
	@echo "Development targets:"
	@echo "  make backend-build   - Build Go binary (single arch)"
	@echo "  make web-build       - Build frontend assets"
	@echo "  make docker-build    - Build Docker image"
	@echo ""
	@echo "Utility targets:"
	@echo "  make build-core      - Build multi-arch binaries + assets"
	@echo "  make download-assets - Download Mihomo, GeoIP, UI assets"
	@echo "  make clean           - Remove build artifacts"
	@echo ""
	@echo "OpenWrt targets:"
	@echo "  make openwrt-build   - Build OpenWrt packages"
	@echo "  make openwrt-clean   - Clean OpenWrt build artifacts"

# ── Delegating targets ──────────────────────────────────────

all: build-deb build-arch
build-deb: deb-amd64 deb-arm64 deb-armhf
build-arch: arch-x86_64 arch-aarch64 arch-armv7h
build-all: all

backend-build:
	$(MAKE) -C backend build

web-build:
	cd web && npm install && npm run build

docker-build:
	docker build -f deploy/docker/Dockerfile \
		--build-arg MIHOMO_VERSION=$(MIHOMO_VERSION) \
		-t mihombreng:latest .

# ── Single-arch build (for deb-*/arch-* targets) ────────────

build-amd64:
	@echo "[1/4] Building frontend..."
	@cd web && npm install && npm run build
	@echo "[2/4] Generating Swagger docs..."
	@cd backend && export PATH=$$HOME/go/bin:$$PATH && swag init -g cmd/server/main.go -o docs
	@echo "[3/4] Preparing static files..."
	@cd backend && rm -rf internal/ui/dist && cp -r ../web/dist internal/ui/dist && chmod -R 755 internal/ui/dist
	@echo "[4/4] Building Go binary (linux/amd64)..."
	@cd backend && mkdir -p bin && env GIN_MODE=release CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o bin/mihombreng-linux-amd64 ./cmd/server
	@mkdir -p $(CORE_DIR) && cp backend/bin/mihombreng-linux-amd64 $(CORE_DIR)/$(BIN_AMD64)
	@echo "Done: $(CORE_DIR)/$(BIN_AMD64)"

build-arm64:
	@echo "[1/4] Building frontend..."
	@cd web && npm install && npm run build
	@echo "[2/4] Generating Swagger docs..."
	@cd backend && export PATH=$$HOME/go/bin:$$PATH && swag init -g cmd/server/main.go -o docs
	@echo "[3/4] Preparing static files..."
	@cd backend && rm -rf internal/ui/dist && cp -r ../web/dist internal/ui/dist && chmod -R 755 internal/ui/dist
	@echo "[4/4] Building Go binary (linux/arm64)..."
	@cd backend && mkdir -p bin && env GIN_MODE=release CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o bin/mihombreng-linux-arm64 ./cmd/server
	@mkdir -p $(CORE_DIR) && cp backend/bin/mihombreng-linux-arm64 $(CORE_DIR)/$(BIN_ARM64)
	@echo "Done: $(CORE_DIR)/$(BIN_ARM64)"

build-armhf:
	@echo "[1/4] Building frontend..."
	@cd web && npm install && npm run build
	@echo "[2/4] Generating Swagger docs..."
	@cd backend && export PATH=$$HOME/go/bin:$$PATH && swag init -g cmd/server/main.go -o docs
	@echo "[3/4] Preparing static files..."
	@cd backend && rm -rf internal/ui/dist && cp -r ../web/dist internal/ui/dist && chmod -R 755 internal/ui/dist
	@echo "[4/4] Building Go binary (linux/arm/v7)..."
	@cd backend && mkdir -p bin && env GIN_MODE=release CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -ldflags="-s -w" -o bin/mihombreng-linux-armv7 ./cmd/server
	@mkdir -p $(CORE_DIR) && cp backend/bin/mihombreng-linux-armv7 $(CORE_DIR)/$(BIN_ARMHF)
	@echo "Done: $(CORE_DIR)/$(BIN_ARMHF)"

# ── Multi-arch build (CI) ───────────────────────────────────

build-core:
	@echo "Installing Swag..."
	(which swag >/dev/null 2>&1) || (go install github.com/swaggo/swag/cmd/swag@latest && export PATH=$$HOME/go/bin:$$PATH)
	@echo "Building binaries..."
	export PATH=$$HOME/go/bin:$$PATH && bash scripts/build.sh
	@echo "Copying binaries..."
	mkdir -p $(CORE_DIR)
	cp backend/bin/mihombreng-linux-amd64 $(CORE_DIR)/$(BIN_AMD64)
	cp backend/bin/mihombreng-linux-arm64 $(CORE_DIR)/$(BIN_ARM64)
	cp backend/bin/mihombreng-linux-armv7 $(CORE_DIR)/$(BIN_ARMHF)

clean:
	rm -rf $(BUILD_DIR) $(CORE_DIR)
	rm -rf backend/bin web/node_modules web/dist backend/internal/ui/dist

# ── OpenWrt Package ────────────────────────────────────────

openwrt-build:
	@echo "Building OpenWrt package..."
	@test -n "$(ARCH)" || (echo "Error: ARCH not set. Usage: make openwrt-build ARCH=aarch64"; exit 1)
	$(SCRIPT_DIR)/build-openwrt.sh \
		--arch=$(ARCH) \
		--build-dir=$(BUILD_DIR) \
		--mihomo-version=$(MIHOMO_VERSION) \
		--mihomo-arch=$(MIHOMO_ARCH)
	cd deploy/openwrt/mihombreng && $(MAKE) package/mihombreng/compile V=s

openwrt-clean:
	@echo "Cleaning OpenWrt build artifacts..."
	rm -rf $(BUILD_DIR)/openwrt
	cd deploy/openwrt/mihombreng && $(MAKE) clean

download-assets:
	mkdir -p $(BUILD_DIR)/assets
	@echo "Downloading GeoIP assets (pinned sha256)..."
	[ -f $(BUILD_DIR)/assets/country.mmdb ] || wget -q -O $(BUILD_DIR)/assets/country.mmdb $(URL_GEOIP_MMDB)
	$(call verify_sha256,$(BUILD_DIR)/assets/country.mmdb,$(SHA256_GEO_COUNTRY_MMDB))
	[ -f $(BUILD_DIR)/assets/geoip.dat ] || wget -q -O $(BUILD_DIR)/assets/geoip.dat $(URL_GEOIP_DAT)
	$(call verify_sha256,$(BUILD_DIR)/assets/geoip.dat,$(SHA256_GEO_GEOIP_DAT))
	[ -f $(BUILD_DIR)/assets/geosite.dat ] || wget -q -O $(BUILD_DIR)/assets/geosite.dat $(URL_GEOSITE)
	$(call verify_sha256,$(BUILD_DIR)/assets/geosite.dat,$(SHA256_GEO_GEOSITE_DAT))
	[ -f $(BUILD_DIR)/assets/geoip.metadb ] || wget -q -O $(BUILD_DIR)/assets/geoip.metadb $(URL_GEOIP_META)
	$(call verify_sha256,$(BUILD_DIR)/assets/geoip.metadb,$(SHA256_GEO_GEOIP_METADB))
	@echo "Downloading UI assets (pinned sha256)..."
	[ -f $(BUILD_DIR)/assets/zashboard.zip ] || curl -fsSL -o $(BUILD_DIR)/assets/zashboard.zip "$(URL_ZASHBOARD)"
	$(call verify_sha256,$(BUILD_DIR)/assets/zashboard.zip,$(SHA256_ZASHBOARD))
	rm -rf $(BUILD_DIR)/assets/ui/zashboard $(BUILD_DIR)/assets/temp_zashboard
	mkdir -p $(BUILD_DIR)/assets/ui/zashboard
	unzip -q -o $(BUILD_DIR)/assets/zashboard.zip -d $(BUILD_DIR)/assets/temp_zashboard
	mv $(BUILD_DIR)/assets/temp_zashboard/dist/* $(BUILD_DIR)/assets/ui/zashboard/
	rm -rf $(BUILD_DIR)/assets/temp_zashboard
	[ -f $(BUILD_DIR)/assets/metacubexd.tgz ] || curl -fsSL -o $(BUILD_DIR)/assets/metacubexd.tgz "$(URL_METACUBEXD)"
	$(call verify_sha256,$(BUILD_DIR)/assets/metacubexd.tgz,$(SHA256_METACUBEXD))
	rm -rf $(BUILD_DIR)/assets/ui/metacubexd
	mkdir -p $(BUILD_DIR)/assets/ui/metacubexd
	tar --no-same-owner -xzf $(BUILD_DIR)/assets/metacubexd.tgz -C $(BUILD_DIR)/assets/ui/metacubexd --strip-components=0
	[ -f $(BUILD_DIR)/assets/yacd.zip ] || curl -fsSL -o $(BUILD_DIR)/assets/yacd.zip "$(URL_YACD)"
	$(call verify_sha256,$(BUILD_DIR)/assets/yacd.zip,$(SHA256_YACD))
	rm -rf $(BUILD_DIR)/assets/ui/yacd $(BUILD_DIR)/assets/temp_yacd
	mkdir -p $(BUILD_DIR)/assets/ui/yacd
	unzip -q -o $(BUILD_DIR)/assets/yacd.zip -d $(BUILD_DIR)/assets/temp_yacd
	mv $(BUILD_DIR)/assets/temp_yacd/Yacd-meta-$(YACD_COMMIT)/* $(BUILD_DIR)/assets/ui/yacd/
	rm -rf $(BUILD_DIR)/assets/temp_yacd

# ── Debian Package ──────────────────────────────────────────

define build_deb
	@echo "Building deb for $(1)..."
	$(eval PKG_DIR := $(BUILD_DIR)/$(PKG_NAME)_$(PKG_VERSION)-$(PKG_RELEASE)_$(1))
	rm -rf $(PKG_DIR)
	mkdir -p $(PKG_DIR)/usr/share/mihombreng
	mkdir -p $(PKG_DIR)/usr/bin
	mkdir -p $(PKG_DIR)/etc/mihombreng
	mkdir -p $(PKG_DIR)/lib/systemd/system
	mkdir -p $(PKG_DIR)/DEBIAN

	# Mihombreng binary
	@if [ -f $(CORE_DIR)/$(2) ]; then \
		cp $(CORE_DIR)/$(2) $(PKG_DIR)/usr/share/mihombreng/mihombreng; \
		chmod +x $(PKG_DIR)/usr/share/mihombreng/mihombreng; \
	else \
		echo "Error: $(CORE_DIR)/$(2) not found!"; exit 1; \
	fi

	# Mihomo binary (pin sha256 argumen ke-4, verifikasi sebelum unpack)
	@mkdir -p $(BUILD_DIR)/assets
	@if [ ! -f $(BUILD_DIR)/assets/mihomo-$(1).gz ]; then \
		echo "Downloading Mihomo $(MIHOMO_VERSION) for $(1)..."; \
		wget -q -O $(BUILD_DIR)/assets/mihomo-$(1).gz $(MIHOMO_URL_BASE)/$(3)-$(MIHOMO_VERSION).gz; \
	fi
	@test -n "$(4)" || { echo "ERROR: pin sha256 Mihomo kosong untuk $(1)"; exit 1; }
	@echo "$(4)  $(BUILD_DIR)/assets/mihomo-$(1).gz" | sha256sum -c -
	@gunzip -cf $(BUILD_DIR)/assets/mihomo-$(1).gz > $(BUILD_DIR)/assets/mihomo-$(1).tmp
	@mv $(BUILD_DIR)/assets/mihomo-$(1).tmp $(BUILD_DIR)/assets/mihomo-$(1)
	@chmod +x $(BUILD_DIR)/assets/mihomo-$(1)
	cp $(BUILD_DIR)/assets/mihomo-$(1) $(PKG_DIR)/usr/bin/mihomo
	chmod +x $(PKG_DIR)/usr/bin/mihomo

	# Config files
	cp -r $(FILES_DIR)/* $(PKG_DIR)/etc/mihombreng/

	# GeoIP / Geosite assets
	cp $(BUILD_DIR)/assets/*.mmdb $(PKG_DIR)/etc/mihombreng/ || true
	cp $(BUILD_DIR)/assets/*.dat $(PKG_DIR)/etc/mihombreng/ || true
	cp $(BUILD_DIR)/assets/*.metadb $(PKG_DIR)/etc/mihombreng/ || true
	cp -r $(BUILD_DIR)/assets/ui $(PKG_DIR)/etc/mihombreng/

	# DEBIAN control
	echo "Package: $(PKG_NAME)" > $(PKG_DIR)/DEBIAN/control
	echo "Version: $(PKG_VERSION)-$(PKG_RELEASE)" >> $(PKG_DIR)/DEBIAN/control
	echo "Section: net" >> $(PKG_DIR)/DEBIAN/control
	echo "Priority: optional" >> $(PKG_DIR)/DEBIAN/control
	echo "Architecture: $(1)" >> $(PKG_DIR)/DEBIAN/control
	echo "Maintainer: $(PKG_MAINTAINER)" >> $(PKG_DIR)/DEBIAN/control
	echo "Depends: iproute2, ca-certificates, iptables, nftables" >> $(PKG_DIR)/DEBIAN/control
	echo "Description: $(PKG_DESC)" >> $(PKG_DIR)/DEBIAN/control
	echo "  Mihombreng core binary packaged for Debian/Ubuntu" >> $(PKG_DIR)/DEBIAN/control

	# Systemd service (from source file)
	cp $(SYSTEMD_DIR)/mihombreng.service $(PKG_DIR)/lib/systemd/system/mihombreng.service

	# postinst
	echo "#!/bin/sh" > $(PKG_DIR)/DEBIAN/postinst
	echo "set -e" >> $(PKG_DIR)/DEBIAN/postinst
	echo "if [ \"\$$1\" = \"configure\" ]; then" >> $(PKG_DIR)/DEBIAN/postinst
	echo "    systemctl daemon-reload" >> $(PKG_DIR)/DEBIAN/postinst
	echo "    systemctl enable mihombreng" >> $(PKG_DIR)/DEBIAN/postinst
	echo "    systemctl restart mihombreng || true" >> $(PKG_DIR)/DEBIAN/postinst
	echo "fi" >> $(PKG_DIR)/DEBIAN/postinst
	chmod 755 $(PKG_DIR)/DEBIAN/postinst

	# prerm
	echo "#!/bin/sh" > $(PKG_DIR)/DEBIAN/prerm
	echo "set -e" >> $(PKG_DIR)/DEBIAN/prerm
	echo "if [ \"\$$1\" = \"remove\" ]; then" >> $(PKG_DIR)/DEBIAN/prerm
	echo "    systemctl stop mihombreng || true" >> $(PKG_DIR)/DEBIAN/prerm
	echo "    systemctl disable mihombreng || true" >> $(PKG_DIR)/DEBIAN/prerm
	echo "fi" >> $(PKG_DIR)/DEBIAN/prerm
	chmod 755 $(PKG_DIR)/DEBIAN/prerm

	# conffiles
	echo "/etc/mihombreng/mihombreng.yaml" > $(PKG_DIR)/DEBIAN/conffiles
	echo "/etc/mihombreng/configs/config.yaml" >> $(PKG_DIR)/DEBIAN/conffiles
	echo "/etc/mihombreng/proxy_providers/id.yaml" >> $(PKG_DIR)/DEBIAN/conffiles
	echo "/etc/mihombreng/proxy_providers/sg.yaml" >> $(PKG_DIR)/DEBIAN/conffiles
	echo "/etc/mihombreng/rule_providers/general.yaml" >> $(PKG_DIR)/DEBIAN/conffiles

	dpkg-deb --build $(PKG_DIR)
	@echo "Package: $(PKG_DIR).deb"
endef

deb-amd64: build-amd64 download-assets
	$(call build_deb,$(PKG_ARCH_AMD64),$(BIN_AMD64),$(MIHOMO_ARCH_AMD64),$(SHA256_AMD64_V1))

deb-arm64: build-arm64 download-assets
	$(call build_deb,$(PKG_ARCH_ARM64),$(BIN_ARM64),$(MIHOMO_ARCH_ARM64),$(SHA256_ARM64))

deb-armhf: build-armhf download-assets
	$(call build_deb,$(PKG_ARCH_ARMHF),$(BIN_ARMHF),$(MIHOMO_ARCH_ARMHF),$(SHA256_ARMV7))

# ── Arch Linux Package ──────────────────────────────────────

define build_arch
	@echo "Building arch package for $(1)..."
	$(eval PKG_DIR := $(BUILD_DIR)/$(PKG_NAME)-$(PKG_VERSION)-$(PKG_RELEASE)-$(1))
	rm -rf $(PKG_DIR)
	mkdir -p $(PKG_DIR)/usr/share/mihombreng
	mkdir -p $(PKG_DIR)/usr/bin
	mkdir -p $(PKG_DIR)/etc/mihombreng
	mkdir -p $(PKG_DIR)/usr/lib/systemd/system

	# Mihombreng binary
	@if [ -f $(CORE_DIR)/$(2) ]; then \
		cp $(CORE_DIR)/$(2) $(PKG_DIR)/usr/share/mihombreng/mihombreng; \
		chmod +x $(PKG_DIR)/usr/share/mihombreng/mihombreng; \
	else \
		echo "Error: $(CORE_DIR)/$(2) not found!"; exit 1; \
	fi

	# Mihomo binary (pin sha256 argumen ke-4, verifikasi sebelum unpack)
	@mkdir -p $(BUILD_DIR)/assets
	@if [ ! -f $(BUILD_DIR)/assets/mihomo-$(1).gz ]; then \
		echo "Downloading Mihomo $(MIHOMO_VERSION) for $(1)..."; \
		wget -q -O $(BUILD_DIR)/assets/mihomo-$(1).gz $(MIHOMO_URL_BASE)/$(3)-$(MIHOMO_VERSION).gz; \
	fi
	@test -n "$(4)" || { echo "ERROR: pin sha256 Mihomo kosong untuk $(1)"; exit 1; }
	@echo "$(4)  $(BUILD_DIR)/assets/mihomo-$(1).gz" | sha256sum -c -
	@gunzip -cf $(BUILD_DIR)/assets/mihomo-$(1).gz > $(BUILD_DIR)/assets/mihomo-$(1).tmp
	@mv $(BUILD_DIR)/assets/mihomo-$(1).tmp $(BUILD_DIR)/assets/mihomo-$(1)
	@chmod +x $(BUILD_DIR)/assets/mihomo-$(1)
	cp $(BUILD_DIR)/assets/mihomo-$(1) $(PKG_DIR)/usr/bin/mihomo
	chmod +x $(PKG_DIR)/usr/bin/mihomo

	# Config files
	cp -r $(FILES_DIR)/* $(PKG_DIR)/etc/mihombreng/

	# GeoIP / Geosite assets
	cp $(BUILD_DIR)/assets/*.mmdb $(PKG_DIR)/etc/mihombreng/ || true
	cp $(BUILD_DIR)/assets/*.dat $(PKG_DIR)/etc/mihombreng/ || true
	cp $(BUILD_DIR)/assets/*.metadb $(PKG_DIR)/etc/mihombreng/ || true
	cp -r $(BUILD_DIR)/assets/ui $(PKG_DIR)/etc/mihombreng/

	# Systemd service (from source file)
	cp $(SYSTEMD_DIR)/mihombreng.service $(PKG_DIR)/usr/lib/systemd/system/mihombreng.service

	# .PKGINFO
	echo "pkgname = $(PKG_NAME)" > $(PKG_DIR)/.PKGINFO
	echo "pkgver = $(PKG_VERSION)-$(PKG_RELEASE)" >> $(PKG_DIR)/.PKGINFO
	echo "pkgdesc = $(PKG_DESC)" >> $(PKG_DIR)/.PKGINFO
	echo "url = https://github.com/latifangren/mihombreng" >> $(PKG_DIR)/.PKGINFO
	echo "builddate = $$(date +%s)" >> $(PKG_DIR)/.PKGINFO
	echo "packager = $(PKG_MAINTAINER)" >> $(PKG_DIR)/.PKGINFO
	echo "size = $$(du -sb $(PKG_DIR) | cut -f1)" >> $(PKG_DIR)/.PKGINFO
	echo "arch = $(1)" >> $(PKG_DIR)/.PKGINFO
	echo "depend = iproute2" >> $(PKG_DIR)/.PKGINFO
	echo "depend = ca-certificates" >> $(PKG_DIR)/.PKGINFO
	echo "depend = iptables" >> $(PKG_DIR)/.PKGINFO
	echo "depend = nftables" >> $(PKG_DIR)/.PKGINFO

	# .INSTALL
	echo "post_install() {" > $(PKG_DIR)/.INSTALL
	echo "    systemctl daemon-reload" >> $(PKG_DIR)/.INSTALL
	echo "    systemctl enable mihombreng" >> $(PKG_DIR)/.INSTALL
	echo "    systemctl start mihombreng || true" >> $(PKG_DIR)/.INSTALL
	echo "}" >> $(PKG_DIR)/.INSTALL
	echo "" >> $(PKG_DIR)/.INSTALL
	echo "post_upgrade() {" >> $(PKG_DIR)/.INSTALL
	echo "    systemctl daemon-reload" >> $(PKG_DIR)/.INSTALL
	echo "    systemctl restart mihombreng || true" >> $(PKG_DIR)/.INSTALL
	echo "}" >> $(PKG_DIR)/.INSTALL
	echo "" >> $(PKG_DIR)/.INSTALL
	echo "pre_remove() {" >> $(PKG_DIR)/.INSTALL
	echo "    systemctl stop mihombreng || true" >> $(PKG_DIR)/.INSTALL
	echo "    systemctl disable mihombreng || true" >> $(PKG_DIR)/.INSTALL
	echo "}" >> $(PKG_DIR)/.INSTALL

	# .MTREE
	cd $(PKG_DIR) && find . -type f -o -type l | LC_ALL=C sort | sed 's/^\.\///' > .MTREE

	# Build package
	cd $(PKG_DIR) && tar -cf - .PKGINFO .INSTALL .MTREE usr etc | zstd -19 -T0 -q -o ../$(PKG_NAME)-$(PKG_VERSION)-$(PKG_RELEASE)-$(1).pkg.tar.zst
	@echo "Package: $(BUILD_DIR)/$(PKG_NAME)-$(PKG_VERSION)-$(PKG_RELEASE)-$(1).pkg.tar.zst"
endef

arch-x86_64: build-amd64 download-assets
	$(call build_arch,$(PKG_ARCH_ARCH_X86_64),$(BIN_AMD64),$(MIHOMO_ARCH_AMD64),$(SHA256_AMD64_V1))

arch-aarch64: build-arm64 download-assets
	$(call build_arch,$(PKG_ARCH_ARCH_AARCH64),$(BIN_ARM64),$(MIHOMO_ARCH_ARM64),$(SHA256_ARM64))

arch-armv7h: build-armhf download-assets
	$(call build_arch,$(PKG_ARCH_ARCH_ARMV7H),$(BIN_ARMHF),$(MIHOMO_ARCH_ARMHF),$(SHA256_ARMV7))
