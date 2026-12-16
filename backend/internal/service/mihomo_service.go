package service

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"mihombreng/internal/domain"
	"mihombreng/pkg/apperror"
	"mihombreng/pkg/config"
	"mihombreng/pkg/logger"

	"github.com/vishvananda/netlink"
)

// MihomoService owns the mihomo core process lifecycle.
//
// Locking model (audit 2026-12-16, temuan lifecycle 3-4):
//   - lifecycleMu serializes every lifecycle operation end to end:
//     Start/Stop/Restart/RestartWithPreviousRouting/UpdateAppConfig/
//     RestoreState, the SetupRouting/CleanupAllRouting calls made on
//     behalf of those operations, crash auto-restart and the health
//     check's routing re-apply. HTTP handlers, the scheduled restart,
//     config updates and diagnostics recovery all funnel through the
//     public methods, so they can no longer interleave.
//   - The *Locked helpers assume lifecycleMu is already held; Restart
//     is stopLocked+startLocked and therefore cannot deadlock on itself.
//   - mu guards the small mutable state fields (cmd, health, counters)
//     and, within this service, reads/writes of appConfig.Mihomo.
//     Callers outside this package still share the *config.Config
//     pointer; GetAppConfig returns a copy so readers here never alias
//     the live struct.
type MihomoService struct {
	appConfig       *config.Config
	configPath      string
	nftablesService domain.NftablesService

	lifecycleMu sync.Mutex

	mu                       sync.RWMutex
	startTime                time.Time
	routingHealthy           bool
	routingError             string
	routingLatency           int64
	routingCheckStop         chan struct{}
	cmd                      *exec.Cmd
	cmdDone                  chan struct{}
	isStopping               bool
	lastScheduledRestartDate string
	crashAttempts            int
	autoRestartGen           uint64
	lastReapply              time.Time

	// Tunables as fields so tests can shrink them.
	stopGrace        time.Duration
	readyTimeout     time.Duration
	crashBackoffBase time.Duration
	reapplyDebounce  time.Duration
}

const (
	maxCrashAttempts  = 5
	crashStableUptime = 60 * time.Second
)

func NewMihomoService(appConfig *config.Config, configPath string, nftablesService domain.NftablesService) *MihomoService {
	return &MihomoService{
		appConfig:        appConfig,
		configPath:       configPath,
		nftablesService:  nftablesService,
		routingHealthy:   true,
		stopGrace:        8 * time.Second,
		readyTimeout:     10 * time.Second,
		crashBackoffBase: 5 * time.Second,
		reapplyDebounce:  60 * time.Second,
	}
}

// --- config snapshots -------------------------------------------------------

func copyMihomoConfig(in config.MihomoConfig) config.MihomoConfig {
	out := in
	out.Routing.BypassMACs = append([]string(nil), in.Routing.BypassMACs...)
	out.Routing.BypassIPs = append([]string(nil), in.Routing.BypassIPs...)
	out.Routing.BypassIP6s = append([]string(nil), in.Routing.BypassIP6s...)
	return out
}

func (s *MihomoService) cfgSnapshot() config.MihomoConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return copyMihomoConfig(s.appConfig.Mihomo)
}

// GetAppConfig returns a copy; mutating it does not affect the live config.
func (s *MihomoService) GetAppConfig() *config.MihomoConfig {
	cfg := s.cfgSnapshot()
	return &cfg
}

func pidFilePath(cfg config.MihomoConfig) string {
	return filepath.Join(cfg.WorkingDir, "mihomo.pid")
}

func readPidFile(cfg config.MihomoConfig) (int, bool) {
	data, err := os.ReadFile(pidFilePath(cfg))
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

// --- process identity -------------------------------------------------------

func resolveExePath(p string) string {
	if p == "" {
		return ""
	}
	if !strings.Contains(p, "/") {
		if looked, err := exec.LookPath(p); err == nil {
			p = looked
		}
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	return filepath.Clean(p)
}

// verifyPID reports whether pid is really the configured core binary.
// Primary check is /proc/<pid>/exe (symlinks resolved on both sides, a
// trailing " (deleted)" from a replaced binary is stripped). A core
// launched through a shebang wrapper/script has the interpreter as exe,
// so argv[0]/argv[1] from /proc/<pid>/cmdline matching the core path is
// accepted as a fallback. Anything else is treated as a reused/foreign
// PID and must never be signalled by us.
func verifyPID(pid int, corePath string) bool {
	if pid <= 0 || corePath == "" {
		return false
	}
	want := resolveExePath(corePath)
	if exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)); err == nil {
		exe = strings.TrimSuffix(exe, " (deleted)")
		if resolveExePath(exe) == want {
			return true
		}
	}
	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); err == nil {
		argv := strings.Split(strings.TrimRight(string(data), "\x00"), "\x00")
		for i, arg := range argv {
			if i > 1 {
				break
			}
			if arg != "" && resolveExePath(arg) == want {
				return true
			}
		}
	}
	return false
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	if err := proc.Signal(syscall.Signal(0)); err != nil {
		return false
	}
	// A zombie still answers signal 0; treat it as dead.
	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
		if idx := strings.LastIndex(string(data), ")"); idx >= 0 {
			fields := strings.Fields(string(data)[idx+1:])
			if len(fields) > 0 && fields[0] == "Z" {
				return false
			}
		}
	}
	return true
}

