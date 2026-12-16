package service

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"mihombreng/pkg/config"
)

type fakeRouting struct {
	mu        sync.Mutex
	setups    int
	cleanups  int
	setupErr  error
	invariant func(config.RoutingConfig) (bool, string, bool)
	aghErr    string
}

func (f *fakeRouting) SetupRouting(rc config.RoutingConfig) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setups++
	if rc.TCP == config.RoutingModeTProxy {
		return f.setupErr
	}
	return nil
}
func (f *fakeRouting) CleanupAllRouting() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleanups++
	return nil
}
func (f *fakeRouting) IsTUNRoutingActive() bool { return false }
func (f *fakeRouting) ValidateRouting(config.RoutingConfig) (bool, []string) {
	return true, nil
}
func (f *fakeRouting) GetHealthDetails(config.RoutingConfig) map[string]interface{} {
	return map[string]interface{}{}
}
func (f *fakeRouting) InstalledRoutingState() map[string]interface{} {
	return map[string]interface{}{"present": false}
}
func (f *fakeRouting) RepairRouting(config.RoutingConfig, string) error { return nil }
func (f *fakeRouting) AGHAnswering() (bool, string) {
	if f.aghErr != "" {
		return false, f.aghErr
	}
	return true, ""
}
func (f *fakeRouting) RoutingInvariant(rc config.RoutingConfig) (bool, string, bool) {
	if f.invariant != nil {
		return f.invariant(rc)
	}
	return true, "", true
}

// newTestService builds a service around a fake core shell script.
// The script appends to countFile on every start, exits immediately if
// crashFile exists, otherwise loops and records SIGTERM in termFile.
func newTestService(t *testing.T) (svc *MihomoService, dir, countFile, crashFile, termFile string) {
	t.Helper()
	dir = t.TempDir()
	countFile = filepath.Join(dir, "starts")
	crashFile = filepath.Join(dir, "crash")
	termFile = filepath.Join(dir, "term")
	corePath := filepath.Join(dir, "fake-mihomo")
	script := fmt.Sprintf(`#!/bin/sh
if [ "$1" = "-t" ]; then exit 0; fi
echo start >> %q
if [ -f %q ]; then exit 1; fi
trap 'echo term >> %q; exit 0' TERM
touch %q
while true; do sleep 0.05; done
`, countFile, crashFile, termFile, termFile+".ready")
	if err := os.WriteFile(corePath, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	coreCfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(coreCfg, []byte("mixed-port: 7890\ntun:\n  enable: false\n  dns-hijack:\n    - any:53\n"), 0644); err != nil {
		t.Fatal(err)
	}
	appCfg := &config.Config{Mihomo: config.MihomoConfig{
		CorePath:   corePath,
		ConfigPath: coreCfg,
		WorkingDir: dir,
		LogFile:    filepath.Join(dir, "core.log"),
		Routing:    config.RoutingConfig{TCP: config.RoutingModeDisable, UDP: config.RoutingModeDisable},
	}}
	svc = NewMihomoService(appCfg, filepath.Join(dir, "app.yaml"), &fakeRouting{})
	svc.stopGrace = 2 * time.Second
	svc.readyTimeout = 2 * time.Second
	svc.crashBackoffBase = 10 * time.Millisecond
	t.Cleanup(func() { _ = svc.Stop(false) })
	return svc, dir, countFile, crashFile, termFile
}

func countStarts(t *testing.T, countFile string) int {
	t.Helper()
	data, err := os.ReadFile(countFile)
	if err != nil {
		return 0
	}
	return strings.Count(string(data), "start")
}

func TestConcurrentLifecycleNoRaceNoDeadlock(t *testing.T) {
	svc, _, _, _, _ := newTestService(t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 6; j++ {
				switch (i + j) % 3 {
				case 0:
					_ = svc.Start()
				case 1:
					_ = svc.Restart()
				case 2:
					_ = svc.Stop(false)
				}
				_ = svc.GetStatus()
				_ = svc.GetUptime()
				_ = svc.GetAppConfig()
			}
		}(i)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("concurrent lifecycle deadlocked")
	}
	if err := svc.Start(); err != nil {
		t.Fatalf("final Start: %v", err)
	}
	if svc.GetStatus() != "running" {
		t.Fatal("core should be running after final Start")
	}
	if err := svc.Stop(false); err != nil {
		t.Fatalf("final Stop: %v", err)
	}
	if svc.GetStatus() != "stopped" {
		t.Fatal("core should be stopped after final Stop")
	}
}

