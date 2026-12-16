package routing

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"mihombreng/pkg/config"
	"mihombreng/pkg/logger"

	"github.com/sagernet/nftables"
	"github.com/vishvananda/netlink"
)

// Bridge sysctl handling (tproxy mode only).
//
// bridge-nf-call-iptables/ip6tables are GLOBAL kernel switches: setting
// them to 0 changes bridged-traffic firewalling for the whole box, not
// just mihombreng. They are only touched in tproxy mode (loop
// protection), and the original values are persisted to a state file
// BEFORE changing them, so a controller crash/restart can still restore
// them (the old code kept originals only in memory; a crash left the
// global switch at 0 forever, and a re-apply would then record "0" as
// the "original"). If the state file already exists, its values are the
// originals and are never overwritten with the already-modified values.
var (
	bridgeMu                sync.Mutex
	bridgeIptablesOriginal  string
	bridgeIp6tablesOriginal string
	bridgeTuningsApplied    bool
)

// bridgeStatePath is a var so tests can point it at a temp file.
var bridgeStatePath = "/run/mihombreng-bridge-sysctl.state"

const (
	bridgeIptablesPath  = "/proc/sys/net/bridge/bridge-nf-call-iptables"
	bridgeIp6tablesPath = "/proc/sys/net/bridge/bridge-nf-call-ip6tables"
)

func readBridgeState() (iptables, ip6tables string, ok bool) {
	data, err := os.ReadFile(bridgeStatePath)
	if err != nil {
		return "", "", false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if v, found := strings.CutPrefix(line, "iptables="); found {
			iptables = strings.TrimSpace(v)
		}
		if v, found := strings.CutPrefix(line, "ip6tables="); found {
			ip6tables = strings.TrimSpace(v)
		}
	}
	return iptables, ip6tables, iptables != "" || ip6tables != ""
}

func writeBridgeState(iptables, ip6tables string) error {
	if err := os.MkdirAll(filepath.Dir(bridgeStatePath), 0755); err != nil {
		return err
	}
	content := fmt.Sprintf("iptables=%s\nip6tables=%s\n", iptables, ip6tables)
	return os.WriteFile(bridgeStatePath, []byte(content), 0600)
}

func applyBridgeSysctl() {
	bridgeMu.Lock()
	defer bridgeMu.Unlock()
	if bridgeTuningsApplied {
		return
	}
	orig4, orig6, haveState := readBridgeState()
	if !haveState {
		if data, err := os.ReadFile(bridgeIptablesPath); err == nil {
			orig4 = strings.TrimSpace(string(data))
		}
		if data, err := os.ReadFile(bridgeIp6tablesPath); err == nil {
			orig6 = strings.TrimSpace(string(data))
		}
		if orig4 == "" && orig6 == "" {
			return // bridge sysctls absent (no br_netfilter); nothing to do
		}
		if err := writeBridgeState(orig4, orig6); err != nil {
			logger.Errorf("Bridge sysctl: cannot persist originals to %s, not modifying globals: %v", bridgeStatePath, err)
			return
		}
	}
	bridgeIptablesOriginal, bridgeIp6tablesOriginal = orig4, orig6
	for _, item := range []struct{ path, orig string }{
		{bridgeIptablesPath, orig4},
		{bridgeIp6tablesPath, orig6},
	} {
		if item.orig == "" {
			continue
		}
		if err := os.WriteFile(item.path, []byte("0"), 0644); err != nil {
			logger.Errorf("Failed to write %s: %v", item.path, err)
		} else {
			bridgeTuningsApplied = true
			logger.Debugf("Disabled %s (original %s saved in %s)", item.path, item.orig, bridgeStatePath)
		}
	}
}