// GetStatus is a pure read: it never deletes the pidfile or mutates state
// (the old version removed the pidfile under a read lock). A pidfile
// pointing at a live but unverified process (PID reuse / foreign mihomo)
// reports "stopped" — that process is not ours to manage.
func (s *MihomoService) GetStatus() string {
	cfg := s.cfgSnapshot()
	pid, ok := readPidFile(cfg)
	if !ok {
		return "stopped"
	}
	if processAlive(pid) && verifyPID(pid, cfg.CorePath) {
		return "running"
	}
	return "stopped"
}

func (s *MihomoService) GetUptime() int64 {
	s.mu.RLock()
	start := s.startTime
	s.mu.RUnlock()
	if start.IsZero() || s.GetStatus() != "running" {
		return 0
	}
	return int64(time.Since(start).Seconds())
}

// terminatePID sends SIGTERM, waits up to stopGrace, then SIGKILL.
// Callers must have verified the PID first (or own the cmd). done, when
// non-nil, is closed by the Wait goroutine and shortens the wait.
func (s *MihomoService) terminatePID(pid int, done chan struct{}) {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		if !processAlive(pid) {
			return
		}
	}
	deadline := time.Now().Add(s.stopGrace)
	for time.Now().Before(deadline) {
		if done != nil {
			select {
			case <-done:
				return
			case <-time.After(50 * time.Millisecond):
			}
		} else {
			if !processAlive(pid) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	if processAlive(pid) {
		logger.Warnf("Mihomo (PID %d) did not exit within %s of SIGTERM, sending SIGKILL", pid, s.stopGrace)
		_ = proc.Kill()
		killDeadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(killDeadline) && processAlive(pid) {
			if done != nil {
				select {
				case <-done:
					return
				case <-time.After(50 * time.Millisecond):
				}
			} else {
				time.Sleep(50 * time.Millisecond)
			}
		}
	}
}

// stopProcessLocked terminates the tracked core, or a verified orphan from
// the pidfile, and removes the pidfile. An unverified live PID is left
// alone (never killall, never signal a foreign process); only the stale
// pidfile pointing at it is dropped. Reports whether our core was running.
// Assumes lifecycleMu held.
func (s *MihomoService) stopProcessLocked(cfg config.MihomoConfig) bool {
	s.mu.Lock()
	cmd, done := s.cmd, s.cmdDone
	s.isStopping = true
	s.cmd, s.cmdDone = nil, nil
	s.startTime = time.Time{}
	s.mu.Unlock()

	wasRunning := false
	if cmd != nil && cmd.Process != nil {
		wasRunning = processAlive(cmd.Process.Pid)
		s.terminatePID(cmd.Process.Pid, done)
	} else if pid, ok := readPidFile(cfg); ok {
		switch {
		case processAlive(pid) && verifyPID(pid, cfg.CorePath):
			wasRunning = true
			s.terminatePID(pid, nil)
		case processAlive(pid):
			logger.Warnf("Pidfile PID %d is not the configured core (%s); leaving that process alone", pid, cfg.CorePath)
		}
	}
	if err := os.Remove(pidFilePath(cfg)); err != nil && !errors.Is(err, os.ErrNotExist) {
		logger.Warnf("Failed to remove pidfile: %v", err)
	}
	return wasRunning
}

// --- crash handling ---------------------------------------------------------

// handleUnexpectedExit runs from the Wait goroutine of a core process.
// Exits of a superseded cmd (fast restart) and intentional stops are
// ignored: only the currently tracked cmd can trigger auto-restart.
// Auto-restart uses exponential backoff with a bounded number of
// attempts; the counter resets after the core ran stably (>60s) or on a
// manual Start/Restart.
func (s *MihomoService) handleUnexpectedExit(cmd *exec.Cmd, err error) {
	s.mu.Lock()
	if cmd != s.cmd || s.isStopping {
		s.mu.Unlock()
		return
	}
	uptime := time.Since(s.startTime)
	s.cmd, s.cmdDone = nil, nil
	s.startTime = time.Time{}
	if uptime > crashStableUptime {
		s.crashAttempts = 0
	}
	cfg := copyMihomoConfig(s.appConfig.Mihomo)
	gen := s.autoRestartGen
	attempt := s.crashAttempts
	enabled := cfg.AutoRestart && cfg.AutoRestartOpts.OnCrash
	if enabled {
		s.crashAttempts++
	}
	s.mu.Unlock()

	logger.Warnf("Mihomo process exited unexpectedly after %s: %v", uptime.Round(time.Second), err)
	s.stopRoutingHealthCheck()
	if pid, ok := readPidFile(cfg); ok && cmd.Process != nil && pid == cmd.Process.Pid {
		_ = os.Remove(pidFilePath(cfg))
	}

	if !enabled {
		return
	}
	if attempt >= maxCrashAttempts {
		logger.Errorf("AutoRestart on crash: giving up after %d attempts", maxCrashAttempts)
		return
	}
	delay := s.crashBackoffBase << attempt
	if delay > 120*time.Second {
		delay = 120 * time.Second
	}
	logger.Infof("AutoRestart on crash: attempt %d/%d in %s", attempt+1, maxCrashAttempts, delay)
	go func() {
		time.Sleep(delay)
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
		s.mu.Lock()
		stale := gen != s.autoRestartGen || s.isStopping || s.cmd != nil
		s.mu.Unlock()
		if stale {
			return // a manual Start/Stop superseded this restart
		}
		if err := s.restartLocked(cfg, false); err != nil {
			logger.Errorf("AutoRestart on crash failed: %v", err)
		}
	}()
}

// --- lifecycle (public, serialized) -----------------------------------------

func (s *MihomoService) Start() error {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	return s.startLocked(true)
}

func (s *MihomoService) Stop(saveState bool) error {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	return s.stopLocked(saveState)
}

func (s *MihomoService) Restart() error {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	return s.restartLocked(s.cfgSnapshot(), true)
}

func (s *MihomoService) RestartWithPreviousRouting(previousRouting config.RoutingConfig) error {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	previous := s.cfgSnapshot()
	previous.Routing = previousRouting
	return s.restartLocked(previous, true)
}

// UpdateAppConfig swaps the config under lock and restarts a running core
// with the new settings. The previous routing is what gets cleaned up.
func (s *MihomoService) UpdateAppConfig(newConfig *config.MihomoConfig) error {
	if newConfig == nil {
		return fmt.Errorf("new config is nil")
	}
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	previous := s.cfgSnapshot()
	s.mu.Lock()
	s.appConfig.Mihomo = copyMihomoConfig(*newConfig)
	s.mu.Unlock()
	if s.GetStatus() == "running" {
		return s.restartLocked(previous, true)
	}
	// Core stopped: only config changes; the full transaction runs at
	// next start and installed state stays whatever it was.
	return nil
}

// RestoreState runs once at controller startup.
//
// Orphan policy (explicit choice, audit temuan 5): if a verified core from
// a previous controller incarnation is still alive and AutoStart is on, we
// do NOT adopt it — its routing state is unknown (the old code cleaned
// routing unconditionally in main and then never re-applied it). Instead
// startLocked terminates the verified orphan (SIGTERM grace) and starts
// clean, so core + routing are always installed as one unit. If AutoStart
// is off, a live orphan is left completely alone.
func (s *MihomoService) RestoreState() error {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	cfg := s.cfgSnapshot()
	if !cfg.AutoStart {
		if s.GetStatus() == "running" {
			logger.Warn("Auto-start disabled but a verified mihomo core is running; leaving it and its routing untouched")
		} else {
			logger.Debug("Auto-start is disabled")
		}
		return nil
	}
	s.mu.RLock()
	tracked := s.cmd != nil
	s.mu.RUnlock()
	if tracked && s.GetStatus() == "running" {
		s.startRoutingHealthCheck()
		return nil
	}
	if s.GetStatus() == "running" {
		logger.Info("Verified orphan mihomo core found at startup; restarting clean so routing is re-applied")
	} else {
		logger.Info("Auto-start enabled and mihomo stopped; starting")
	}
	return s.startLocked(true)
}

// --- lifecycle (internal, lifecycleMu held) ---------------------------------

func (s *MihomoService) startLocked(resetCrash bool) error {
	logger.Info("Starting mihomo service")
	s.mu.Lock()
	s.autoRestartGen++ // invalidate any pending crash restart
	if resetCrash {
		s.crashAttempts = 0
	}
	s.mu.Unlock()
	cfg := s.cfgSnapshot()

	// Terminate a tracked core or verified orphan first; foreign PIDs in
	// the pidfile are never signalled and there is no killall fallback.
	s.stopProcessLocked(cfg)

	if err := s.adjustMihomoConfig(cfg); err != nil {
		return fmt.Errorf("failed to adjust mihomo config: %w", err)
	}
	if err := s.preflightCoreConfig(cfg); err != nil {
		return err
	}
	if cfg.LogFile != "" {
		if err := os.Remove(cfg.LogFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			logger.Warnf("Failed to clear old log file: %v", err)
		}
	}

	cmd := exec.Command(cfg.CorePath, "-d", cfg.WorkingDir, "-f", cfg.ConfigPath)
	if cfg.LogFile != "" {
		logFile, err := os.OpenFile(cfg.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			return fmt.Errorf("failed to open log file: %w", err)
		}
		defer logFile.Close()
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start mihomo: %w", err)
	}
	done := make(chan struct{})
	s.mu.Lock()
	s.startTime = time.Now()
	s.cmd = cmd
	s.cmdDone = done
	s.isStopping = false
	s.mu.Unlock()
	go func(c *exec.Cmd) {
		err := c.Wait()
		close(done)
		s.handleUnexpectedExit(c, err)
	}(cmd)
	logger.Infof("Mihomo process started (PID: %d)", cmd.Process.Pid)

	// abort tears the just-started core down without triggering the crash
	// auto-restart: isStopping is set and cmd untracked before signalling.
	abort := func(cause error) error {
		s.mu.Lock()
		s.isStopping = true
		if s.cmd == cmd {
			s.cmd, s.cmdDone = nil, nil
		}
		s.startTime = time.Time{}
		s.mu.Unlock()
		s.terminatePID(cmd.Process.Pid, done)
		_ = os.Remove(pidFilePath(cfg))
		return cause
	}

	if err := os.WriteFile(pidFilePath(cfg), []byte(strconv.Itoa(cmd.Process.Pid)), 0644); err != nil {
		return abort(fmt.Errorf("failed to write pid file: %w", err))
	}

	if shouldSetupRoutingFor(cfg.Routing) {
		if err := s.waitForMihomoReady(cfg, cmd, done); err != nil {
			return abort(fmt.Errorf("mihomo not ready: %w", err))
		}
	}
	// SetupRouting runs for every mode including Disable: Disable must
	// prove no leftover state (negative invariant) and AGH-front must
	// ensure DHCP option 6 regardless of routing mode.
	if err := s.nftablesService.SetupRouting(s.routingWithCorePorts(cfg)); err != nil {
		if cleanupErr := s.nftablesService.CleanupAllRouting(); cleanupErr != nil {
			logger.Warnf("Routing cleanup after failed setup: %v", cleanupErr)
		}
		return abort(fmt.Errorf("failed to setup routing: %w", err))
	}

	s.mu.Lock()
	s.appConfig.Mihomo.AutoStart = true
	s.mu.Unlock()
	if err := s.appConfig.Save(s.configPath); err != nil {
		logger.Warnf("Failed to save auto_start state: %v", err)
	}
	logger.Info("Mihomo service started successfully")
	s.startRoutingHealthCheck()
	return nil
}

func (s *MihomoService) stopLocked(saveState bool) error {
	logger.Info("Stopping mihomo service")
	s.mu.Lock()
	s.autoRestartGen++ // cancel any pending crash restart
	s.mu.Unlock()
	s.stopRoutingHealthCheck()
	cfg := s.cfgSnapshot()
	wasRunning := s.stopProcessLocked(cfg)

	// Always clean our own routing tables, even if the core had already
	// crashed: leftover tproxy/redirect tables blackhole traffic. The
	// cleanup itself is narrow (own tables + exact legacy TUN rules), so
	// this is safe when routing was disabled too.
	if err := s.nftablesService.CleanupAllRouting(); err != nil {
		logger.Warnf("Routing cleanup on stop: %v", err)
	}

	if saveState {
		s.mu.Lock()
		s.appConfig.Mihomo.AutoStart = false
		s.mu.Unlock()
		if err := s.appConfig.Save(s.configPath); err != nil {
			logger.Warnf("Failed to save auto_start state: %v", err)
		}
	}
	if !wasRunning {
		logger.Warn("Mihomo was not running")
		return apperror.NotRunning("mihomo is not running")
	}
	logger.Info("Mihomo service stopped successfully")
	return nil
}

// restartLocked is the mode-switch transaction (design §5): stop core
// + cleanup installed routing, adjust + start with desired config,
// SetupRouting verifies the final invariant. Any failure rolls back
// the FULL previous config (not only routing) and restarts with it.
func (s *MihomoService) restartLocked(previous config.MihomoConfig, resetCrash bool) error {
	logger.Info("Restarting mihomo service")
	desired := s.cfgSnapshot()
	logger.Infof("Routing transaction: %s/agh=%v -> %s/agh=%v",
		previous.Routing.TCP, previous.Routing.AGHFront, desired.Routing.TCP, desired.Routing.AGHFront)
	if err := s.stopLocked(false); err != nil && s.GetStatus() != "stopped" {
		return fmt.Errorf("failed to stop mihomo: %w", err)
	}
	if err := s.startLocked(resetCrash); err != nil {
		logger.Errorf("Start with new config failed, rolling back full config: %v", err)
		s.mu.Lock()
		s.appConfig.Mihomo = copyMihomoConfig(previous)
		s.mu.Unlock()
		if saveErr := s.appConfig.Save(s.configPath); saveErr != nil {
			logger.Warnf("Failed to save rolled-back config: %v", saveErr)
		}
		_ = s.stopLocked(false)
		if rollbackErr := s.startLocked(resetCrash); rollbackErr != nil {
			logger.Errorf("Rollback start also failed: %v", rollbackErr)
		}
		return fmt.Errorf("failed to start with new config: %w (rolled back to previous config)", err)
	}
	return nil
}

func shouldSetupRoutingFor(routing config.RoutingConfig) bool {
	return routing.TCP != config.RoutingModeDisable || routing.UDP != config.RoutingModeDisable
}

// waitForMihomoReady waits for the core process, the TUN interface (TUN
// mode; routing must not be installed before it exists) and, when the
// controller API URL parses, for the external-controller to answer.
// Limit: APIURL is derived from the core config at load time and defaults
// to 127.0.0.1:9090 when external-controller is absent, so an API that
// never answers only logs a warning instead of failing the start — the
// process + TUN checks are the hard gate.
func (s *MihomoService) waitForMihomoReady(cfg config.MihomoConfig, cmd *exec.Cmd, done chan struct{}) error {
	needTUN := cfg.Routing.TCP == config.RoutingModeTUN || cfg.Routing.UDP == config.RoutingModeTUN
	tunDevice := cfg.Routing.TunDevice
	if tunDevice == "" {
		tunDevice = "Meta"
	}
	apiBase := ""
	if u, err := url.Parse(cfg.APIURL); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		apiBase = strings.TrimRight(cfg.APIURL, "/")
	}
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(s.readyTimeout)
	for {
		select {
		case <-done:
			return fmt.Errorf("mihomo process exited during startup")
		default:
		}
		tunOK := true
		if needTUN {
			_, err := netlink.LinkByName(tunDevice)
			tunOK = err == nil
		}
		apiOK := apiBase == ""
		if !apiOK {
			req, err := http.NewRequest(http.MethodGet, apiBase+"/version", nil)
			if err == nil {
				if cfg.APISecret != "" {
					req.Header.Set("Authorization", "Bearer "+cfg.APISecret)
				}
				if resp, err := client.Do(req); err == nil {
					resp.Body.Close()
					// 401 still proves the controller is up.
					apiOK = resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusUnauthorized
				}
			}
		}
		if tunOK && apiOK {
			logger.Info("Mihomo is ready")
			return nil
		}
		if time.Now().After(deadline) {
			if tunOK && !apiOK {
				logger.Warnf("Controller API at %s did not answer within %s; continuing (process/TUN are up)", apiBase, s.readyTimeout)
				return nil
			}
			if needTUN && !tunOK {
				return apperror.Timeout("timeout waiting for TUN interface")
			}
			return apperror.Timeout("timeout waiting for mihomo to be ready")
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// adjustMihomoConfig aligns the core YAML with the selected routing mode.
// In TUN mode Mihomo's own auto-route owns policy routing, so
// auto-route/auto-detect-interface are forced on and mihombreng installs
// no mark/table/fw4 rules of its own. dns-hijack is left exactly as
// the user configured it, except in AGH-front mode where it is removed:
// hijacking client DNS to Mihomo would bypass AdGuard Home filtering.
func (s *MihomoService) adjustMihomoConfig(cfg config.MihomoConfig) error {
	needTUN := cfg.Routing.TCP == config.RoutingModeTUN || cfg.Routing.UDP == config.RoutingModeTUN
	data, err := os.ReadFile(cfg.ConfigPath)
	if err != nil {
		return fmt.Errorf("failed to read mihomo config: %w", err)
	}
	out := string(data)
	if needTUN {
		device := cfg.Routing.TunDevice
		if device == "" {
			device = "Meta"
		}
		stack := cfg.Routing.TunStack
		if stack == "" {
			stack = "system"
		}
		out = ensureTUNEnabled(out, device, stack)
		if len(cfg.Routing.BypassMACs)+len(cfg.Routing.BypassIPs)+len(cfg.Routing.BypassIP6s) > 0 {
			logger.Warn("Bypass MAC/IP lists are not applied in TUN mode (Mihomo auto-route owns routing); use tun.route-exclude-address in the core config")
		}
	} else {
		out = ensureTUNDisabled(out)
	}
	if cfg.Routing.TCP == config.RoutingModeTProxy {
		out = ensureTopLevelKey(out, "tproxy-port", "7894")
		out = ensureTopLevelKey(out, "routing-mark", "256")
	}
	out = applyAGHFrontDNSHijack(out, cfg)
	if out == string(data) {
		return nil
	}
	if err := os.WriteFile(cfg.ConfigPath, []byte(out), 0644); err != nil {
		return fmt.Errorf("failed to write mihomo config: %w", err)
	}
	return nil
}

// tunSectionBounds returns [start,end) line indexes of the top-level
// "tun:" block, or (-1,-1). Flow-style "tun: {...}" is not rewritten.
func tunSectionBounds(lines []string) (int, int) {
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "tun:" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			start = i
			break
		}
	}
	if start < 0 {
		return -1, -1
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if lines[i][0] != ' ' && lines[i][0] != '\t' {
			end = i
			break
		}
	}
	return start, end
}

func ensureTUNEnabled(cfgText, deviceName, stackType string) string {
	desired := []struct{ key, value string }{
		{"enable", "true"},
		{"device", deviceName},
		{"stack", stackType},
		{"auto-route", "true"},
		{"auto-detect-interface", "true"},
	}
	lines := strings.Split(cfgText, "\n")
	start, end := tunSectionBounds(lines)
	if start < 0 {
		var b strings.Builder
		b.WriteString(strings.TrimRight(cfgText, "\n"))
		b.WriteString("\ntun:\n")
		for _, d := range desired {
			b.WriteString("  " + d.key + ": " + d.value + "\n")
		}
		return b.String()
	}
	indent := "  "
	seen := map[string]bool{}
	for i := start + 1; i < end; i++ {
		trimmed := strings.TrimSpace(lines[i])
		for _, d := range desired {
			if strings.HasPrefix(trimmed, d.key+":") {
				indent = lines[i][:len(lines[i])-len(strings.TrimLeft(lines[i], " \t"))]
				lines[i] = indent + d.key + ": " + d.value
				seen[d.key] = true
			}
		}
	}
	var missing []string
	for _, d := range desired {
		if !seen[d.key] {
			missing = append(missing, indent+d.key+": "+d.value)
		}
	}
	if len(missing) > 0 {
		lines = append(lines[:start+1], append(missing, lines[start+1:]...)...)
	}
	return strings.Join(lines, "\n")
}

func ensureTUNDisabled(cfgText string) string {
	lines := strings.Split(cfgText, "\n")
	start, end := tunSectionBounds(lines)
	if start < 0 {
		return cfgText
	}
	for i := start + 1; i < end; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "enable:") {
			indent := lines[i][:len(lines[i])-len(strings.TrimLeft(lines[i], " \t"))]
			lines[i] = indent + "enable: false"
		}
	}
	return strings.Join(lines, "\n")
}

