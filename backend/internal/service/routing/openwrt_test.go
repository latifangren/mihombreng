package routing

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeOpenWrt installs a scripted runCommand/lookPath and a fake
// /etc/openwrt_release. The handler receives "name arg..." and returns
// output; every call is recorded.
func fakeOpenWrt(t *testing.T, handler func(cmd string) (string, error)) *[]string {
	t.Helper()
	release := filepath.Join(t.TempDir(), "openwrt_release")
	if err := os.WriteFile(release, []byte("DISTRIB_ID='OpenWrt'\n"), 0644); err != nil {
		t.Fatal(err)
	}
	oldRelease, oldLook, oldRun := openwrtReleasePath, lookPath, runCommand
	openwrtReleasePath = release
	lookPath = func(name string) (string, error) { return "/usr/sbin/" + name, nil }
	var calls []string
	runCommand = func(name string, args ...string) ([]byte, error) {
		cmd := name + " " + strings.Join(args, " ")
		calls = append(calls, cmd)
		out, err := handler(cmd)
		return []byte(out), err
	}
	t.Cleanup(func() { openwrtReleasePath, lookPath, runCommand = oldRelease, oldLook, oldRun })
	return &calls
}

const fwShowNoMeta = `firewall.@defaults[0]=defaults
firewall.cfg02dc81=zone
firewall.cfg02dc81.name='lan'
firewall.cfg02dc81.network='lan'
firewall.cfg03dc81=zone
firewall.cfg03dc81.name='wan'
firewall.cfg03dc81.network='wan'
`

const fwShowWithMeta = `firewall.cfg02dc81=zone
firewall.cfg02dc81.name='lan'
firewall.cfg02dc81.network='lan'
firewall.cfg02dc81.device='Meta'
firewall.cfg03dc81=zone
firewall.cfg03dc81.name='wan'
`

func TestEnsureTunZoneAddsAndReloads(t *testing.T) {
	calls := fakeOpenWrt(t, func(cmd string) (string, error) {
		if cmd == "uci show firewall" {
			return fwShowNoMeta, nil
		}
		return "", nil
	})
	if err := ensureTunZone("Meta"); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(*calls, "\n")
	for _, want := range []string{
		"uci add_list firewall.cfg02dc81.device=Meta",
		"uci commit firewall",
		"fw4 reload",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing call %q in:\n%s", want, joined)
		}
	}
}

func TestEnsureTunZoneIdempotent(t *testing.T) {
	calls := fakeOpenWrt(t, func(cmd string) (string, error) {
		switch {
		case cmd == "uci show firewall":
			return fwShowWithMeta, nil
		case strings.HasPrefix(cmd, "nft list"):
			return `oifname { "Meta", "br-lan" } accept`, nil
		}
		return "", nil
	})
	if err := ensureTunZone("Meta"); err != nil {
		t.Fatal(err)
	}
	for _, c := range *calls {
		if strings.Contains(c, "add_list") || strings.Contains(c, "fw4 reload") {
			t.Errorf("idempotent ensure must not mutate, called %q", c)
		}
	}
}

func TestEnsureTunZoneReloadsWhenFw4Stale(t *testing.T) {
	calls := fakeOpenWrt(t, func(cmd string) (string, error) {
		switch {
		case cmd == "uci show firewall":
			return fwShowWithMeta, nil
		case strings.HasPrefix(cmd, "nft list"):
			return `oifname "br-lan" accept`, nil // UCI has Meta, live fw4 does not
		}
		return "", nil
	})
	if err := ensureTunZone("Meta"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(*calls, "\n"), "fw4 reload") {
		t.Errorf("expected fw4 reload, calls: %v", *calls)
	}
}

func TestRemoveTunZone(t *testing.T) {
	calls := fakeOpenWrt(t, func(cmd string) (string, error) {
		if cmd == "uci show firewall" {
			return fwShowWithMeta, nil
		}
		return "", nil
	})
	if err := removeTunZone("Meta"); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(*calls, "\n")
	for _, want := range []string{"uci del_list firewall.cfg02dc81.device=Meta", "uci commit firewall", "fw4 reload"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing call %q in:\n%s", want, joined)
		}
	}
}

func TestTunZoneNoopOffOpenWrt(t *testing.T) {
	old := openwrtReleasePath
	openwrtReleasePath = filepath.Join(t.TempDir(), "absent")
	defer func() { openwrtReleasePath = old }()
	if err := ensureTunZone("Meta"); err != nil {
		t.Fatal(err)
	}
	if err := removeTunZone("Meta"); err != nil {
		t.Fatal(err)
	}
	if ok, _, _ := tunZoneInvariant("Meta"); !ok {
		t.Fatal("invariant must pass off OpenWrt")
	}
}

func TestTunZoneInvariantDetectsMissingZone(t *testing.T) {
	fakeOpenWrt(t, func(cmd string) (string, error) {
		if strings.HasPrefix(cmd, "nft list") {
			return `oifname "br-lan" accept`, nil
		}
		return fwShowNoMeta, nil
	})
	ok, detail, checkable := tunZoneInvariant("Meta")
	if ok || !checkable || !strings.HasPrefix(detail, "fw4-tun-zone-missing") {
		t.Fatalf("ok=%v detail=%q checkable=%v", ok, detail, checkable)
	}
}

func TestEnsureDHCPOption6(t *testing.T) {
	calls := fakeOpenWrt(t, func(cmd string) (string, error) {
		switch cmd {
		case "uci -q get dhcp.@dnsmasq[0].port":
			return "54\n", nil
		case "uci -q get dhcp.lan.dhcp_option":
			return "", fmt.Errorf("uci: Entry not found")
		case "uci -q get network.lan.ipaddr":
			return "192.168.100.1\n", nil
		}
		return "", nil
	})
	if err := ensureDHCPOption6(); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(*calls, "\n")
	for _, want := range []string{
		"uci add_list dhcp.lan.dhcp_option=6,192.168.100.1",
		"uci commit dhcp",
		"/etc/init.d/dnsmasq restart",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing call %q in:\n%s", want, joined)
		}
	}
}

func TestEnsureDHCPOption6NoopCases(t *testing.T) {
	// dnsmasq on :53: nothing to do.
	calls := fakeOpenWrt(t, func(cmd string) (string, error) {
		if cmd == "uci -q get dhcp.@dnsmasq[0].port" {
			return "", fmt.Errorf("not set")
		}
		return "", nil
	})
	if err := ensureDHCPOption6(); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 {
		t.Errorf("port 53 must be no-op, calls: %v", *calls)
	}

	// Option 6 already present: nothing to do.
	calls = fakeOpenWrt(t, func(cmd string) (string, error) {
		switch cmd {
		case "uci -q get dhcp.@dnsmasq[0].port":
			return "54\n", nil
		case "uci -q get dhcp.lan.dhcp_option":
			return "6,192.168.100.1\n", nil
		}
		return "", nil
	})
	if err := ensureDHCPOption6(); err != nil {
		t.Fatal(err)
	}
	for _, c := range *calls {
		if strings.Contains(c, "add_list") {
			t.Errorf("existing option 6 must be no-op, called %q", c)
		}
	}
	if ok, detail, _ := dhcpOption6Invariant(); !ok {
		t.Errorf("invariant should pass with option 6 present: %s", detail)
	}
}