func restoreBridgeSysctl() {
	bridgeMu.Lock()
	defer bridgeMu.Unlock()
	orig4, orig6 := bridgeIptablesOriginal, bridgeIp6tablesOriginal
	if orig4 == "" && orig6 == "" {
		// Controller restarted after a crash: recover originals from disk.
		var ok bool
		orig4, orig6, ok = readBridgeState()
		if !ok {
			return
		}
	}
	restored := true
	for _, item := range []struct{ path, orig string }{
		{bridgeIptablesPath, orig4},
		{bridgeIp6tablesPath, orig6},
	} {
		if item.orig == "" {
			continue
		}
		if err := os.WriteFile(item.path, []byte(item.orig), 0644); err != nil {
			logger.Errorf("Failed to restore %s: %v", item.path, err)
			restored = false
		} else {
			logger.Debugf("Restored %s to %s", item.path, item.orig)
		}
	}
	if restored {
		_ = os.Remove(bridgeStatePath)
		bridgeIptablesOriginal, bridgeIp6tablesOriginal = "", ""
		bridgeTuningsApplied = false
	}
}

// NftablesService serializes all routing operations with mu: the
// sub-services keep per-setup state (conn, routingConfig), so concurrent
// SetupRouting/CleanupAllRouting/health reads must not interleave. The
// mihomo lifecycle lock already serializes the main callers; this is the
// second line of defence for direct callers.
type NftablesService struct {
	mu              sync.Mutex
	stateMu         sync.Mutex
	installed       InstalledState
	tunService      *TUNService
	tproxyService   *TProxyService
	redirectService *RedirectService
}

func NewNftablesService() *NftablesService {
	return &NftablesService{
		tunService:      NewTUNService(),
		tproxyService:   NewTProxyService(),
		redirectService: NewRedirectService(),
	}
}

// deleteOwnTable deletes one of our own inet tables if present and
// flushes; a missing table is not an error, a failed flush is.
func deleteOwnTable(conn *nftables.Conn, name string) error {
	tables, err := conn.ListTables()
	if err != nil {
		return fmt.Errorf("list nft tables: %w", err)
	}
	for _, table := range tables {
		if table.Name == name && table.Family == nftables.TableFamilyINet {
			conn.DelTable(table)
			if err := conn.Flush(); err != nil {
				return fmt.Errorf("flush delete of table %s: %w", name, err)
			}
			return nil
		}
	}
	return nil
}

func ownTableExists(name string) (bool, error) {
	conn, err := nftables.New()
	if err != nil {
		return false, err
	}
	tables, err := conn.ListTables()
	if err != nil {
		return false, err
	}
	for _, table := range tables {
		if table.Name == name && table.Family == nftables.TableFamilyINet {
			return true, nil
		}
	}
	return false, nil
}