func (s *MihomoService) GetLogs(lines int) ([]string, error) {
	logFile := s.cfgSnapshot().LogFile
	if logFile == "" {
		return nil, apperror.NotConfigured("log file not configured")
	}
	data, err := os.ReadFile(logFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read log file: %w", err)
	}
	allLines := strings.Split(string(data), "\n")
	start := 0
	if len(allLines) > lines {
		start = len(allLines) - lines
	}
	return allLines[start:], nil
}

func (s *MihomoService) ClearLogs() error {
	logFile := s.cfgSnapshot().LogFile
	if logFile == "" {
		return apperror.NotConfigured("log file not configured")
	}
	file, err := os.OpenFile(logFile, os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return apperror.Wrapf(err, apperror.KindInternal, "failed to clear log file")
	}
	defer file.Close()
	return nil
}

func (s *MihomoService) ValidateRouting(routingConfig config.RoutingConfig) (bool, []string) {
	return s.nftablesService.ValidateRouting(routingConfig)
}

func (s *MihomoService) GetDetailedHealth() map[string]interface{} {
	cfg := s.cfgSnapshot()
	return s.nftablesService.GetHealthDetails(s.routingWithCorePorts(cfg))
}

func (s *MihomoService) GetRoutingHealth() (bool, string, int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.routingHealthy, s.routingError, s.routingLatency
}