func TestHandleUnexpectedExitIgnoresSupersededCmd(t *testing.T) {
	svc, dir, _, _, _ := newTestService(t)
	svc.appConfig.Mihomo.AutoRestart = true
	svc.appConfig.Mihomo.AutoRestartOpts.OnCrash = true
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	svc.mu.RLock()
	oldCmd := svc.cmd
	svc.mu.RUnlock()
	if err := svc.Restart(); err != nil {
		t.Fatal(err)
	}
	svc.mu.RLock()
	newCmd := svc.cmd
	svc.mu.RUnlock()
	if oldCmd == newCmd {
		t.Fatal("restart should have replaced cmd")
	}
	// Simulate the old process's Wait goroutine firing late.
	svc.handleUnexpectedExit(oldCmd, fmt.Errorf("signal: terminated"))
	time.Sleep(300 * time.Millisecond) // > crash backoff; a bogus restart would fire
	if svc.GetStatus() != "running" {
		t.Fatal("new core must still be running")
	}
	pidData, err := os.ReadFile(filepath.Join(dir, "mihomo.pid"))
	if err != nil {
		t.Fatalf("pidfile of new core was removed: %v", err)
	}
	if pid, _ := strconv.Atoi(strings.TrimSpace(string(pidData))); pid != newCmd.Process.Pid {
		t.Fatalf("pidfile pid %d, want new core pid %d", pid, newCmd.Process.Pid)
	}
}

func TestVerifiedPIDOnlyForeignProcessNeverKilled(t *testing.T) {
	svc, dir, _, _, _ := newTestService(t)
	foreign := exec.Command("sleep", "30")
	if err := foreign.Start(); err != nil {
		t.Fatal(err)
	}
	defer foreign.Process.Kill()
	pidFile := filepath.Join(dir, "mihomo.pid")
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(foreign.Process.Pid)), 0644); err != nil {
		t.Fatal(err)
	}
	if svc.GetStatus() != "stopped" {
		t.Fatal("foreign PID in pidfile must report stopped")
	}
	if _, err := os.Stat(pidFile); err != nil {
		t.Fatal("GetStatus must not delete the pidfile (side-effect-free read)")
	}
	if err := svc.Stop(false); err == nil {
		t.Fatal("Stop with only a foreign pidfile should report not running")
	}
	if err := foreign.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("foreign process was killed by Stop: %v", err)
	}
	// Start must also leave it alone (no killall) and run our core.
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(foreign.Process.Pid)), 0644); err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := foreign.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("foreign process was killed by Start: %v", err)
	}
	if svc.GetStatus() != "running" {
		t.Fatal("our core should be running")
	}
}