func (n *NftablesService) SetupRouting(routingConfig config.RoutingConfig) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	// Defense in depth: a hand-edited mixed/legacy config must never
	// install two routing managers at once.
	if normalized, changed := routingConfig.Normalized(); changed {
		logger.Warnf("SetupRouting: legacy routing tcp=%q udp=%q normalized to single mode %q", routingConfig.TCP, routingConfig.UDP, normalized.TCP)
		routingConfig = normalized
	}
	logger.Debug("Starting SetupRouting")
	logger.Debugf("Routing config - TCP: %s, UDP: %s", routingConfig.TCP, routingConfig.UDP)

	// Transaction step: teardown of previous state. A cleanup error
	// aborts the transaction (design §5) — continuing would leave old
	// mode state alive next to the new mode.
	logger.Debug("Step 1: Cleanup existing rules")
	var cleanupErrs []error
	for name, cleanup := range map[string]func(*nftables.Conn) error{
		"tun":      n.tunService.Cleanup,
		"tproxy":   n.tproxyService.Cleanup,
		"redirect": n.redirectService.Cleanup,
	} {
		if err := cleanup(nil); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("%s cleanup before setup: %w", name, err))
		}
	}
	if len(cleanupErrs) > 0 {
		return fmt.Errorf("SetupRouting aborted, previous routing state not clean: %w", errors.Join(cleanupErrs...))
	}

	if routingConfig.AGHFront {
		// AGH in front means dnsmasq moved off :53; clients must still
		// be told a DNS server via DHCP option 6.
		if err := ensureDHCPOption6(); err != nil {
			return fmt.Errorf("SetupRouting: AGH-front DHCP option 6: %w", err)
		}
	}

	if routingConfig.TCP != config.RoutingModeTUN && routingConfig.UDP != config.RoutingModeTUN {
		// Leaving TUN mode: unregister the TUN device from the lan zone.
		dev := routingConfig.TunDevice
		if dev == "" {
			dev = "Meta"
		}
		if err := removeTunZone(dev); err != nil {
			return fmt.Errorf("SetupRouting: remove TUN device from fw4 lan zone: %w", err)
		}
	}

	if routingConfig.TCP == config.RoutingModeTProxy || routingConfig.UDP == config.RoutingModeTProxy {
		logger.Debug("Step 2: Apply bridge sysctl loop protection")
		applyBridgeSysctl()

		logger.Debug("Step 3: Setting up TPROXY")

		conn, err := nftables.New()
		if err != nil {
			return fmt.Errorf("failed to create nftables connection: %w", err)
		}

		if err := n.tproxyService.Setup(conn, routingConfig); err != nil {
			logger.Errorf("TPROXY setup failed: %v", err)
			return fmt.Errorf("failed to setup TPROXY: %w", err)
		}

		logger.Debug("Step 4: Flushing TPROXY nftables")
		if err := conn.Flush(); err != nil {
			logger.Errorf("Failed to flush TPROXY nftables: %v", err)
			return fmt.Errorf("failed to flush nftables: %w", err)
		}

		logger.Debug("Step 5: Setting up policy routing")
		if err := n.tproxyService.addPolicyRouting(); err != nil {
			return fmt.Errorf("failed to setup TPROXY policy routing: %w", err)
		}

		logger.Info("TPROXY routing setup completed")
	}

	if routingConfig.TCP == config.RoutingModeTUN || routingConfig.UDP == config.RoutingModeTUN {
		logger.Debug("Setting up TUN")

		conn, err := nftables.New()
		if err != nil {
			return fmt.Errorf("failed to create nftables connection: %w", err)
		}

		if err := n.tunService.Setup(conn, routingConfig); err != nil {
			logger.Errorf("TUN setup failed: %v", err)
			return fmt.Errorf("failed to setup TUN: %w", err)
		}

		if err := conn.Flush(); err != nil {
			logger.Errorf("Failed to flush TUN nftables: %v", err)
			return fmt.Errorf("failed to flush nftables: %w", err)
		}

		logger.Info("TUN routing setup completed")
	}

	// Transaction step: final invariant is mandatory. Setup that only
	// half-installed must be reported as failure so the caller rolls
	// back, not discovered later by clients losing internet. Brief
	// retry: Mihomo auto-route may lag the TUN device by a moment.
	if err := n.verifyInvariantWithRetry(routingConfig); err != nil {
		n.recordInstalled(routingConfig, false, err.Error())
		return err
	}
	n.recordInstalled(routingConfig, true, "")
	logger.Debug("SetupRouting completed successfully")
	return nil
}