func (s *MihomoService) startRoutingHealthCheck() {
	s.mu.Lock()
	if s.routingCheckStop != nil {
		s.mu.Unlock()
		return
	}
	s.routingCheckStop = make(chan struct{})
	stopChan := s.routingCheckStop
	s.mu.Unlock()
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		// Fast TUN device watcher: core restart recreates the device;
		// detect disappearance/reappearance within seconds instead of
		// waiting for the health tick (Nikki hotplug lesson).
		watch := time.NewTicker(2 * time.Second)
		defer watch.Stop()
		tunWasPresent := true
		s.checkRoutingHealth()
		for {
			select {
			case <-ticker.C:
				s.checkRoutingHealth()
			case <-watch.C:
				cfg := s.cfgSnapshot()
				if cfg.Routing.TCP != config.RoutingModeTUN {
					continue
				}
				dev := cfg.Routing.TunDevice
				if dev == "" {
					dev = "Meta"
				}
				_, err := netlink.LinkByName(dev)
				present := err == nil
				if present != tunWasPresent {
					tunWasPresent = present
					logger.Warnf("TUN device %s presence changed: present=%v; checking routing health", dev, present)
					s.checkRoutingHealth()
				}
			case <-stopChan:
				return
			}
		}
	}()
}

func (s *MihomoService) stopRoutingHealthCheck() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.routingCheckStop != nil {
		close(s.routingCheckStop)
		s.routingCheckStop = nil
	}
}

