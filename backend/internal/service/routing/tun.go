package routing

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"mihombreng/pkg/config"
	"mihombreng/pkg/logger"

	"github.com/sagernet/nftables"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// TUNService no longer manages TUN routing itself.
//
// Audit 2026-12-16 (temuan kritis 1-2): the old implementation inserted
// accept rules into fw4's chains (lost on every fw4 reload, never
// re-applied) and ran its own fwmark 200 -> table 200 policy routing in
// parallel with Mihomo's auto-route, while its cleanup deleted Mihomo's
// table-2022/priority-9000 rules. TUN mode now has exactly one routing
// manager: Mihomo auto-route (adjustMihomoConfig forces auto-route and
// auto-detect-interface on). Accept/forward policy for the TUN device
// is NOT smuggled into fw4 chains at position 0; on OpenWrt the device
// is registered in the lan fw4 zone via UCI instead (openwrt.go),
// because fw4's forward policy drop otherwise rejects LAN->TUN and
// clients lose internet (live incident 2026-12-16).
//
// What remains here is narrow legacy cleanup of exactly what old
// mihombreng versions installed, so upgrades don't leave stale state:
//   - fw4 rules whose UserData contains "Mihombreng TUN"
//   - the ip rule exactly mark 200 / mask 0xffffffff / table 200 /
//     priority 100 (both families)
//   - our own former nft table "mihombreng_tun"
//
// Mihomo auto-route state (table 2022, priority 9000-range rules, iif
// rules for the TUN device) is never touched.
type TUNService struct {
	mu        sync.Mutex
	tunDevice string
}

func NewTUNService() *TUNService {
	return &TUNService{tunDevice: "Meta"}
}

func (t *TUNService) device(routingConfig config.RoutingConfig) string {
	if routingConfig.TunDevice != "" {
		return routingConfig.TunDevice
	}
	return "Meta"
}

// Setup verifies the TUN interface exists (Mihomo creates it) and removes
// legacy mihombreng TUN state. It installs no rules of its own.
func (t *TUNService) Setup(_ *nftables.Conn, routingConfig config.RoutingConfig) error {
	t.mu.Lock()
	t.tunDevice = t.device(routingConfig)
	dev := t.tunDevice
	t.mu.Unlock()

	if err := t.cleanupLegacy(); err != nil {
		// Legacy cleanup failure must not block a working TUN, but it is
		// never swallowed silently.
		logger.Warnf("TUN legacy cleanup: %v", err)
	}

	// waitForMihomoReady already gated on the interface; re-check with a
	// short grace in case SetupRouting is called standalone.
	found := false
	for i := 0; i < 20; i++ {
		if _, err := netlink.LinkByName(dev); err == nil {
			found = true
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if !found {
		return fmt.Errorf("TUN device %s not found (Mihomo auto-route did not create it)", dev)
	}
	// OpenWrt: without the TUN device in the lan fw4 zone, fw4 rejects
	// LAN->TUN forwarding and clients have no internet. This is part
	// of TUN setup, not an undocumented manual step.
	if err := ensureTunZone(dev); err != nil {
		return fmt.Errorf("register TUN device in fw4 lan zone: %w", err)
	}
	logger.Infof("TUN interface %s present; routing owned by Mihomo auto-route", dev)
	return nil
}

// Cleanup removes only legacy mihombreng TUN state (see type comment).
// The conn argument is ignored: cleanup always uses its own connection
// and flushes it, so it works from SetupRouting as well.
func (t *TUNService) Cleanup(_ *nftables.Conn) error {
	return t.cleanupLegacy()
}

func (t *TUNService) cleanupLegacy() error {
	// Exact legacy policy rule only. Table 2022 / priority 9000-range /
	// iif rules belong to Mihomo auto-route and are left alone.
	for _, family := range []int{unix.AF_INET, unix.AF_INET6} {
		rules, err := netlink.RuleList(family)
		if err != nil {
			continue
		}
		for _, r := range rules {
			if r.Mark == 200 && r.Mask != nil && *r.Mask == 0xffffffff &&
				r.Table == 200 && r.Priority == 100 {
				rCopy := r
				if err := netlink.RuleDel(&rCopy); err != nil {
					logger.Warnf("TUN legacy cleanup: delete ip rule mark200/table200/prio100 (family %d): %v", family, err)
				}
			}
		}
	}

	nft, err := nftables.New()
	if err != nil {
		return fmt.Errorf("nftables connection: %w", err)
	}
	tables, err := nft.ListTables()
	if err != nil {
		return fmt.Errorf("list nft tables: %w", err)
	}
	dirty := false
	for _, table := range tables {
		if table.Family != nftables.TableFamilyINet {
			continue
		}
		switch table.Name {
		case "mihombreng_tun":
			nft.DelTable(table)
			dirty = true
		case "fw4":
			chains, err := nft.ListChainsOfTableFamily(nftables.TableFamilyINet)
			if err != nil {
				logger.Warnf("TUN legacy cleanup: list fw4 chains: %v", err)
				continue
			}
			for _, chain := range chains {
				if chain.Table.Name != "fw4" {
					continue
				}
				rules, err := nft.GetRules(table, chain)
				if err != nil {
					logger.Warnf("TUN legacy cleanup: get fw4/%s rules: %v", chain.Name, err)
					continue
				}
				for _, rule := range rules {
					if strings.Contains(string(rule.UserData), "Mihombreng TUN") {
						nft.DelRule(rule)
						dirty = true
					}
				}
			}
		}
	}
	if dirty {
		if err := nft.Flush(); err != nil {
			return fmt.Errorf("flush legacy TUN cleanup: %w", err)
		}
	}
	return nil
}

func (t *TUNService) IsActive() bool {
	t.mu.Lock()
	dev := t.tunDevice
	t.mu.Unlock()
	_, err := netlink.LinkByName(dev)
	return err == nil
}
