package routing

import (
	"fmt"
	"strings"

	"mihombreng/pkg/config"
	"mihombreng/pkg/logger"

	"github.com/sagernet/nftables"
)

// RepairRouting fixes only the state named by an invariant detail
// prefix (design §5/§7 stage 5): no cleanup-first, no blackhole
// window for unrelated state. Unknown details fall back to a full
// idempotent SetupRouting. After repair the invariant is re-checked;
// still violated is an error, never silent success.
func (n *NftablesService) RepairRouting(cfg config.RoutingConfig, detail string) error {
	cfg, _ = cfg.Normalized()
	dev := cfg.TunDevice
	if dev == "" {
		dev = "Meta"
	}
	var err error
	switch {
	case strings.HasPrefix(detail, "fw4-tun-zone-missing"):
		err = ensureTunZone(dev)
	case strings.HasPrefix(detail, "dhcp-dns-option-missing"):
		err = ensureDHCPOption6()
	case strings.HasPrefix(detail, "tproxy-table-missing"),
		strings.HasPrefix(detail, "tproxy-chain-missing"):
		err = n.setupTProxyTableOnly(cfg)
	case strings.HasPrefix(detail, "tproxy-policy-rule-missing"),
		strings.HasPrefix(detail, "tproxy-local-route-missing"):
		err = n.tproxyService.addPolicyRouting()
	case strings.HasPrefix(detail, "tproxy-bridge-sysctl"):
		applyBridgeSysctl()
	case strings.HasPrefix(detail, "disable-leftover-state"):
		err = n.CleanupAllRouting()
	case strings.HasPrefix(detail, "tun-interface-missing"),
		strings.HasPrefix(detail, "tun-auto-route-missing"),
		strings.HasPrefix(detail, "tproxy-port-not-listening"),
		strings.HasPrefix(detail, "agh-not-answering"):
		// Owned by the core / AGH, not by mihombreng routing state.
		// Caller decides (core restart opt-in / health red only).
		return fmt.Errorf("repair not applicable for %q: owned by core/AGH", detail)
	default:
		logger.Warnf("RepairRouting: unknown detail %q, full re-apply", detail)
		return n.SetupRouting(cfg)
	}
	if err != nil {
		return fmt.Errorf("repair %q: %w", detail, err)
	}
	n.mu.Lock()
	ok, nowDetail, checkable := n.routingInvariantLocked(cfg)
	n.mu.Unlock()
	if checkable && !ok {
		n.recordInstalled(cfg, false, nowDetail)
		return fmt.Errorf("repair %q: invariant still violated: %s", detail, nowDetail)
	}
	n.recordInstalled(cfg, true, "")
	return nil
}

func (n *NftablesService) setupTProxyTableOnly(cfg config.RoutingConfig) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	applyBridgeSysctl()
	conn, err := nftables.New()
	if err != nil {
		return err
	}
	if err := n.tproxyService.Setup(conn, cfg); err != nil {
		return err
	}
	if err := conn.Flush(); err != nil {
		return err
	}
	return n.tproxyService.addPolicyRouting()
}