func (s *MihomoService) setHealth(healthy bool, errText string, latency int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.routingCheckStop == nil {
		return // superseded by a stop while checking
	}
	s.routingHealthy = healthy
	s.routingError = errText
	s.routingLatency = latency
}

// checkRoutingHealth verifies routing invariants (core alive; TUN
// interface present in TUN mode; our own nft table present in
// tproxy/redirect mode) instead of trusting an outbound HTTP probe from
// the router, which stayed green while client forwarding was dead. The
// HTTP probe remains as latency info only. A violated invariant with a
// running core triggers one idempotent re-apply through the lifecycle
// lock, debounced so a persistent failure cannot loop.
func (s *MihomoService) checkRoutingHealth() {
	cfg := s.cfgSnapshot()

	if cfg.AutoRestart && cfg.AutoRestartOpts.ScheduleEnabled {
		if schedTime := strings.TrimSpace(cfg.AutoRestartOpts.ScheduleTime); schedTime != "" {
			now := time.Now()
			today, currentTime := now.Format("2006-01-02"), now.Format("15:04")
			s.mu.Lock()
			due := currentTime == schedTime && s.lastScheduledRestartDate != today
			if due {
				s.lastScheduledRestartDate = today
			}
			s.mu.Unlock()
			if due {
				logger.Infof("Triggering scheduled auto-restart at %s", currentTime)
				go func() {
					if err := s.Restart(); err != nil {
						logger.Errorf("Scheduled auto-restart failed: %v", err)
					}
				}()
				return
			}
		}
	}

	if s.GetStatus() != "running" {
		s.setHealth(false, "mihomo core is not running", 0)
		return
	}

	ok, detail, checkable := s.nftablesService.RoutingInvariant(s.routingWithCorePorts(cfg))

	client := &http.Client{Timeout: 5 * time.Second}
	start := time.Now()
	resp, httpErr := client.Get("http://cp.cloudflare.com/generate_204")
	latency := time.Since(start).Milliseconds()
	latencyNote := ""
	if httpErr != nil {
		latencyNote = fmt.Sprintf("outbound probe failed: %v", httpErr)
		latency = 0
	} else {
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 400 {
			latencyNote = fmt.Sprintf("outbound probe returned status %d", resp.StatusCode)
			latency = 0
		}
	}

	if ok && cfg.Routing.AGHFront {
		// Core is running here, so AGH's upstream exists and the probe
		// is meaningful. Dead AGH = health red, never a routing repair
		// and never a setup gate (deadlock, live 2026-12-16).
		if aghOK, aghDetail := s.nftablesService.AGHAnswering(); !aghOK {
			logger.Warnf("AGH health probe failed: %s", aghDetail)
			s.setHealth(false, aghDetail, latency)
			return
		}
	}
	if ok {
		s.setHealth(true, latencyNote, latency)
		return
	}
	logger.Warnf("Routing invariant violated: %s", detail)
	s.setHealth(false, detail, latency)
	if checkable && !strings.HasPrefix(detail, "agh-not-answering") {
		s.maybeReapplyRouting(cfg, detail)
	}
}