func TestCrashAutoRestartBackoffIsBounded(t *testing.T) {
	svc, _, countFile, crashFile, _ := newTestService(t)
	svc.appConfig.Mihomo.AutoRestart = true
	svc.appConfig.Mihomo.AutoRestartOpts.OnCrash = true
	if err := os.WriteFile(crashFile, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	// Initial start + maxCrashAttempts restarts, then it must give up.
	want := 1 + maxCrashAttempts
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && countStarts(t, countFile) < want {
		time.Sleep(20 * time.Millisecond)
	}
	if got := countStarts(t, countFile); got != want {
		t.Fatalf("core starts = %d, want %d (bounded auto-restart)", got, want)
	}
	time.Sleep(500 * time.Millisecond)
	if got := countStarts(t, countFile); got != want {
		t.Fatalf("auto-restart kept going: starts = %d, want %d", got, want)
	}
	if svc.GetStatus() != "stopped" {
		t.Fatal("core should be stopped after giving up")
	}
}

func TestStopSendsSIGTERMBeforeKill(t *testing.T) {
	svc, _, _, _, termFile := newTestService(t)
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	// Wait until the fake core installed its SIGTERM trap.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(termFile + ".ready"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fake core never became ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := svc.Stop(false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(termFile)
	if err != nil || !strings.Contains(string(data), "term") {
		t.Fatalf("core did not receive SIGTERM (marker %q, err %v)", data, err)
	}
}

func TestGetAppConfigCopyOnRead(t *testing.T) {
	svc, _, _, _, _ := newTestService(t)
	svc.appConfig.Mihomo.Routing.BypassIPs = []string{"10.0.0.0/8"}
	got := svc.GetAppConfig()
	got.CorePath = "/tmp/evil"
	got.Routing.BypassIPs[0] = "0.0.0.0/0"
	again := svc.GetAppConfig()
	if again.CorePath == "/tmp/evil" || again.Routing.BypassIPs[0] == "0.0.0.0/0" {
		t.Fatal("GetAppConfig must return an independent copy")
	}
}

func TestEnsureTUNEnabledForcesAutoRouteKeepsDNSHijack(t *testing.T) {
	in := "mixed-port: 7890\ntun:\n  enable: false\n  auto-route: false\n  dns-hijack:\n    - any:53\nsniffer:\n  enable: true\n"
	out := ensureTUNEnabled(in, "Meta", "system")
	for _, want := range []string{"enable: true", "device: Meta", "stack: system", "auto-route: true", "auto-detect-interface: true", "- any:53"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Count(out, "enable: true") != 2 { // tun + sniffer untouched
		t.Errorf("sniffer section must not be rewritten:\n%s", out)
	}
	// No tun section at all: one is appended.
	out = ensureTUNEnabled("mixed-port: 7890\n", "Meta", "gvisor")
	if !strings.Contains(out, "tun:\n  enable: true") || !strings.Contains(out, "auto-route: true") {
		t.Errorf("tun section not appended:\n%s", out)
	}
	// Disabled path only flips tun.enable.
	out = ensureTUNDisabled("tun:\n  enable: true\nsniffer:\n  enable: true\n")
	if !strings.Contains(out, "tun:\n  enable: false") || strings.Count(out, "enable: true") != 1 {
		t.Errorf("ensureTUNDisabled wrong:\n%s", out)
	}
}

func TestStripDNSHijackForAGHFront(t *testing.T) {
	in := "mixed-port: 7890\ntun:\n  enable: true\n  device: Meta\n  dns-hijack:\n    - any:53\n  auto-route: true\ndns:\n  listen: 0.0.0.0:1053\n"
	out := stripDNSHijack(in)
	if strings.Contains(out, "dns-hijack") || strings.Contains(out, "any:53") {
		t.Errorf("dns-hijack not stripped:\n%s", out)
	}
	for _, want := range []string{"device: Meta", "auto-route: true", "listen: 0.0.0.0:1053"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// Inline form and absent tun section are handled.
	out = stripDNSHijack("tun:\n  dns-hijack: [any:53]\n  enable: true\n")
	if strings.Contains(out, "dns-hijack") || !strings.Contains(out, "enable: true") {
		t.Errorf("inline dns-hijack not stripped:\n%s", out)
	}
	if got := stripDNSHijack("mixed-port: 7890\n"); got != "mixed-port: 7890\n" {
		t.Errorf("no tun section must be unchanged, got %q", got)
	}
}

// Mode-switch transaction: a failed start with the new config rolls
// back the FULL previous config, not only routing (design §5).
func TestUpdateAppConfigRollbackRestoresFullConfig(t *testing.T) {
	svc, _, _, _, _ := newTestService(t)
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	fr := svc.nftablesService.(*fakeRouting)
	fr.mu.Lock()
	fr.setupErr = fmt.Errorf("invariant violated")
	fr.mu.Unlock()
	next := svc.GetAppConfig()
	next.LogFile = "/nonexistent-dir-xyz/core.log"
	next.Routing.TCP, next.Routing.UDP = config.RoutingModeTProxy, config.RoutingModeTProxy
	if err := svc.UpdateAppConfig(next); err == nil {
		t.Fatal("UpdateAppConfig with failing routing setup must error")
	}
	got := svc.GetAppConfig()
	if got.LogFile == next.LogFile {
		t.Fatal("rollback must restore full previous config, LogFile still new")
	}
	if got.Routing.TCP != config.RoutingModeDisable {
		t.Fatalf("rollback routing = %s, want disable", got.Routing.TCP)
	}
	if svc.GetStatus() != "running" {
		t.Fatal("rollback must restart core with previous config")
	}
	fr.mu.Lock()
	fr.setupErr = nil
	fr.mu.Unlock()
}

func TestAGHFrontDNSHijackTwoWay(t *testing.T) {
	dir := t.TempDir()
	cfg := config.MihomoConfig{WorkingDir: dir, Routing: config.RoutingConfig{AGHFront: true}}
	in := "tun:\n  enable: true\n  dns-hijack:\n    - any:53\n  auto-route: true\n"
	out := applyAGHFrontDNSHijack(in, cfg)
	if strings.Contains(out, "dns-hijack") {
		t.Fatalf("AGH on must strip dns-hijack:\n%s", out)
	}
	cfg.Routing.AGHFront = false
	restored := applyAGHFrontDNSHijack(out, cfg)
	if !strings.Contains(restored, "dns-hijack:") || !strings.Contains(restored, "- any:53") {
		t.Fatalf("AGH off must restore dns-hijack:\n%s", restored)
	}
	// Second off is a no-op (state consumed, block present).
	if again := applyAGHFrontDNSHijack(restored, cfg); again != restored {
		t.Fatalf("restore must be idempotent:\n%s", again)
	}
}

func TestCorePortsParse(t *testing.T) {
	tp, dns := corePorts("tproxy-port: 7894\ndns:\n  enable: true\n  listen: 0.0.0.0:1053\ntun:\n  enable: true\n")
	if tp != 7894 || dns != 1053 {
		t.Fatalf("corePorts = %d/%d, want 7894/1053", tp, dns)
	}
	tp, dns = corePorts("mixed-port: 7890\n")
	if tp != 0 || dns != 0 {
		t.Fatalf("absent ports must be 0, got %d/%d", tp, dns)
	}
}

func TestPreflightRejectsBadCoreConfigBeforeStart(t *testing.T) {
	svc, dir, countFile, _, _ := newTestService(t)
	// Replace fake core with one whose -t fails.
	bad := filepath.Join(dir, "bad-mihomo")
	if err := os.WriteFile(bad, []byte("#!/bin/sh\nif [ \"$1\" = \"-t\" ]; then echo 'config error' >&2; exit 1; fi\nwhile true; do sleep 1; done\n"), 0755); err != nil {
		t.Fatal(err)
	}
	svc.appConfig.Mihomo.CorePath = bad
	if err := svc.Start(); err == nil || !strings.Contains(err.Error(), "preflight") {
		t.Fatalf("Start must fail at preflight, got %v", err)
	}
	if countStarts(t, countFile) != 0 {
		t.Fatal("core must not start when preflight fails")
	}
}

func TestEnsureTopLevelKeyAlignsTProxy(t *testing.T) {
	out := ensureTopLevelKey("tproxy-port: 7895\nmixed-port: 7890\n", "tproxy-port", "7894")
	if !strings.Contains(out, "tproxy-port: 7894") || strings.Contains(out, "7895") {
		t.Fatalf("tproxy-port not aligned:\n%s", out)
	}
	out = ensureTopLevelKey("mixed-port: 7890\n", "routing-mark", "256")
	if !strings.HasPrefix(out, "routing-mark: 256\n") {
		t.Fatalf("routing-mark not prepended:\n%s", out)
	}
}
