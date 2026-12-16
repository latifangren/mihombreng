package routing

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"

	"mihombreng/pkg/logger"
)

// OpenWrt fw4 zone + DHCP integration.
//
// Live incident 2026-12-16: Mihomo auto-route routed LAN traffic into
// the TUN device (Meta), but fw4's forward policy is drop and the lan
// zone only contained br-lan, so LAN->Meta was rejected and Wi-Fi
// clients had no internet while every health check stayed green. The
// persistent fix is registering the TUN device in the lan zone via UCI
// (survives fw4 reload and reboot), which mihombreng now does itself
// in TUN mode instead of leaving it as an undocumented manual step.
//
// Second incident, same day: with AdGuard Home in front (AGH :53 ->
// Mihomo DNS), dnsmasq moves to :54 and then stops advertising itself
// as DNS server in DHCP leases, so clients got no resolver at all.
// ensureDHCPOption6 makes the advertisement explicit in that setup.
//
// Everything here is a no-op off OpenWrt (no /etc/openwrt_release or no
// uci/fw4 in PATH), so generic Linux installs are untouched.

// Indirection for tests.
var (
	openwrtReleasePath = "/etc/openwrt_release"
	lookPath           = exec.LookPath
	runCommand         = func(name string, args ...string) ([]byte, error) {
		return exec.Command(name, args...).CombinedOutput()
	}
)

func isOpenWrt() bool {
	if _, err := os.Stat(openwrtReleasePath); err != nil {
		return false
	}
	if _, err := lookPath("uci"); err != nil {
		return false
	}
	if _, err := lookPath("fw4"); err != nil {
		return false
	}
	return true
}

