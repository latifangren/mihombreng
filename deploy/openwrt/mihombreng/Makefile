include $(TOPDIR)/rules.mk

PKG_NAME:=mihombreng
# Feed layout (CI) copies defaults/ next to this Makefile; repo layout has it at ../../../defaults.
PKG_VERSION:=$(shell grep -h -m 1 '^version:' ./mihombreng.yaml ../mihombreng/mihombreng.yaml ../../../defaults/mihombreng.yaml 2>/dev/null | head -n 1 | awk '{print $$2}' | tr -d '"')
PKG_RELEASE:=1

PKG_MAINTAINER:=latifangren
PKG_LICENSE:=MIT

PKG_BUILD_DEPENDS:=node/host golang/host

# Aset pihak ketiga dipin versi + sha256, diverifikasi SEBELUM unpack;
# mismatch = build gagal keras. Update hash: docs/openwrt/03-build-system.md.
# Geo dipin commit immutable branch 'release' meta-rules-dat (GEO_COMMIT)
# + sha256; rantai unduh/verifikasi fail-hard (&&).
MIHOMO_VERSION:=v1.19.35
GEO_COMMIT:=cb89c024b7c3158f33889bef9ca569b0ac2c0eeb
ZASHBOARD_VERSION:=v3.30.0
METACUBEXD_VERSION:=v1.280.2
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

include $(INCLUDE_DIR)/package.mk
include $(TOPDIR)/feeds/packages/lang/golang/golang-package.mk

GO_PKG:=github.com/latifangren/mihombreng

# Determine Mihomo arch suffix
MIHOMO_ARCH:=$(GO_ARCH)
ifeq ($(GO_ARCH),arm)
  MIHOMO_ARCH:=armv$(or $(GO_ARM),7)
else ifeq ($(findstring mips,$(GO_ARCH)),mips)
  MIHOMO_ARCH:=$(GO_ARCH)-$(or $(GO_MIPS),softfloat)
else ifeq ($(GO_ARCH),aarch64)
  MIHOMO_ARCH:=arm64
endif

# Pin sha256 core per suffix arsitektur; kosong = build gagal keras (bukan skip)
MIHOMO_SHA256:=
ifeq ($(MIHOMO_ARCH),amd64)
  MIHOMO_SHA256:=$(SHA256_AMD64)
else ifeq ($(MIHOMO_ARCH),arm64)
  MIHOMO_SHA256:=$(SHA256_ARM64)
else ifeq ($(MIHOMO_ARCH),armv5)
  MIHOMO_SHA256:=$(SHA256_ARMV5)
else ifeq ($(MIHOMO_ARCH),armv6)
  MIHOMO_SHA256:=$(SHA256_ARMV6)
else ifeq ($(MIHOMO_ARCH),armv7)
  MIHOMO_SHA256:=$(SHA256_ARMV7)
else ifeq ($(MIHOMO_ARCH),mips-softfloat)
  MIHOMO_SHA256:=$(SHA256_MIPS_SOFTFLOAT)
else ifeq ($(MIHOMO_ARCH),mipsle-softfloat)
  MIHOMO_SHA256:=$(SHA256_MIPSLE_SOFTFLOAT)
else ifeq ($(MIHOMO_ARCH),386)
  MIHOMO_SHA256:=$(SHA256_386)
endif

# Root source repo: default layout gh-action-sdk (/feed). SDK lokal override:
#   make package/mihombreng/compile MIHOMOMBRENG_SRC_DIR=/path/ke/repo
MIHOMOMBRENG_SRC_DIR?=/feed

define Package/mihombreng
  SECTION:=net
  CATEGORY:=Network
  TITLE:=Mihombreng Core + Mihomo
  URL:=https://github.com/latifangren/mihombreng
  DEPENDS:=+ca-bundle +ip-full +kmod-tun +kmod-nft-core +kmod-nft-nat +kmod-nft-tproxy +kmod-nft-socket
endef

define Package/mihombreng/description
  Mihombreng + Mihomo Core Binary
endef

