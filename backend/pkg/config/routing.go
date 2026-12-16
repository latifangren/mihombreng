package config

import "fmt"

// Routing is a single mode for TCP+UDP (tun, tproxy or disable). The
// tcp/udp fields remain in the schema for compatibility with existing
// config files, but they must always agree: mixed values used to install
// two routing managers at once (e.g. Mihomo TUN auto-route plus mihombreng
// TProxy), which fought over the same traffic.
//
// Legacy migration (NormalizeRouting, applied on config load and again
// defensively at routing setup):
//   - if either field is tun            -> tun/tun
//   - else if either is tproxy/redirect -> tproxy/tproxy (redirect removed)
//   - else if either is disable         -> disable/disable
//   - empty/unknown                     -> tun/tun (the shipped default)

// NormalizeRouting returns the single routing mode for a config and
// whether TCP/UDP had to be changed to reach it.
func NormalizeRouting(r RoutingConfig) (RoutingMode, bool) {
	mode := RoutingModeDisable
	switch {
	case r.TCP == RoutingModeTUN || r.UDP == RoutingModeTUN:
		mode = RoutingModeTUN
	case r.TCP == RoutingModeTProxy || r.UDP == RoutingModeTProxy ||
		r.TCP == RoutingModeRedirect || r.UDP == RoutingModeRedirect:
		mode = RoutingModeTProxy
	case r.TCP == RoutingModeDisable || r.UDP == RoutingModeDisable:
		mode = RoutingModeDisable
	default:
		mode = RoutingModeTUN
	}
	return mode, r.TCP != mode || r.UDP != mode
}

// Normalized returns a copy with TCP and UDP both set to the single mode.
func (r RoutingConfig) Normalized() (RoutingConfig, bool) {
	mode, changed := NormalizeRouting(r)
	r.TCP, r.UDP = mode, mode
	return r, changed
}

// ValidateRoutingModes reports mode problems for API-submitted configs.
// Unlike file loading (which migrates legacy values), the API rejects
// mixed modes and the removed redirect mode so new bad state is never saved.
func ValidateRoutingModes(r RoutingConfig) []string {
	var issues []string
	for _, f := range []struct {
		name string
		mode RoutingMode
	}{{"tcp", r.TCP}, {"udp", r.UDP}} {
		switch f.mode {
		case RoutingModeTUN, RoutingModeTProxy, RoutingModeDisable:
		case RoutingModeRedirect:
			issues = append(issues, fmt.Sprintf("routing.%s: redirect mode was removed; use tproxy", f.name))
		case "":
			issues = append(issues, fmt.Sprintf("routing.%s: mode is required (tun, tproxy or disable)", f.name))
		default:
			issues = append(issues, fmt.Sprintf("routing.%s: unknown mode %q (tun, tproxy or disable)", f.name, f.mode))
		}
	}
	if len(issues) == 0 && r.TCP != r.UDP {
		issues = append(issues, fmt.Sprintf("routing: tcp (%s) and udp (%s) must be the same single mode (tun, tproxy or disable)", r.TCP, r.UDP))
	}
	return issues
}
