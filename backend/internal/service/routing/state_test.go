package routing

import (
	"path/filepath"
	"testing"

	"mihombreng/pkg/config"
)

func TestInstalledStateRecordPersistClear(t *testing.T) {
	old := installedStatePath
	installedStatePath = filepath.Join(t.TempDir(), "state.json")
	defer func() { installedStatePath = old }()

	n := NewNftablesService()
	if st := n.InstalledState(); st.Present {
		t.Fatal("fresh service must have no installed state")
	}
	cfg := config.RoutingConfig{TCP: config.RoutingModeTUN, UDP: config.RoutingModeTUN, AGHFront: true}
	n.recordInstalled(cfg, true, "")
	st := n.InstalledState()
	if !st.Present || st.Mode != config.RoutingModeTUN || !st.AGHFront || !st.Healthy {
		t.Fatalf("installed state wrong: %+v", st)
	}
	// Survives controller restart (new instance loads from disk).
	n2 := NewNftablesService()
	if st2 := n2.InstalledState(); !st2.Present || st2.Mode != config.RoutingModeTUN {
		t.Fatalf("installed state not reloaded: %+v", st2)
	}
	if m := n2.InstalledRoutingState(); m["present"] != true || m["mode"] != "tun" {
		t.Fatalf("InstalledRoutingState map wrong: %v", m)
	}
	n2.clearInstalled()
	if st3 := NewNftablesService().InstalledState(); st3.Present {
		t.Fatal("cleared installed state must not reload")
	}
}