// verifyInvariantWithRetry runs RoutingInvariant with a short grace
// period. An uncheckable invariant does not fail setup (health will
// report "cannot verify" distinctly), a violated one does.
func (n *NftablesService) verifyInvariantWithRetry(cfg config.RoutingConfig) error {
	deadline := time.Now().Add(invariantGrace)
	for {
		ok, detail, checkable := n.routingInvariantLocked(cfg)
		if ok {
			return nil
		}
		if !checkable {
			logger.Warnf("SetupRouting: invariant not checkable: %s", detail)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("routing invariant violated after setup: %s", detail)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// invariantGrace is a var so tests can shrink it.
var invariantGrace = 5 * time.Second

// CleanupAllRouting removes only state mihombreng owns: its tproxy and
// redirect tables, exact legacy TUN state, and the bridge sysctls it
// changed. It must not be called unconditionally at controller startup
// while a core is alive (main no longer does that; RestoreState decides).
func (n *NftablesService) CleanupAllRouting() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	restoreBridgeSysctl()
	var errs []error
	// Unregister the TUN device from the OpenWrt lan fw4 zone so a
	// stopped/disabled mihombreng leaves no firewall state behind.
	n.tunService.mu.Lock()
	tunDev := n.tunService.tunDevice
	n.tunService.mu.Unlock()
	if err := removeTunZone(tunDev); err != nil {
		errs = append(errs, fmt.Errorf("fw4 lan zone cleanup: %w", err))
	}
	for name, cleanup := range map[string]func(*nftables.Conn) error{
		"tun":      n.tunService.Cleanup,
		"tproxy":   n.tproxyService.Cleanup,
		"redirect": n.redirectService.Cleanup,
	} {
		if err := cleanup(nil); err != nil {
			errs = append(errs, fmt.Errorf("%s cleanup: %w", name, err))
		}
	}
	if len(errs) == 0 {
		n.clearInstalled()
	}
	return errors.Join(errs...)
}

func (n *NftablesService) IsTUNRoutingActive() bool {
	return n.tunService.IsActive()
}

// RoutingInvariant implements domain.NftablesService.
func (n *NftablesService) RoutingInvariant(routingConfig config.RoutingConfig) (bool, string, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.routingInvariantLocked(routingConfig)
}

func (n *NftablesService) routingInvariantLocked(routingConfig config.RoutingConfig) (bool, string, bool) {
	routingConfig, _ = routingConfig.Normalized()
	mode, _ := config.NormalizeRouting(routingConfig)
	switch mode {
	case config.RoutingModeTUN:
		dev := routingConfig.TunDevice
		if dev == "" {
			dev = "Meta"
		}
		if _, err := linkByName(dev); err != nil {
			return false, fmt.Sprintf("tun-interface-missing: %s", dev), true
		}
		if ok, detail, checkable := tunAutoRouteInvariant(dev); !ok {
			return ok, detail, checkable
		}
		// Interface existing is not enough on OpenWrt: fw4 must accept
		// LAN forwarding into it (2026-12-16 incident).
		if ok, detail, checkable := tunZoneInvariant(dev); !ok {
			return ok, detail, checkable
		}
	case config.RoutingModeTProxy:
		if ok, detail, checkable := n.tproxyInvariant(routingConfig); !ok {
			return ok, detail, checkable
		}
	case config.RoutingModeDisable:
		if ok, detail, checkable := n.disableInvariant(routingConfig); !ok {
			return ok, detail, checkable
		}
	}
	if routingConfig.AGHFront {
		if ok, detail, checkable := dhcpOption6Invariant(); !ok {
			return ok, detail, checkable
		}
		// NOTE: the AGH answering probe is deliberately NOT part of
		// this invariant. AGH's upstream is Mihomo's DNS port, which
		// only exists after the core starts, and the core only starts
		// after SetupRouting's final invariant passes — gating setup
		// on AGH answering deadlocks (live 2026-12-16: probe timeout,
		// rollback removed the TUN zone, core never started). AGH
		// health is reported post-start via AGHAnswering/GetHealthDetails.
	}
	return true, "", true
}

func (n *NftablesService) ValidateRouting(routingConfig config.RoutingConfig) (bool, []string) {
	var issues []string
	valid := true

	// Check 0a: single routing mode (mixed tcp/udp and redirect rejected)
	if modeIssues := config.ValidateRoutingModes(routingConfig); len(modeIssues) > 0 {
		valid = false
		issues = append(issues, modeIssues...)
	}

	// Check 0: Config bypass lists validation
	if configBypassIssues := validateBypassConfig(routingConfig); len(configBypassIssues) > 0 {
		valid = false
		issues = append(issues, configBypassIssues...)
	}

	// Check 1: Check for general privileges/nftables accessibility
	conn, err := nftables.New()
	if err != nil {
		valid = false
		issues = append(issues, fmt.Sprintf("nftables is not accessible (requires root/CAP_NET_ADMIN): %v", err))
	} else {
		// Just verify the connection
		_ = conn
	}

	// TUN mode: policy routing belongs to Mihomo auto-route (table 2022);
	// mihombreng installs no mark/table of its own, so there is no table
	// conflict to validate here.

	// Check 3: Check for routing table or interface checks if TProxy is requested
	if routingConfig.TCP == config.RoutingModeTProxy || routingConfig.UDP == config.RoutingModeTProxy {
		// Check table 80 routes
		routes, err := netlink.RouteList(nil, syscall.AF_INET)
		if err == nil {
			for _, r := range routes {
				if r.Table == 80 {
					issues = append(issues, "routing table 80 (TProxy routing table) has existing OS routes, which may cause conflicts")
					break
				}
			}
		}

		// OpenWrt kernel modules for TProxy.
		if isOpenWrt() {
			for _, mod := range []string{"nft_tproxy", "nft_socket"} {
				if _, err := os.Stat("/sys/module/" + mod); err != nil {
					issues = append(issues, fmt.Sprintf("kernel module %s not loaded (install kmod-%s)", mod, strings.ReplaceAll(mod, "_", "-")))
				}
			}
		}
		// Mark/table conflict: a foreign rule mark 0x80 to another table.
		if rules, err := ruleList(syscall.AF_INET); err == nil {
			for _, r := range rules {
				if r.Mark == 0x80 && r.Table != 80 {
					valid = false
					issues = append(issues, fmt.Sprintf("ip rule mark 0x80 already used for table %d (TProxy needs table 80)", r.Table))
				}
			}
		}

		// Check if 'lo' interface exists
		_, err = netlink.LinkByName("lo")
		if err != nil {
			valid = false
			issues = append(issues, "loopback interface 'lo' not found, which is required for TProxy redirection")
		}
	}

	return valid, issues
}

func (n *NftablesService) GetHealthDetails(routingConfig config.RoutingConfig) map[string]interface{} {
	routingConfig, _ = routingConfig.Normalized()
	statusMap := make(map[string]interface{})

	if routingConfig.TCP == config.RoutingModeTUN || routingConfig.UDP == config.RoutingModeTUN {
		tunDev := routingConfig.TunDevice
		if tunDev == "" {
			tunDev = "Meta"
		}
		statusMap["mode"] = "tun"

		link, err := netlink.LinkByName(tunDev)
		linkUp := false
		trafficNonZero := false
		if err == nil && link != nil {
			attrs := link.Attrs()
			if attrs.Flags&net.FlagUp != 0 {
				linkUp = true
			}
			if attrs.Statistics != nil {
				stats := attrs.Statistics
				if stats.RxBytes > 0 || stats.TxBytes > 0 || stats.RxPackets > 0 || stats.TxPackets > 0 {
					trafficNonZero = true
				}
			}
		}
		statusMap["interface"] = linkUp && err == nil
		statusMap["up"] = linkUp
		statusMap["traffic"] = trafficNonZero

		// routing: Mihomo auto-route default route (table 2022) exists
		routeExists := false
		for _, tableID := range []int{2022} {
			cmd := exec.Command("ip", "route", "show", "table", strconv.Itoa(tableID))
			out, err := cmd.Output()
			if err == nil && strings.Contains(string(out), "default") && strings.Contains(string(out), "dev "+tunDev) {
				routeExists = true
				break
			}
		}
		statusMap["routing"] = routeExists

		// policy: Mihomo auto-route ip rule (lookup table 2022) exists
		ruleExists := false
		rules, err := netlink.RuleList(syscall.AF_INET)
		if err == nil {
			for _, r := range rules {
				if r.Table == 2022 {
					ruleExists = true
					break
				}
			}
		}
		statusMap["policy"] = ruleExists

		// nftables: legacy mihombreng_tun table is gone (TUN routing is
		// Mihomo auto-route now; a leftover table would mean stale state)
		nftTableExists := true
		conn, err := nftables.New()
		if err == nil {
			tables, err := conn.ListTables()
			if err == nil {
				for _, t := range tables {
					if t != nil && t.Name == "mihombreng_tun" {
						nftTableExists = false
						break
					}
				}
			}
		}
		statusMap["nftables"] = nftTableExists

		// gateway: gateway route valid
		gwValid := false
		for _, tableID := range []int{2022} {
			cmd := exec.Command("ip", "route", "show", "table", strconv.Itoa(tableID))
			out, err := cmd.Output()
			// If it's a TUN routing check, we don't strictly require the "via" keyword.
			// Check if it has "default" and "dev <tunDev>".
			if err == nil && strings.Contains(string(out), "default") && strings.Contains(string(out), "dev "+tunDev) {
				gwValid = true
				break
			}
		}
		statusMap["gateway"] = gwValid

		zoneOK, _, _ := tunZoneInvariant(tunDev)
		statusMap["fw4_zone"] = zoneOK

		// No bypass_applied key in TUN: bypass lists do not apply
		// (auto-route owns routing), and a false boolean renders as a
		// red health chip for a component that is not applicable.
	} else if routingConfig.TCP == config.RoutingModeTProxy || routingConfig.UDP == config.RoutingModeTProxy {
		statusMap["mode"] = "tproxy"

		loLink, err := netlink.LinkByName("lo")
		statusMap["loopback"] = err == nil && loLink != nil

		// policy: ip rule mark 0x80 lookup 80 exists
		ruleExists := false
		rules, err := netlink.RuleList(syscall.AF_INET)
		if err == nil {
			for _, r := range rules {
				if r.Mark == 0x80 && r.Table == 80 {
					ruleExists = true
					break
				}
			}
		}
		statusMap["policy"] = ruleExists

		// nftables: table mihombreng_tproxy exists, bypass_sets: RFC sets loaded
		nftTableExists := false
		rfcSetsLoaded := false
		conn, err := nftables.New()
		if err == nil {
			tables, err := conn.ListTables()
			if err == nil {
				for _, t := range tables {
					if t != nil && t.Name == "mihombreng_tproxy" {
						nftTableExists = true
						sets, err := conn.GetSets(t)
						if err == nil && len(sets) > 0 {
							rfcSetsLoaded = true
						}
						break
					}
				}
			}
		}
		statusMap["nftables"] = nftTableExists
		statusMap["bypass_sets"] = rfcSetsLoaded

		port := routingConfig.TProxyPort
		if port == 0 {
			port = 7894
		}
		statusMap["port"] = portListening(port)
	}

	mode, _ := config.NormalizeRouting(routingConfig)
	if _, present := statusMap["mode"]; !present {
		statusMap["mode"] = string(mode)
	}
	statusMap["desired_mode"] = string(mode)
	statusMap["desired_agh_front"] = routingConfig.AGHFront
	statusMap["installed"] = n.InstalledRoutingState()
	if ok, detail, checkable := n.RoutingInvariant(routingConfig); true {
		statusMap["invariant_ok"] = ok
		statusMap["invariant_detail"] = detail
		statusMap["invariant_checkable"] = checkable
	}
	if routingConfig.AGHFront {
		// Post-start health only: a dead AGH turns health red but must
		// never block core start (see routingInvariantLocked).
		aghOK, aghDetail := n.AGHAnswering()
		statusMap["agh_answering"] = aghOK
		statusMap["agh_detail"] = aghDetail
	}
	return statusMap
}
