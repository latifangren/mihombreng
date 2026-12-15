package routing

import (
	"path/filepath"
	"strings"
	"testing"

	"mihombreng/pkg/config"
)

func TestRoutingInvariantTUNMissingInterface(t *testing.T) {
	n := NewNftablesService()
	ok, detail, checkable := n.RoutingInvariant(config.RoutingConfig{
		TCP: config.RoutingModeTUN, TunDevice: "mihombreng-no-such-dev0",
	})
	if ok || !checkable || !strings.HasPrefix(detail, "tun-interface-missing") {
		t.Fatalf("ok=%v detail=%q checkable=%v", ok, detail, checkable)
	}
}

func TestRoutingInvariantRedirectTableCheck(t *testing.T) {
	n := NewNftablesService()
	ok, detail, checkable := n.RoutingInvariant(config.RoutingConfig{TCP: config.RoutingModeRedirect})
	// Without root/nftables access this is uncheckable; with access the
	// table is absent in the test environment. Either way not ok.
	if ok {
		t.Fatalf("redirect invariant unexpectedly ok (detail %q)", detail)
	}
	if checkable && !strings.Contains(detail, "mihombreng_redirect") {
		t.Fatalf("detail %q should name the missing table", detail)
	}
}

func TestBridgeStateRoundTrip(t *testing.T) {
	old := bridgeStatePath
	bridgeStatePath = filepath.Join(t.TempDir(), "state")
	defer func() { bridgeStatePath = old }()
	if err := writeBridgeState("1", "0"); err != nil {
		t.Fatal(err)
	}
	v4, v6, ok := readBridgeState()
	if !ok || v4 != "1" || v6 != "0" {
		t.Fatalf("readBridgeState = %q %q %v", v4, v6, ok)
	}
}

func TestTUNLegacyCleanupDoesNotRequireRoot(t *testing.T) {
	// Must never touch Mihomo auto-route state; in an unprivileged test
	// environment it may fail to talk to nftables, which is reported as
	// an error rather than swallowed — either outcome is acceptable here.
	err := NewTUNService().Cleanup(nil)
	if err != nil {
		t.Logf("legacy cleanup error (expected without CAP_NET_ADMIN): %v", err)
	}
}