func (s *MihomoService) maybeReapplyRouting(cfg config.MihomoConfig, detail string) {
	s.mu.Lock()
	if time.Since(s.lastReapply) < s.reapplyDebounce {
		s.mu.Unlock()
		return
	}
	s.lastReapply = time.Now()
	s.mu.Unlock()

	if !s.lifecycleMu.TryLock() {
		return // a lifecycle operation is in flight; next tick re-checks
	}
	defer s.lifecycleMu.Unlock()
	if s.GetStatus() != "running" {
		return
	}
	if ok, _, _ := s.nftablesService.RoutingInvariant(s.routingWithCorePorts(cfg)); ok {
		return
	}
	// A missing TUN interface cannot be fixed by re-applying our rules —
	// Mihomo auto-route owns it. Only a core restart helps, and only when
	// the user opted into restart-on-routing-failure.
	if strings.HasPrefix(detail, "tun-interface-missing") || strings.HasPrefix(detail, "tun-auto-route-missing") {
		if cfg.AutoRestart && cfg.AutoRestartOpts.OnRoutingFailure {
			logger.Warn("TUN interface missing; restarting core (OnRoutingFailure)")
			if err := s.restartLocked(cfg, false); err != nil {
				logger.Errorf("Restart on routing failure failed: %v", err)
			}
		} else {
			logger.Warn("TUN interface missing; not restarting (OnRoutingFailure disabled)")
		}
		return
	}
	// Precise repair: only the state named by the invariant detail,
	// no cleanup-first blackhole window (design stage 5).
	logger.Infof("Repairing routing after invariant violation: %s", detail)
	if err := s.nftablesService.RepairRouting(s.routingWithCorePorts(cfg), detail); err != nil {
		logger.Errorf("Routing repair failed: %v", err)
	}
}

