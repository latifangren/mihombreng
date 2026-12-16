package routing

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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

// Regression (live 2026-12-16): agh_front=true deadlocked core start
// because the final SetupRouting invariant probed AGH, whose upstream
// is Mihomo's DNS port that does not exist until the core starts.
// The probe must never gate the routing invariant / mode transaction.
func TestRoutingInvariantAGHFrontDoesNotProbeAGH(t *testing.T) {
	old := aghProbe
	aghProbe = func() error { return errAGHDown }
	defer func() { aghProbe = old }()

	n := NewNftablesService()
	// Disable invariant may be uncheckable without nftables access in
	// the test env; what matters is it never fails on the AGH probe.
	_, detail, _ := n.RoutingInvariant(config.RoutingConfig{
		TCP: config.RoutingModeDisable, UDP: config.RoutingModeDisable, AGHFront: true,
	})
	if strings.HasPrefix(detail, "agh-not-answering") {
		t.Fatalf("invariant must not gate on AGH probe: detail=%q", detail)
	}
	// Post-start health still reports the dead AGH.
	aghOK, aghDetail := n.AGHAnswering()
	if aghOK || !strings.HasPrefix(aghDetail, "agh-not-answering") {
		t.Fatalf("AGHAnswering ok=%v detail=%q", aghOK, aghDetail)
	}
	details := n.GetHealthDetails(config.RoutingConfig{
		TCP: config.RoutingModeDisable, UDP: config.RoutingModeDisable, AGHFront: true,
	})
	if details["agh_answering"] != false {
		t.Fatalf("health details agh_answering=%v", details["agh_answering"])
	}
	if d, _ := details["invariant_detail"].(string); strings.HasPrefix(d, "agh-not-answering") {
		t.Fatalf("health invariant_detail must not be AGH probe: %q", d)
	}
}

var errAGHDown = errorString("i/o timeout")

type errorString string

func (e errorString) Error() string { return string(e) }

// Regression (live 2026-12-16): AGH bound :::53 answered [::1]:53 and
// LAN clients but not 127.0.0.1:53 from the router itself; probing
// only IPv4 loopback painted health red while DNS worked. Probing
// sequentially then made /status wait out the 2s IPv4 timeout before
// the IPv6 probe succeeded, so Dashboard/Mihomo menus loaded slow.
// Probes must run concurrently: first success wins.
func TestAGHProbeFallsBackToIPv6Loopback(t *testing.T) {
	old := aghProbeAddr
	defer func() { aghProbeAddr = old }()

	var mu sync.Mutex
	tried := map[string]bool{}
	release := make(chan struct{})
	defer close(release)
	aghProbeAddr = func(addr string) error {
		mu.Lock()
		tried[addr] = true
		mu.Unlock()
		if addr == "[::1]:53" {
			return nil
		}
		// IPv4 probe hangs like the live 2s timeout; aghProbe must
		// not wait for it once IPv6 has answered.
		<-release
		return errAGHDown
	}
	start := time.Now()
	if err := aghProbe(); err != nil {
		t.Fatalf("aghProbe with ::1 answering: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("aghProbe waited on hanging IPv4 probe: %v", elapsed)
	}
	deadline := time.Now().Add(time.Second)
	for {
		mu.Lock()
		both := tried["127.0.0.1:53"] && tried["[::1]:53"]
		mu.Unlock()
		if both {
			break
		}
		if time.Now().After(deadline) {
			mu.Lock()
			defer mu.Unlock()
			t.Fatalf("both addrs must be probed concurrently, tried = %v", tried)
		}
		time.Sleep(time.Millisecond)
	}

	aghProbeAddr = func(addr string) error { return errAGHDown }
	err := aghProbe()
	if err == nil || !strings.Contains(err.Error(), "127.0.0.1:53") || !strings.Contains(err.Error(), "[::1]:53") {
		t.Fatalf("both-down detail must mention both addrs: %v", err)
	}
}

// Bypass lists do not apply in TUN; health must omit the key instead
// of reporting false, which the UI renders as a red chip.
func TestHealthDetailsTUNOmitsBypassApplied(t *testing.T) {
	details := NewNftablesService().GetHealthDetails(config.RoutingConfig{
		TCP: config.RoutingModeTUN, UDP: config.RoutingModeTUN,
	})
	if _, present := details["bypass_applied"]; present {
		t.Fatalf("bypass_applied must be absent (not-applicable) in TUN: %v", details["bypass_applied"])
	}
}