// lanZoneSection parses `uci show firewall` and returns the section
// reference of the zone named "lan" (e.g. "firewall.cfg02dc81") plus
// the devices already registered in it.
func lanZoneSection() (section string, devices []string, err error) {
	out, err := runCommand("uci", "show", "firewall")
	if err != nil {
		return "", nil, fmt.Errorf("uci show firewall: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	zoneDevices := map[string][]string{}
	for _, line := range strings.Split(string(out), "\n") {
		key, value, found := strings.Cut(strings.TrimSpace(line), "=")
		if !found {
			continue
		}
		value = strings.Trim(value, "'")
		// firewall.<section>.<option>
		parts := strings.Split(key, ".")
		if len(parts) != 3 || parts[0] != "firewall" {
			continue
		}
		switch parts[2] {
		case "name":
			if value == "lan" {
				section = "firewall." + parts[1]
			}
		case "device":
			zoneDevices["firewall."+parts[1]] = strings.Fields(value)
		}
	}
	if section == "" {
		return "", nil, fmt.Errorf("no firewall zone named 'lan' found")
	}
	return section, zoneDevices[section], nil
}

func containsString(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// fw4AcceptsForward reports whether the live fw4 ruleset accepts
// forwarding out the TUN device (accept_to_lan chain lists it). This
// is the check that was missing when Wi-Fi died with all-green health.
func fw4AcceptsForward(device string) (bool, error) {
	out, err := runCommand("nft", "list", "chain", "inet", "fw4", "accept_to_lan")
	if err != nil {
		return false, fmt.Errorf("nft list accept_to_lan: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return strings.Contains(string(out), `"`+device+`"`), nil
}

// ensureTunZone registers device in the lan fw4 zone (idempotent).
func ensureTunZone(device string) error {
	if !isOpenWrt() {
		return nil
	}
	section, devices, err := lanZoneSection()
	if err != nil {
		return err
	}
	if containsString(devices, device) {
		// UCI already correct; make sure fw4 actually loaded it.
		if ok, nftErr := fw4AcceptsForward(device); nftErr == nil && !ok {
			logger.Warnf("fw4: %s in lan zone UCI but not in live accept_to_lan; reloading fw4", device)
			if out, err := runCommand("fw4", "reload"); err != nil {
				return fmt.Errorf("fw4 reload: %w (%s)", err, strings.TrimSpace(string(out)))
			}
		}
		return nil
	}
	if out, err := runCommand("uci", "add_list", section+".device="+device); err != nil {
		return fmt.Errorf("uci add_list %s.device=%s: %w (%s)", section, device, err, strings.TrimSpace(string(out)))
	}
	if out, err := runCommand("uci", "commit", "firewall"); err != nil {
		// Best-effort rollback of the uncommitted change.
		_, _ = runCommand("uci", "revert", "firewall")
		return fmt.Errorf("uci commit firewall: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if out, err := runCommand("fw4", "reload"); err != nil {
		return fmt.Errorf("fw4 reload after adding %s to lan zone: %w (%s)", device, err, strings.TrimSpace(string(out)))
	}
	logger.Infof("fw4: registered TUN device %s in lan zone (%s)", device, section)
	return nil
}

// removeTunZone unregisters device from the lan fw4 zone (idempotent).
func removeTunZone(device string) error {
	if !isOpenWrt() {
		return nil
	}
	section, devices, err := lanZoneSection()
	if err != nil {
		return err
	}
	if !containsString(devices, device) {
		return nil
	}
	if out, err := runCommand("uci", "del_list", section+".device="+device); err != nil {
		return fmt.Errorf("uci del_list %s.device=%s: %w (%s)", section, device, err, strings.TrimSpace(string(out)))
	}
	if out, err := runCommand("uci", "commit", "firewall"); err != nil {
		_, _ = runCommand("uci", "revert", "firewall")
		return fmt.Errorf("uci commit firewall: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if out, err := runCommand("fw4", "reload"); err != nil {
		return fmt.Errorf("fw4 reload after removing %s from lan zone: %w (%s)", device, err, strings.TrimSpace(string(out)))
	}
	logger.Infof("fw4: removed TUN device %s from lan zone (%s)", device, section)
	return nil
}

// tunZoneInvariant verifies fw4 will accept LAN forwarding into the TUN
// device. Returns (ok, detail, checkable) like RoutingInvariant.
func tunZoneInvariant(device string) (bool, string, bool) {
	if !isOpenWrt() {
		return true, "", true
	}
	if ok, err := fw4AcceptsForward(device); err == nil {
		if ok {
			return true, "", true
		}
		return false, fmt.Sprintf("fw4-tun-zone-missing: %s not accepted by fw4 accept_to_lan (LAN->TUN forwarding rejected)", device), true
	}
	// nft unavailable/failed: fall back to UCI registration presence.
	_, devices, err := lanZoneSection()
	if err != nil {
		return false, fmt.Sprintf("cannot inspect fw4 zone: %v", err), false
	}
	if containsString(devices, device) {
		return true, "", true
	}
	return false, fmt.Sprintf("fw4-tun-zone-missing: %s not in lan zone device list", device), true
}

// dnsmasqPort returns the configured dnsmasq DNS port (53 when unset).
func dnsmasqPort() string {
	out, err := runCommand("uci", "-q", "get", "dhcp.@dnsmasq[0].port")
	if err != nil {
		return "53"
	}
	if port := strings.TrimSpace(string(out)); port != "" {
		return port
	}
	return "53"
}

// dhcpOption6Present reports whether dhcp.lan already advertises a DNS
// server (option 6) explicitly.
func dhcpOption6Present() bool {
	out, err := runCommand("uci", "-q", "get", "dhcp.lan.dhcp_option")
	if err != nil {
		return false
	}
	for _, opt := range strings.Fields(string(out)) {
		if strings.HasPrefix(opt, "6,") || opt == "6" {
			return true
		}
	}
	return false
}

// ensureDHCPOption6 makes the DHCP DNS advertisement explicit when
// dnsmasq no longer listens on :53 (AGH-in-front setup). Without it,
// dnsmasq stops advertising a resolver and clients get no DNS at all.
// Idempotent; no-op off OpenWrt or when dnsmasq is on :53.
func ensureDHCPOption6() error {
	if !isOpenWrt() {
		return nil
	}
	if dnsmasqPort() == "53" {
		return nil
	}
	if dhcpOption6Present() {
		return nil
	}
	out, err := runCommand("uci", "-q", "get", "network.lan.ipaddr")
	lanIP := strings.TrimSpace(string(out))
	if err != nil || lanIP == "" {
		return fmt.Errorf("dnsmasq port != 53 but cannot determine LAN IP for DHCP option 6 (network.lan.ipaddr)")
	}
	if out, err := runCommand("uci", "add_list", "dhcp.lan.dhcp_option=6,"+lanIP); err != nil {
		return fmt.Errorf("uci add_list dhcp.lan.dhcp_option: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if out, err := runCommand("uci", "commit", "dhcp"); err != nil {
		_, _ = runCommand("uci", "revert", "dhcp")
		return fmt.Errorf("uci commit dhcp: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if out, err := runCommand("/etc/init.d/dnsmasq", "restart"); err != nil {
		return fmt.Errorf("dnsmasq restart after DHCP option 6: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	logger.Infof("DHCP: advertised DNS %s via option 6 (dnsmasq not on :53)", lanIP)
	return nil
}

// dhcpOption6Invariant mirrors ensureDHCPOption6 for health checks.
func dhcpOption6Invariant() (bool, string, bool) {
	if !isOpenWrt() || dnsmasqPort() == "53" || dhcpOption6Present() {
		return true, "", true
	}
	return false, "dhcp-dns-option-missing: dnsmasq not on :53 and dhcp.lan has no option 6 (clients get no DNS server)", true
}

// aghProbeAddr probes one AGH address with a real DNS query.
var aghProbeAddr = func(addr string) error {
	conn, err := net.DialTimeout("udp", addr, 2*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	// Minimal DNS query: example.com A, RD set.
	query := []byte{
		0x12, 0x34, 0x01, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		7, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 3, 'c', 'o', 'm', 0,
		0x00, 0x01, 0x00, 0x01,
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Write(query); err != nil {
		return err
	}
	buf := make([]byte, 512)
	n, err := conn.Read(buf)
	if err != nil {
		return err
	}
	if n < 12 || buf[0] != 0x12 || buf[1] != 0x34 {
		return fmt.Errorf("invalid DNS response from %s", addr)
	}
	return nil
}

// aghProbe probes AGH on loopback (design §6). Live 2026-12-16: AGH
// bound :::53 and answered LAN clients and [::1]:53, but probes to
// 127.0.0.1:53 from the router itself timed out, painting health red
// while DNS worked. Probe IPv4 and IPv6 loopback concurrently, first
// success wins; either answering means AGH is up. Sequential probing
// made /status wait out the full 2s IPv4 timeout before the IPv6
// probe succeeded, so Dashboard/Mihomo menus loaded slow while other
// menus were instant. Mihombreng does not manage AGH; a dead AGH is
// reported unhealthy with detail, never silently patched.
var aghProbe = func() error {
	addrs := []string{"127.0.0.1:53", "[::1]:53"}
	type result struct {
		addr string
		err  error
	}
	results := make(chan result, len(addrs))
	for _, addr := range addrs {
		go func(addr string) {
			results <- result{addr, aghProbeAddr(addr)}
		}(addr)
	}
	errs := make(map[string]error, len(addrs))
	for range addrs {
		r := <-results
		if r.err == nil {
			return nil
		}
		errs[r.addr] = r.err
	}
	return fmt.Errorf("127.0.0.1:53: %v; [::1]:53: %v", errs["127.0.0.1:53"], errs["[::1]:53"])
}

// AGHAnswering is a post-start health probe only. It must never gate
// SetupRouting or the mode-switch transaction: AGH's upstream is
// Mihomo's DNS port, so before the core starts AGH cannot answer, and
// gating setup on it deadlocks core start (live 2026-12-16).
func (n *NftablesService) AGHAnswering() (bool, string) {
	if err := aghProbe(); err != nil {
		return false, fmt.Sprintf("agh-not-answering: AdGuard Home on loopback :53 did not answer DNS probe: %v", err)
	}
	return true, ""
}
