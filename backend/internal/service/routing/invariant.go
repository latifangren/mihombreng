package routing

import (
	"fmt"
	"os"
	"strings"

	"mihombreng/pkg/config"

	"github.com/sagernet/nftables"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// Honest per-mode invariants (design §4, stage 2). Each checks the
// real failure mode in the kernel/live system, not config presence.
// Indirection vars let tests inject kernel state.

var (
	routeListFiltered = netlink.RouteListFiltered
	ruleList          = netlink.RuleList
	linkByName        = netlink.LinkByName
)

// tunAutoRouteInvariant: Mihomo auto-route must have installed the
// default route in table 2022 via the TUN device and an ip rule
// looking up table 2022. Device+zone alone was the previous
// false-green class.
func tunAutoRouteInvariant(dev string) (bool, string, bool) {
	routes, err := routeListFiltered(unix.AF_INET, &netlink.Route{Table: 2022}, netlink.RT_FILTER_TABLE)
	if err != nil {
		return false, fmt.Sprintf("cannot inspect route table 2022: %v", err), false
	}
	link, err := linkByName(dev)
	if err != nil {
		return false, fmt.Sprintf("tun-interface-missing: %s", dev), true
	}
	routeOK := false
	for _, r := range routes {
		if r.LinkIndex == link.Attrs().Index && (r.Dst == nil || r.Dst.String() == "0.0.0.0/0") {
			routeOK = true
			break
		}
	}
	if !routeOK {
		return false, fmt.Sprintf("tun-auto-route-missing: no default route in table 2022 dev %s", dev), true
	}
	rules, err := ruleList(unix.AF_INET)
	if err != nil {
		return false, fmt.Sprintf("cannot inspect ip rules: %v", err), false
	}
	for _, r := range rules {
		if r.Table == 2022 {
			return true, "", true
		}
	}
	return false, "tun-auto-route-missing: no ip rule lookup table 2022", true
}

// tproxyInvariant: table + chains, policy rule mark->table 80 (v4;
// v6 when present in setup), local route table 80, core TProxy port
// listening, bridge sysctl applied.
func (n *NftablesService) tproxyInvariant(cfg config.RoutingConfig) (bool, string, bool) {
	exists, err := ownTableExists("mihombreng_tproxy")
	if err != nil {
		return false, fmt.Sprintf("cannot inspect nftables: %v", err), false
	}
	if !exists {
		return false, "tproxy-table-missing: nft table mihombreng_tproxy missing", true
	}
	chains, err := ownTableChains("mihombreng_tproxy")
	if err != nil {
		return false, fmt.Sprintf("cannot inspect nft chains: %v", err), false
	}
	for _, want := range []string{"mangle_prerouting", "mangle_output"} {
		if !containsString(chains, want) {
			return false, fmt.Sprintf("tproxy-chain-missing: %s", want), true
		}
	}
	rules, err := ruleList(unix.AF_INET)
	if err != nil {
		return false, fmt.Sprintf("cannot inspect ip rules: %v", err), false
	}
	ruleOK := false
	for _, r := range rules {
		if r.Mark == 0x80 && r.Table == 80 {
			ruleOK = true
			break
		}
	}
	if !ruleOK {
		return false, "tproxy-policy-rule-missing: no ip rule mark 0x80 lookup table 80", true
	}
	routes, err := routeListFiltered(unix.AF_INET, &netlink.Route{Table: 80}, netlink.RT_FILTER_TABLE)
	if err != nil {
		return false, fmt.Sprintf("cannot inspect route table 80: %v", err), false
	}
	routeOK := false
	for _, r := range routes {
		if r.Type == unix.RTN_LOCAL {
			routeOK = true
			break
		}
	}
	if !routeOK {
		return false, "tproxy-local-route-missing: no local route in table 80", true
	}
	port := cfg.TProxyPort
	if port == 0 {
		port = 7894
	}
	if !portListening(port) {
		return false, fmt.Sprintf("tproxy-port-not-listening: core tproxy port %d", port), true
	}
	if ok, detail := bridgeSysctlInvariant(); !ok {
		return false, detail, true
	}
	return true, "", true
}

func ownTableChains(name string) ([]string, error) {
	conn, err := nftables.New()
	if err != nil {
		return nil, err
	}
	chains, err := conn.ListChainsOfTableFamily(nftables.TableFamilyINet)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, c := range chains {
		if c.Table != nil && c.Table.Name == name {
			out = append(out, c.Name)
		}
	}
	return out, nil
}

// portListening parses /proc/net/{tcp,tcp6,udp,udp6} for a LISTEN /
// bound socket on port. No connection is made.
var procNetDir = "/proc/net"

func portListening(port int) bool {
	hexPort := fmt.Sprintf("%04X", port)
	for _, f := range []string{"tcp", "tcp6", "udp", "udp6"} {
		data, err := os.ReadFile(procNetDir + "/" + f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) < 4 {
				continue
			}
			local := fields[1]
			if idx := strings.LastIndex(local, ":"); idx >= 0 && local[idx+1:] == hexPort {
				// tcp state 0A = LISTEN; udp bound sockets report 07.
				if strings.HasPrefix(f, "udp") || fields[3] == "0A" {
					return true
				}
			}
		}
	}
	return false
}

// bridgeSysctlInvariant: when mihombreng recorded bridge originals,
// the live values must be the applied 0.
func bridgeSysctlInvariant() (bool, string) {
	if _, _, ok := readBridgeState(); !ok {
		return true, "" // nothing applied (no br_netfilter or not ours)
	}
	for _, path := range []string{bridgeIptablesPath, bridgeIp6tablesPath} {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if strings.TrimSpace(string(data)) != "0" {
			return false, "tproxy-bridge-sysctl-not-applied: " + path
		}
	}
	return true, ""
}

// disableInvariant is negative: green means provably no leftover
// mihombreng routing state.
func (n *NftablesService) disableInvariant(cfg config.RoutingConfig) (bool, string, bool) {
	for _, table := range []string{"mihombreng_tproxy", "mihombreng_redirect", "mihombreng_tun"} {
		exists, err := ownTableExists(table)
		if err != nil {
			return false, fmt.Sprintf("cannot inspect nftables: %v", err), false
		}
		if exists {
			return false, fmt.Sprintf("disable-leftover-state: nft table %s still present", table), true
		}
	}
	rules, err := ruleList(unix.AF_INET)
	if err != nil {
		return false, fmt.Sprintf("cannot inspect ip rules: %v", err), false
	}
	for _, r := range rules {
		if r.Mark == 0x80 && r.Table == 80 {
			return false, "disable-leftover-state: ip rule mark 0x80 lookup table 80 still present", true
		}
	}
	dev := cfg.TunDevice
	if dev == "" {
		dev = "Meta"
	}
	if isOpenWrt() {
		if _, devices, err := lanZoneSection(); err == nil && containsString(devices, dev) {
			return false, fmt.Sprintf("disable-leftover-state: TUN device %s still in fw4 lan zone", dev), true
		}
	}
	return true, "", true
}
