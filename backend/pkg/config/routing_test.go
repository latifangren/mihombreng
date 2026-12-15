package config

import "testing"

func TestNormalizeRouting(t *testing.T) {
	cases := []struct {
		tcp, udp RoutingMode
		want     RoutingMode
		changed  bool
	}{
		{RoutingModeTUN, RoutingModeTUN, RoutingModeTUN, false},
		{RoutingModeTProxy, RoutingModeTProxy, RoutingModeTProxy, false},
		{RoutingModeDisable, RoutingModeDisable, RoutingModeDisable, false},
		{RoutingModeTUN, RoutingModeTProxy, RoutingModeTUN, true},
		{RoutingModeTProxy, RoutingModeTUN, RoutingModeTUN, true},
		{RoutingModeDisable, RoutingModeTUN, RoutingModeTUN, true},
		{RoutingModeTProxy, RoutingModeDisable, RoutingModeTProxy, true},
		{RoutingModeRedirect, RoutingModeDisable, RoutingModeTProxy, true},
		{RoutingModeRedirect, RoutingModeRedirect, RoutingModeTProxy, true},
		{"", "", RoutingModeTUN, true},
		{"bogus", "bogus", RoutingModeTUN, true},
	}
	for _, c := range cases {
		mode, changed := NormalizeRouting(RoutingConfig{TCP: c.tcp, UDP: c.udp})
		if mode != c.want || changed != c.changed {
			t.Errorf("NormalizeRouting(%q,%q) = %q,%v want %q,%v", c.tcp, c.udp, mode, changed, c.want, c.changed)
		}
		n, _ := RoutingConfig{TCP: c.tcp, UDP: c.udp}.Normalized()
		if n.TCP != n.UDP || n.TCP != c.want {
			t.Errorf("Normalized(%q,%q) = %q/%q want %q/%q", c.tcp, c.udp, n.TCP, n.UDP, c.want, c.want)
		}
	}
}

func TestValidateRoutingModes(t *testing.T) {
	if issues := ValidateRoutingModes(RoutingConfig{TCP: RoutingModeTUN, UDP: RoutingModeTUN}); len(issues) != 0 {
		t.Errorf("tun/tun issues = %v, want none", issues)
	}
	for _, r := range []RoutingConfig{
		{TCP: RoutingModeTUN, UDP: RoutingModeTProxy},
		{TCP: RoutingModeRedirect, UDP: RoutingModeRedirect},
		{TCP: "", UDP: RoutingModeTUN},
		{TCP: "bogus", UDP: "bogus"},
	} {
		if issues := ValidateRoutingModes(r); len(issues) == 0 {
			t.Errorf("ValidateRoutingModes(%q/%q) = no issues, want rejection", r.TCP, r.UDP)
		}
	}
}
