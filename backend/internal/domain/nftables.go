package domain

import "mihombreng/pkg/config"

// NftablesService defines the interface for nftables-based routing operations.
type NftablesService interface {
	SetupRouting(routingConfig config.RoutingConfig) error
	CleanupAllRouting() error
	IsTUNRoutingActive() bool
	ValidateRouting(routingConfig config.RoutingConfig) (bool, []string)
	GetHealthDetails(routingConfig config.RoutingConfig) map[string]interface{}
	// RoutingInvariant checks the routing state that must hold while the
	// core runs: TUN interface present (TUN mode), own nft table present
	// (tproxy/redirect mode). checkable=false means the state could not be
	// inspected (e.g. no nftables access) and no re-apply should be tried.
	// A detail prefixed "tun-interface-missing" means only a core restart
	// can repair it (Mihomo auto-route owns the interface).
	RoutingInvariant(routingConfig config.RoutingConfig) (ok bool, detail string, checkable bool)
	// InstalledRoutingState reports desired-vs-installed routing state
	// (mode, agh_front, healthy, present) recorded after the last
	// successful setup + invariant.
	InstalledRoutingState() map[string]interface{}
	// RepairRouting fixes only the state named by an invariant detail
	// prefix (precise self-healing, no cleanup-first).
	RepairRouting(routingConfig config.RoutingConfig, detail string) error
	// AGHAnswering probes AdGuard Home on loopback :53 (127.0.0.1, then [::1]). Post-start
	// health only: AGH's upstream is the core DNS port, so it cannot
	// answer before the core runs and must never gate setup.
	AGHAnswering() (ok bool, detail string)
}