define Build/Prepare
	mkdir -p $(PKG_BUILD_DIR)
	cp -a $(MIHOMOMBRENG_SRC_DIR)/web $(PKG_BUILD_DIR)/web
	cp -a $(MIHOMOMBRENG_SRC_DIR)/backend $(PKG_BUILD_DIR)/backend
	mkdir -p $(PKG_BUILD_DIR)/files
	cp -a $(MIHOMOMBRENG_SRC_DIR)/defaults/* $(PKG_BUILD_DIR)/files/
endef

define Build/Compile
	@if [ -f $(PKG_BUILD_DIR)/web/dist/index.html ]; then \
		echo "Using prebuilt frontend (web/dist)"; \
	else \
		echo "Building frontend..."; \
		cd $(PKG_BUILD_DIR)/web && npm ci && npm run build; \
	fi


	@echo "Preparing static files..."
	rm -rf $(PKG_BUILD_DIR)/backend/internal/ui/dist
	cp -r $(PKG_BUILD_DIR)/web/dist $(PKG_BUILD_DIR)/backend/internal/ui/dist
	chmod -R 755 $(PKG_BUILD_DIR)/backend/internal/ui/dist

	@echo "Using pre-generated Swagger docs..."

	@echo "Compiling mihombreng Go binary..."
	cd $(PKG_BUILD_DIR)/backend && \
		$(GO_BIN_PATH) \
		GOOS=linux \
		GOARCH=$(GO_ARCH) \
		$(if $(findstring arm,$(GO_ARCH)),GOARM=$(or $(GO_ARM),7)) \
		$(if $(findstring mips,$(GO_ARCH)),GOMIPS=$(or $(GO_MIPS),softfloat)) \
		CGO_ENABLED=0 \
		go build -v -trimpath -ldflags="-s -w" -o $(PKG_BUILD_DIR)/mihombreng ./cmd/server

	@if [ "$(SMOKE_BUILD)" = "1" ]; then \
		echo "Smoke build: using placeholder Mihomo, GeoIP, and dashboard assets..."; \
		printf '#!/bin/sh\necho smoke-build-placeholder\n' > $(PKG_BUILD_DIR)/mihomo; \
		chmod +x $(PKG_BUILD_DIR)/mihomo; \
		: > $(PKG_BUILD_DIR)/country.mmdb; \
		: > $(PKG_BUILD_DIR)/geoip.dat; \
		: > $(PKG_BUILD_DIR)/geosite.dat; \
		: > $(PKG_BUILD_DIR)/geoip.metadb; \
		mkdir -p $(PKG_BUILD_DIR)/ui/zashboard $(PKG_BUILD_DIR)/ui/metacubexd; \
		printf '<!doctype html><title>smoke-build-placeholder</title>' > $(PKG_BUILD_DIR)/ui/zashboard/index.html; \
		printf '<!doctype html><title>smoke-build-placeholder</title>' > $(PKG_BUILD_DIR)/ui/metacubexd/index.html; \
	else \
		echo "Downloading Mihomo $(MIHOMO_VERSION) ($(MIHOMO_ARCH))..." && \
		test -n "$(MIHOMO_SHA256)" || { echo "ERROR: tidak ada pin sha256 Mihomo untuk arsitektur '$(MIHOMO_ARCH)'; tambahkan pin dulu (docs/openwrt/03-build-system.md)"; exit 1; } && \
		wget -q -O $(PKG_BUILD_DIR)/mihomo.gz "https://github.com/MetaCubeX/mihomo/releases/download/$(MIHOMO_VERSION)/mihomo-linux-$(MIHOMO_ARCH)-$(MIHOMO_VERSION).gz" && \
		echo "$(MIHOMO_SHA256)  $(PKG_BUILD_DIR)/mihomo.gz" | sha256sum -c - && \
		gunzip -f $(PKG_BUILD_DIR)/mihomo.gz && \
		chmod +x $(PKG_BUILD_DIR)/mihomo && \
		echo "Downloading GeoIP assets (pinned sha256)..." && \
		wget -q -O $(PKG_BUILD_DIR)/country.mmdb https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$(GEO_COMMIT)/country.mmdb && \
		echo "$(SHA256_GEO_COUNTRY_MMDB)  $(PKG_BUILD_DIR)/country.mmdb" | sha256sum -c - && \
		wget -q -O $(PKG_BUILD_DIR)/geoip.dat https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$(GEO_COMMIT)/geoip.dat && \
		echo "$(SHA256_GEO_GEOIP_DAT)  $(PKG_BUILD_DIR)/geoip.dat" | sha256sum -c - && \
		wget -q -O $(PKG_BUILD_DIR)/geosite.dat https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$(GEO_COMMIT)/geosite.dat && \
		echo "$(SHA256_GEO_GEOSITE_DAT)  $(PKG_BUILD_DIR)/geosite.dat" | sha256sum -c - && \
		wget -q -O $(PKG_BUILD_DIR)/geoip.metadb https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/$(GEO_COMMIT)/geoip.metadb && \
		echo "$(SHA256_GEO_GEOIP_METADB)  $(PKG_BUILD_DIR)/geoip.metadb" | sha256sum -c - && \
		echo "Downloading Zashboard $(ZASHBOARD_VERSION)..." && \
		curl -fsSL -o $(PKG_BUILD_DIR)/zashboard.zip "https://github.com/Zephyruso/zashboard/releases/download/$(ZASHBOARD_VERSION)/dist.zip" && \
		echo "$(SHA256_ZASHBOARD)  $(PKG_BUILD_DIR)/zashboard.zip" | sha256sum -c - && \
		mkdir -p $(PKG_BUILD_DIR)/ui/zashboard && \
		unzip -q -o $(PKG_BUILD_DIR)/zashboard.zip -d $(PKG_BUILD_DIR)/temp_zashboard && \
		mv $(PKG_BUILD_DIR)/temp_zashboard/dist/* $(PKG_BUILD_DIR)/ui/zashboard/ && \
		rm -rf $(PKG_BUILD_DIR)/temp_zashboard $(PKG_BUILD_DIR)/zashboard.zip && \
		echo "Downloading MetaCubeXD $(METACUBEXD_VERSION)..." && \
		curl -fsSL -o $(PKG_BUILD_DIR)/metacubexd.tgz "https://github.com/MetaCubeX/metacubexd/releases/download/$(METACUBEXD_VERSION)/compressed-dist.tgz" && \
		echo "$(SHA256_METACUBEXD)  $(PKG_BUILD_DIR)/metacubexd.tgz" | sha256sum -c - && \
		mkdir -p $(PKG_BUILD_DIR)/ui/metacubexd && \
		tar --no-same-owner -xzf $(PKG_BUILD_DIR)/metacubexd.tgz -C $(PKG_BUILD_DIR)/ui/metacubexd && \
		rm $(PKG_BUILD_DIR)/metacubexd.tgz; \
	fi

endef

define Package/mihombreng/install
	$(INSTALL_DIR) $(1)/usr/bin
	$(INSTALL_DIR) $(1)/usr/share/mihombreng
	$(INSTALL_DIR) $(1)/etc/mihombreng/configs
	$(INSTALL_DIR) $(1)/etc/mihombreng/proxy_providers
	$(INSTALL_DIR) $(1)/etc/mihombreng/rule_providers
	$(INSTALL_DIR) $(1)/etc/mihombreng/ui

	$(INSTALL_BIN) $(PKG_BUILD_DIR)/mihombreng $(1)/usr/share/mihombreng/mihombreng
	$(INSTALL_BIN) $(PKG_BUILD_DIR)/mihomo $(1)/usr/bin/mihomo

	$(INSTALL_DATA) $(PKG_BUILD_DIR)/files/mihombreng.yaml $(1)/etc/mihombreng/
	$(INSTALL_DATA) $(PKG_BUILD_DIR)/country.mmdb $(1)/etc/mihombreng/
	$(INSTALL_DATA) $(PKG_BUILD_DIR)/geoip.dat $(1)/etc/mihombreng/
	$(INSTALL_DATA) $(PKG_BUILD_DIR)/geosite.dat $(1)/etc/mihombreng/
	$(INSTALL_DATA) $(PKG_BUILD_DIR)/geoip.metadb $(1)/etc/mihombreng/

	$(INSTALL_DATA) $(PKG_BUILD_DIR)/files/configs/* $(1)/etc/mihombreng/configs/
	$(INSTALL_DATA) $(PKG_BUILD_DIR)/files/proxy_providers/* $(1)/etc/mihombreng/proxy_providers/
	$(INSTALL_DATA) $(PKG_BUILD_DIR)/files/rule_providers/* $(1)/etc/mihombreng/rule_providers/

	$(CP) -r $(PKG_BUILD_DIR)/ui/* $(1)/etc/mihombreng/ui/
endef

define Package/mihombreng/conffiles
/etc/mihombreng/mihombreng.yaml
/etc/mihombreng/configs/config.yaml
/etc/mihombreng/proxy_providers/id.yaml
/etc/mihombreng/proxy_providers/sg.yaml
/etc/mihombreng/rule_providers/general.yaml
endef

$(eval $(call BuildPackage,mihombreng))
