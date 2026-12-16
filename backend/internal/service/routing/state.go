package routing

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"mihombreng/pkg/config"
	"mihombreng/pkg/logger"
)

// InstalledState records what routing state was last successfully
// installed AND passed its invariant (design §3: desired vs installed
// vs healthy). Health is never derived from config alone: if installed
// differs from desired, that is a visible error, not silence.
type InstalledState struct {
	Mode        config.RoutingMode `json:"mode"`
	AGHFront    bool               `json:"agh_front"`
	InstalledAt time.Time          `json:"installed_at"`
	Healthy     bool               `json:"healthy"`
	Detail      string             `json:"detail,omitempty"`
	// Present is false when nothing is installed (never set up, or
	// after CleanupAllRouting).
	Present bool `json:"present"`
}

// installedStatePath is a var so tests can point it at a temp file.
var installedStatePath = "/run/mihombreng-routing-state.json"

func (n *NftablesService) recordInstalled(cfg config.RoutingConfig, healthy bool, detail string) {
	mode, _ := config.NormalizeRouting(cfg)
	st := InstalledState{
		Mode: mode, AGHFront: cfg.AGHFront, InstalledAt: time.Now(),
		Healthy: healthy, Detail: detail, Present: true,
	}
	n.stateMu.Lock()
	n.installed = st
	n.stateMu.Unlock()
	if err := writeInstalledState(st); err != nil {
		logger.Warnf("routing state: persist installed state: %v", err)
	}
}

func (n *NftablesService) clearInstalled() {
	n.stateMu.Lock()
	n.installed = InstalledState{}
	n.stateMu.Unlock()
	_ = os.Remove(installedStatePath)
}

// InstalledState returns the recorded installed routing state, loading
// it from disk after a controller restart so the knowledge survives.
func (n *NftablesService) InstalledState() InstalledState {
	n.stateMu.Lock()
	defer n.stateMu.Unlock()
	if !n.installed.Present {
		if st, ok := readInstalledState(); ok {
			n.installed = st
		}
	}
	return n.installed
}

func writeInstalledState(st InstalledState) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(installedStatePath), 0755); err != nil {
		return err
	}
	tmp := installedStatePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, installedStatePath)
}

func readInstalledState() (InstalledState, bool) {
	data, err := os.ReadFile(installedStatePath)
	if err != nil {
		return InstalledState{}, false
	}
	var st InstalledState
	if err := json.Unmarshal(data, &st); err != nil || !st.Present {
		return InstalledState{}, false
	}
	return st, true
}

// InstalledRoutingState implements domain.NftablesService.
func (n *NftablesService) InstalledRoutingState() map[string]interface{} {
	st := n.InstalledState()
	return map[string]interface{}{
		"present": st.Present, "mode": string(st.Mode),
		"agh_front": st.AGHFront, "healthy": st.Healthy,
		"detail": st.Detail, "installed_at": st.InstalledAt,
	}
}

// RepairRouting is implemented in repair.go (stage 5 precise
// self-healing); declared here via the domain interface.