// stripDNSHijack removes the tun.dns-hijack key and its list items.
func stripDNSHijack(cfgText string) string {
	lines := strings.Split(cfgText, "\n")
	start, end := tunSectionBounds(lines)
	if start < 0 {
		return cfgText
	}
	var out []string
	out = append(out, lines[:start+1]...)
	skipping := false
	hijackIndent := -1
	for i := start + 1; i < end; i++ {
		trimmed := strings.TrimSpace(lines[i])
		indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " \t"))
		if skipping {
			// List items / deeper-indented lines belong to dns-hijack.
			if trimmed == "" || indent > hijackIndent || strings.HasPrefix(trimmed, "- ") {
				continue
			}
			skipping = false
		}
		if strings.HasPrefix(trimmed, "dns-hijack:") {
			// Inline value (dns-hijack: [any:53]) is a single line.
			skipping = true
			hijackIndent = indent
			continue
		}
		out = append(out, lines[i])
	}
	out = append(out, lines[end:]...)
	return strings.Join(out, "\n")
}

// --- AGH-front dns-hijack two-way (design §6) -------------------------------
//
// AGH-front strips tun.dns-hijack (it would bypass AGH filtering).
// The user's original lines are saved next to the core config so
// turning AGH-front off restores them exactly; the old one-way strip
// permanently changed DNS behaviour.

