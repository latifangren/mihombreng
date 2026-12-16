// Routing is a single mode for TCP+UDP. The config schema keeps tcp/udp
// fields for compatibility; the UI always writes both to the same value.
// Legacy mixed/redirect configs are migrated by the backend on load, and
// mirrored here so the select never shows a value it cannot represent.
export type RoutingMode = "tun" | "tproxy" | "disable";

export const ROUTING_MODES: RoutingMode[] = ["tun", "tproxy", "disable"];

export function routingModeOf(routing?: { TCP?: string; UDP?: string } | null): RoutingMode {
  const tcp = routing?.TCP;
  const udp = routing?.UDP;
  if (tcp === "tun" || udp === "tun") return "tun";
  if (tcp === "tproxy" || udp === "tproxy" || tcp === "redirect" || udp === "redirect") return "tproxy";
  if (tcp === "disable" || udp === "disable") return "disable";
  return "tun";
}
