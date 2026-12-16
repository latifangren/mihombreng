package routing

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"

	"mihombreng/pkg/config"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

type fakeLink struct{ attrs netlink.LinkAttrs }

func (f *fakeLink) Attrs() *netlink.LinkAttrs { return &f.attrs }
func (f *fakeLink) Type() string              { return "tun" }

func withKernel(t *testing.T, routes []netlink.Route, rules []netlink.Rule) {
	t.Helper()
	oldRoutes, oldRules, oldLink := routeListFiltered, ruleList, linkByName
	routeListFiltered = func(family int, filter *netlink.Route, filterMask uint64) ([]netlink.Route, error) {
		var out []netlink.Route
		for _, r := range routes {
			if filter == nil || r.Table == filter.Table {
				out = append(out, r)
			}
		}
		return out, nil
	}
	ruleList = func(family int) ([]netlink.Rule, error) { return rules, nil }
	linkByName = func(name string) (netlink.Link, error) {
		if name == "Meta" {
			return &fakeLink{attrs: netlink.LinkAttrs{Index: 7, Name: "Meta"}}, nil
		}
		return nil, fmt.Errorf("not found")
	}
	t.Cleanup(func() { routeListFiltered, ruleList, linkByName = oldRoutes, oldRules, oldLink })
}

func TestTunAutoRouteInvariant(t *testing.T) {
	// No route/rule: false-green class must be caught.
	withKernel(t, nil, nil)
	if ok, detail, _ := tunAutoRouteInvariant("Meta"); ok || detail == "" {
		t.Fatalf("missing auto-route must fail, got ok=%v detail=%q", ok, detail)
	}
	// Route but no rule.
	withKernel(t, []netlink.Route{{Table: 2022, LinkIndex: 7}}, nil)
	if ok, _, _ := tunAutoRouteInvariant("Meta"); ok {
		t.Fatal("route without ip rule must fail")
	}
	// Both present.
	withKernel(t,
		[]netlink.Route{{Table: 2022, LinkIndex: 7}},
		[]netlink.Rule{{Table: 2022}},
	)
	if ok, detail, _ := tunAutoRouteInvariant("Meta"); !ok {
		t.Fatalf("complete auto-route must pass: %s", detail)
	}
}

func TestDisableInvariantNegative(t *testing.T) {
	// Leftover tproxy policy rule must fail Disable.
	withKernel(t, nil, []netlink.Rule{{Mark: 0x80, Table: 80}})
	n := NewNftablesService()
	cfg := config.RoutingConfig{TCP: config.RoutingModeDisable, UDP: config.RoutingModeDisable}
	// ownTableExists needs nftables access; in unprivileged test env it
	// may error -> checkable=false is acceptable, ok=true is not when
	// the rule exists and tables were checkable.
	ok, detail, checkable := n.disableInvariant(cfg)
	if ok && checkable {
		t.Fatalf("leftover policy rule must fail disable invariant: %s", detail)
	}
	withKernel(t, nil, nil)
	ok, detail, checkable = n.disableInvariant(cfg)
	if checkable && !ok {
		t.Fatalf("clean state must pass disable invariant: %s", detail)
	}
}

func TestPortListeningProcParse(t *testing.T) {
	dir := t.TempDir()
	// 7894 = 0x1ED6, LISTEN state 0A.
	tcp := "  sl  local_address rem_address   st\n   0: 00000000:1ED6 00000000:0000 0A\n   1: 0100007F:0035 00000000:0000 0A\n"
	if err := os.WriteFile(filepath.Join(dir, "tcp"), []byte(tcp), 0644); err != nil {
		t.Fatal(err)
	}
	old := procNetDir
	procNetDir = dir
	defer func() { procNetDir = old }()
	if !portListening(7894) {
		t.Fatal("7894 LISTEN must be detected")
	}
	if portListening(7895) {
		t.Fatal("7895 must not be reported listening")
	}
	_ = net.IPv4zero
	_ = unix.AF_INET
}