func dnsHijackStatePath(cfg config.MihomoConfig) string {
	return filepath.Join(cfg.WorkingDir, "dns-hijack.state")
}

// extractDNSHijack returns the dns-hijack block lines from tun section.
func extractDNSHijack(cfgText string) []string {
	lines := strings.Split(cfgText, "\n")
	start, end := tunSectionBounds(lines)
	if start < 0 {
		return nil
	}
	var block []string
	capturing := false
	hijackIndent := -1
	for i := start + 1; i < end; i++ {
		trimmed := strings.TrimSpace(lines[i])
		indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " \t"))
		if capturing {
			if trimmed == "" || indent > hijackIndent || strings.HasPrefix(trimmed, "- ") {
				block = append(block, lines[i])
				continue
			}
			break
		}
		if strings.HasPrefix(trimmed, "dns-hijack:") {
			capturing = true
			hijackIndent = indent
			block = append(block, lines[i])
		}
	}
	return block
}

func applyAGHFrontDNSHijack(cfgText string, cfg config.MihomoConfig) string {
	statePath := dnsHijackStatePath(cfg)
	if cfg.Routing.AGHFront {
		if block := extractDNSHijack(cfgText); len(block) > 0 {
			if err := os.WriteFile(statePath, []byte(strings.Join(block, "\n")+"\n"), 0600); err != nil {
				logger.Warnf("AGH-front: save original dns-hijack: %v", err)
			}
		}
		return stripDNSHijack(cfgText)
	}
	// AGH-front off: restore saved dns-hijack if currently absent.
	data, err := os.ReadFile(statePath)
	if err != nil {
		return cfgText
	}
	if len(extractDNSHijack(cfgText)) > 0 {
		_ = os.Remove(statePath)
		return cfgText
	}
	lines := strings.Split(cfgText, "\n")
	start, _ := tunSectionBounds(lines)
	if start < 0 {
		return cfgText
	}
	block := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	out := append([]string{}, lines[:start+1]...)
	out = append(out, block...)
	out = append(out, lines[start+1:]...)
	_ = os.Remove(statePath)
	logger.Info("AGH-front off: restored original tun.dns-hijack")
	return strings.Join(out, "\n")
}

// corePorts parses tproxy-port and dns.listen port from core YAML so
// routing setup/invariant use the ports the core actually listens on.
func corePorts(cfgText string) (tproxyPort, dnsPort int) {
	lines := strings.Split(cfgText, "\n")
	inDNS := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if len(line) > 0 && line[0] != ' ' && line[0] != '\t' {
			inDNS = trimmed == "dns:"
			if v, ok := strings.CutPrefix(trimmed, "tproxy-port:"); ok {
				tproxyPort, _ = strconv.Atoi(strings.TrimSpace(v))
			}
			continue
		}
		if inDNS {
			if v, ok := strings.CutPrefix(trimmed, "listen:"); ok {
				v = strings.Trim(strings.TrimSpace(v), `"'`)
				if idx := strings.LastIndex(v, ":"); idx >= 0 {
					dnsPort, _ = strconv.Atoi(v[idx+1:])
				}
			}
		}
	}
	return tproxyPort, dnsPort
}

// routingWithCorePorts fills runtime TProxy/DNS ports from core YAML.
func (s *MihomoService) routingWithCorePorts(cfg config.MihomoConfig) config.RoutingConfig {
	routing := cfg.Routing
	if data, err := os.ReadFile(cfg.ConfigPath); err == nil {
		routing.TProxyPort, routing.DNSPort = corePorts(string(data))
	}
	return routing
}

// ensureTopLevelKey sets a top-level scalar key in core YAML.
func ensureTopLevelKey(cfgText, key, value string) string {
	lines := strings.Split(cfgText, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, key+":") {
			lines[i] = key + ": " + value
			return strings.Join(lines, "\n")
		}
	}
	return key + ": " + value + "\n" + cfgText
}

// preflightCoreConfig runs `mihomo -t` on the adjusted config before
// any state changes (design §5 step 3). A core binary that does not
// support -t (very old) is reported, not silently skipped, unless it
// is missing entirely (start will fail with a clearer error).
func (s *MihomoService) preflightCoreConfig(cfg config.MihomoConfig) error {
	if _, err := os.Stat(cfg.CorePath); err != nil {
		return nil
	}
	out, err := exec.Command(cfg.CorePath, "-t", "-d", cfg.WorkingDir, "-f", cfg.ConfigPath).CombinedOutput()
	if err != nil {
		return fmt.Errorf("preflight: core config test failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
