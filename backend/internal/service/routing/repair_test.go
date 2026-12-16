package routing

import (
	"strings"
	"testing"

	"mihombreng/pkg/config"
)

func TestRepairRoutingCoreOwnedDetailsNotApplicable(t *testing.T) {
	n := NewNftablesService()
	cfg := config.RoutingConfig{TCP: config.RoutingModeTUN, UDP: config.RoutingModeTUN}
	for _, detail := range []string{
		"tun-interface-missing: Meta",
		"tun-auto-route-missing: no default route",
		"tproxy-port-not-listening: 7894",
		"agh-not-answering: timeout",
	} {
		err := n.RepairRouting(cfg, detail)
		if err == nil || !strings.Contains(err.Error(), "not applicable") {
			t.Errorf("detail %q: want not-applicable error, got %v", detail, err)
		}
	}
}
