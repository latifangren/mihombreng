package routing

import (
	"fmt"

	"mihombreng/pkg/config"
)

// RepairRouting fixes only the state named by an invariant detail
// prefix. Full implementation lands with stage 5; this placeholder
// falls back to a full idempotent SetupRouting.
func (n *NftablesService) RepairRouting(cfg config.RoutingConfig, detail string) error {
	_ = detail
	if err := n.SetupRouting(cfg); err != nil {
		return fmt.Errorf("repair routing: %w", err)
	}
	return nil
}
