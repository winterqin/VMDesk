package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"vmdesk/internal/config"
)

func newTestDaemonServer(t *testing.T) (*httptest.Server, config.Paths) {
	t.Helper()
	p := config.NewPaths(t.TempDir())
	if err := p.EnsureBaseDirs(); err != nil {
		t.Fatalf("EnsureBaseDirs: %v", err)
	}
	d := NewDaemon(p, "127.0.0.1:0", nil)
	ts := httptest.NewServer(d.Handler())
	t.Cleanup(ts.Close)
	return ts, p
}

func doJSON(t *testing.T, method, url string, payload any) (*http.Response, map[string]any) {
	t.Helper()
	var body *bytes.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		body = bytes.NewReader(b)
	} else {
		body = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, url, err)
	}
	defer resp.Body.Close()

	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func TestDaemonHealth(t *testing.T) {
	ts, _ := newTestDaemonServer(t)
	resp, out := doJSON(t, http.MethodGet, ts.URL+"/api/health", nil)
	if resp.StatusCode != 200 || out["ok"] != true || out["service"] != "vmdesk-daemon" {
		t.Fatalf("unexpected health response (%d): %+v", resp.StatusCode, out)
	}
}

func TestDaemonProxyNodesAndProfilesCRUD(t *testing.T) {
	ts, _ := newTestDaemonServer(t)

	// 1. Add relay and exit nodes
	resp, out := doJSON(t, http.MethodPost, ts.URL+"/api/proxy/nodes", config.ProxyNode{
		Name: "relay-gw", Role: "relay", Type: "socks5", Server: "127.0.0.1", Port: 1080,
	})
	if resp.StatusCode != 200 || out["ok"] != true {
		t.Fatalf("add relay node failed (%d): %+v", resp.StatusCode, out)
	}
	resp, out = doJSON(t, http.MethodPost, ts.URL+"/api/proxy/nodes", config.ProxyNode{
		Name: "exit-a", Role: "exit", Type: "socks5", Server: "127.0.0.1", Port: 1081,
	})
	if resp.StatusCode != 200 || out["ok"] != true {
		t.Fatalf("add exit node failed (%d): %+v", resp.StatusCode, out)
	}

	// 2. Reject profile referencing nonexistent exit node
	resp, _ = doJSON(t, http.MethodPost, ts.URL+"/api/proxy/profiles", config.ProxyProfile{
		Name: "bad-route", ExitNode: "missing-exit",
	})
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 for missing exit node, got %d", resp.StatusCode)
	}

	// 3. Reject path traversal profile name & invalid mode="system" fail-open
	resp, _ = doJSON(t, http.MethodPost, ts.URL+"/api/proxy/profiles", config.ProxyProfile{
		Name: "../escape", ExitNode: "exit-a",
	})
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 for path traversal profile name, got %d", resp.StatusCode)
	}
	resp, _ = doJSON(t, http.MethodPost, ts.URL+"/api/proxy/profiles", config.ProxyProfile{
		Name: "bypass-attempt", Mode: "system", ExitNode: "exit-a",
	})
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 for mode=system proxy profile, got %d", resp.StatusCode)
	}

	// 4. Create dual-hop relay profile (auto-infers mode=relay when RelayNode is set)
	resp, out = doJSON(t, http.MethodPost, ts.URL+"/api/proxy/profiles", config.ProxyProfile{
		Name: "route-a", RelayNode: "relay-gw", ExitNode: "exit-a", Region: "A",
	})
	if resp.StatusCode != 200 || out["ok"] != true {
		t.Fatalf("create profile failed (%d): %+v", resp.StatusCode, out)
	}
	profMap := out["profile"].(map[string]any)
	if profMap["mode"] != "relay" {
		t.Fatalf("expected inferred mode=relay, got %v", profMap["mode"])
	}

	// 5. List profiles
	resp, out = doJSON(t, http.MethodGet, ts.URL+"/api/proxy/profiles", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("list profiles status=%d", resp.StatusCode)
	}
	profiles := out["profiles"].(map[string]any)
	if _, ok := profiles["route-a"]; !ok {
		t.Fatalf("route-a not found in listed profiles: %+v", profiles)
	}

	// 5.5 Verify editing profile chain clears stale LastTest & invalid extra DELETE path returns 404
	resp, out = doJSON(t, http.MethodPost, ts.URL+"/api/proxy/profiles", config.ProxyProfile{
		Name: "route-a", Mode: "direct", ExitNode: "exit-a",
		LastTest: &config.ProxyTestResult{OK: true, LatencyMs: 42, IP: "203.0.113.9"},
	})
	if resp.StatusCode != 200 || out["ok"] != true {
		t.Fatalf("update profile failed (%d): %+v", resp.StatusCode, out)
	}
	updatedProf := out["profile"].(map[string]any)
	if updatedProf["last_test"] != nil {
		t.Fatalf("expected LastTest to be cleared when chain changed from relay to direct, got %+v", updatedProf["last_test"])
	}
	resp, _ = doJSON(t, http.MethodDelete, ts.URL+"/api/proxy/profiles/route-a/extra", nil)
	if resp.StatusCode != 404 {
		t.Fatalf("expected 404 for extra segment on DELETE profile, got %d", resp.StatusCode)
	}

	// 6. Delete profile
	resp, out = doJSON(t, http.MethodDelete, ts.URL+"/api/proxy/profiles/route-a", nil)
	if resp.StatusCode != 200 || out["removed"] != "route-a" {
		t.Fatalf("delete profile failed (%d): %+v", resp.StatusCode, out)
	}
}

func TestDaemonVMConfigAndProxyProfileBinding(t *testing.T) {
	ts, p := newTestDaemonServer(t)

	// Seed a stopped VM config and proxy profile
	vm := &config.VMConfig{
		Name:     "sandbox-a",
		CPUs:     2,
		MemoryMB: 2048,
		Timezone: "UTC",
		Proxy:    config.VMProxyConfig{Mode: "system", KillSwitch: true, BlockIPv6: true, RemoteDNS: true},
	}
	if err := config.SaveVMConfig(p, vm); err != nil {
		t.Fatalf("SaveVMConfig: %v", err)
	}
	gcfg, _ := config.LoadGlobalConfig(p)
	gcfg.ProxyNodes["exit-a"] = config.ProxyNode{Name: "exit-a", Type: "socks5", Server: "127.0.0.1", Port: 1081}
	gcfg.ProxyProfiles["route-direct"] = config.ProxyProfile{Name: "route-direct", Mode: "direct", ExitNode: "exit-a"}
	if err := config.SaveGlobalConfig(p, gcfg); err != nil {
		t.Fatalf("SaveGlobalConfig: %v", err)
	}

	// 1. Update display & timezone cleanly and verify persistence in vm.json
	resp, out := doJSON(t, http.MethodPut, ts.URL+"/api/vms/sandbox-a/config", map[string]any{
		"cpus":      4,
		"memory_mb": 4096,
		"timezone":  "America/New_York",
		"display": map[string]any{
			"resolution_mode": "fixed",
			"width":           1600,
			"height":          900,
			"quality":         "sharp",
			"scale_mode":      "fit",
		},
	})
	if resp.StatusCode != 200 || out["ok"] != true {
		t.Fatalf("update vm config failed (%d): %+v", resp.StatusCode, out)
	}
	savedVM, err := config.LoadVMConfig(p, "sandbox-a")
	if err != nil {
		t.Fatalf("LoadVMConfig after update: %v", err)
	}
	if savedVM.CPUs != 4 || savedVM.MemoryMB != 4096 || savedVM.Timezone != "America/New_York" ||
		savedVM.Display.ResolutionMode != "fixed" || savedVM.Display.Width != 1600 || savedVM.Display.Height != 900 || savedVM.Display.Quality != "sharp" {
		t.Fatalf("updated vm config not persisted accurately: %+v", savedVM)
	}

	// 1.5 Partial display update preserves existing width/height
	resp, out = doJSON(t, http.MethodPut, ts.URL+"/api/vms/sandbox-a/config", map[string]any{
		"display": map[string]any{
			"quality": "fast",
		},
	})
	if resp.StatusCode != 200 || out["ok"] != true {
		t.Fatalf("partial display update failed (%d): %+v", resp.StatusCode, out)
	}
	savedVM, _ = config.LoadVMConfig(p, "sandbox-a")
	if savedVM.Display.Width != 1600 || savedVM.Display.Height != 900 || savedVM.Display.Quality != "fast" {
		t.Fatalf("partial display update clobbered fields: %+v", savedVM.Display)
	}

	// 2. Reject unsafe timezone containing shell metacharacters or leading dash option injection
	for _, badTZ := range []string{"UTC; rm -rf /", "-H", "--help", "/etc/passwd"} {
		resp, _ = doJSON(t, http.MethodPut, ts.URL+"/api/vms/sandbox-a/config", map[string]any{
			"timezone": badTZ,
		})
		if resp.StatusCode != 400 {
			t.Fatalf("expected 400 for unsafe timezone %q, got %d", badTZ, resp.StatusCode)
		}
	}

	// 3. Reject out-of-range fixed display resolution
	resp, _ = doJSON(t, http.MethodPut, ts.URL+"/api/vms/sandbox-a/config", map[string]any{
		"display": map[string]any{
			"resolution_mode": "fixed",
			"width":           100,
			"height":          100,
		},
	})
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 for invalid fixed resolution, got %d", resp.StatusCode)
	}

	// 4. Bind proxy via profile_name
	resp, out = doJSON(t, http.MethodPut, ts.URL+"/api/vms/sandbox-a/proxy", config.VMProxyConfig{
		ProfileName: "route-direct",
		KillSwitch:  true,
		BlockIPv6:   true,
		RemoteDNS:   true,
	})
	if resp.StatusCode != 200 || out["ok"] != true {
		t.Fatalf("bind proxy profile failed (%d): %+v", resp.StatusCode, out)
	}
	reloaded, err := config.LoadVMConfig(p, "sandbox-a")
	if err != nil {
		t.Fatalf("reload vm: %v", err)
	}
	if reloaded.Proxy.ProfileName != "route-direct" || reloaded.Proxy.Mode != "direct" || reloaded.Proxy.ExitNode != "exit-a" {
		t.Fatalf("proxy profile binding not persisted: %+v", reloaded.Proxy)
	}

	// 5. Reject unknown profile_name
	resp, _ = doJSON(t, http.MethodPut, ts.URL+"/api/vms/sandbox-a/proxy", config.VMProxyConfig{
		ProfileName: "does-not-exist",
	})
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 for unknown profile, got %d", resp.StatusCode)
	}

	// 6. Reject unsafe locale / region_tag
	for _, badLoc := range []string{"en_US.UTF-8;id", "-l", "en US"} {
		resp, _ = doJSON(t, http.MethodPut, ts.URL+"/api/vms/sandbox-a/config", map[string]any{
			"locale": badLoc,
		})
		if resp.StatusCode != 400 {
			t.Fatalf("expected 400 for unsafe locale %q, got %d", badLoc, resp.StatusCode)
		}
	}
	resp, _ = doJSON(t, http.MethodPut, ts.URL+"/api/vms/sandbox-a/config", map[string]any{
		"region_tag": "US;rm -rf /",
	})
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 for unsafe region_tag, got %d", resp.StatusCode)
	}

	// 7. Simulate running VM (current test process PID is alive) -> lock proxy, timezone, locale, region_tag, cpus, memory
	rt := &config.VMRuntime{
		PID:       os.Getpid(),
		AccelUsed: "whpx",
		StartedAt: config.NowRFC3339(),
	}
	if err := config.SaveVMRuntime(p, "sandbox-a", rt); err != nil {
		t.Fatalf("SaveVMRuntime: %v", err)
	}
	t.Cleanup(func() { config.RemoveVMRuntime(p, "sandbox-a") })

	// Proxy update must be rejected with 409 Conflict (both PUT and POST)
	for _, method := range []string{http.MethodPut, http.MethodPost} {
		resp, _ = doJSON(t, method, ts.URL+"/api/vms/sandbox-a/proxy", config.VMProxyConfig{
			Mode: "system",
		})
		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("expected 409 Conflict for %s /proxy on running VM, got %d", method, resp.StatusCode)
		}
	}

	// Identity & hardware updates must be rejected with 409 Conflict
	lockedPayloads := []map[string]any{
		{"timezone": "Asia/Jakarta"},
		{"locale": "id_ID.UTF-8"},
		{"region_tag": "ID"},
		{"cpus": 8},
		{"memory_mb": 8192},
	}
	for _, body := range lockedPayloads {
		resp, _ = doJSON(t, http.MethodPut, ts.URL+"/api/vms/sandbox-a/config", body)
		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("expected 409 Conflict for running VM config change %+v, got %d", body, resp.StatusCode)
		}
	}

	// Display-only updates remain allowed while running
	resp, out = doJSON(t, http.MethodPut, ts.URL+"/api/vms/sandbox-a/config", map[string]any{
		"display": map[string]any{
			"quality": "balanced",
		},
	})
	if resp.StatusCode != 200 || out["ok"] != true {
		t.Fatalf("expected display update to remain allowed while running, got %d: %+v", resp.StatusCode, out)
	}
}

type mockGatewayCtrl struct {
	probeRes    config.ProxyTestResult
	probeErr    error
	ensureCalls int
	probeCalls  int
	stopCalls   int
}

func (m *mockGatewayCtrl) EnsureGateway(*config.VMConfig, *config.GlobalConfig) (int, string, error) {
	m.ensureCalls++
	return 19999, "10.88.0.1", nil
}
func (m *mockGatewayCtrl) BindHostForwards(string, int, int, int) error             { return nil }
func (m *mockGatewayCtrl) SetSharePort(string, int)                                 {}
func (m *mockGatewayCtrl) ProbeExit(string) (config.ProxyTestResult, error) {
	m.probeCalls++
	return m.probeRes, m.probeErr
}
func (m *mockGatewayCtrl) StopGateway(string)          { m.stopCalls++ }
func (m *mockGatewayCtrl) Stats(string) map[string]any { return map[string]any{"active": true} }

func TestDaemonStartPreBootExitAutoMatchAndCleanup(t *testing.T) {
	p := config.NewPaths(t.TempDir())
	if err := p.EnsureBaseDirs(); err != nil {
		t.Fatalf("EnsureBaseDirs: %v", err)
	}
	mgw := &mockGatewayCtrl{
		probeRes: config.ProxyTestResult{
			OK:       true,
			IP:       "198.51.100.42",
			Country:  "US",
			City:     "Los Angeles",
			Timezone: "America/Los_Angeles",
		},
	}
	d := NewDaemon(p, "127.0.0.1:0", mgw)
	ts := httptest.NewServer(d.Handler())
	t.Cleanup(ts.Close)

	vm := &config.VMConfig{
		Name:      "auto-match-vm",
		CPUs:      2,
		MemoryMB:  2048,
		Timezone:  "Asia/Jakarta",
		Locale:    "id_ID.UTF-8",
		RegionTag: "ID",
		Proxy:     config.VMProxyConfig{Mode: "relay", RelayNode: "r1", ExitNode: "e1", KillSwitch: true, BlockIPv6: true, RemoteDNS: true},
	}
	if err := config.SaveVMConfig(p, vm); err != nil {
		t.Fatalf("SaveVMConfig: %v", err)
	}

	// Start fails because temp dir has no qemu.exe, which lets us assert pre-boot ProbeExit matched & persisted config AND StopGateway cleaned up!
	resp, _ := doJSON(t, http.MethodPost, ts.URL+"/api/vms/auto-match-vm/start", map[string]any{})
	if resp.StatusCode != 500 {
		t.Fatalf("expected 500 (missing qemu in tempdir), got %d", resp.StatusCode)
	}
	if mgw.ensureCalls != 1 || mgw.probeCalls != 1 {
		t.Fatalf("expected 1 EnsureGateway and 1 ProbeExit call, got ensure=%d probe=%d", mgw.ensureCalls, mgw.probeCalls)
	}
	// StopGateway called once before EnsureGateway (clean stale) + once on StartVM failure cleanup
	if mgw.stopCalls < 2 {
		t.Fatalf("expected StopGateway cleanup on StartVM failure, got stopCalls=%d", mgw.stopCalls)
	}
	saved, err := config.LoadVMConfig(p, "auto-match-vm")
	if err != nil {
		t.Fatalf("LoadVMConfig: %v", err)
	}
	if saved.Timezone != "America/Los_Angeles" || saved.Locale != "en_US.UTF-8" || saved.RegionTag != "US" {
		t.Fatalf("expected pre-boot exit match US/America/Los_Angeles/en_US.UTF-8, got region=%q tz=%q locale=%q",
			saved.RegionTag, saved.Timezone, saved.Locale)
	}

	// System mode must NOT call ProbeExit
	mgw.probeCalls = 0
	sysVM := &config.VMConfig{Name: "sys-vm", CPUs: 2, MemoryMB: 2048, Timezone: "UTC", Locale: "en_US.UTF-8", Proxy: config.VMProxyConfig{Mode: "system"}}
	_ = config.SaveVMConfig(p, sysVM)
	_, _ = doJSON(t, http.MethodPost, ts.URL+"/api/vms/sys-vm/start", map[string]any{})
	if mgw.probeCalls != 0 {
		t.Fatalf("expected system mode not to call ProbeExit, got %d", mgw.probeCalls)
	}

	// ProfileName referencing a relay profile must resolve effMode and invoke ProbeExit
	gcfg, _ := config.LoadGlobalConfig(p)
	gcfg.ProxyProfiles["id-route"] = config.ProxyProfile{Name: "id-route", Mode: "relay", RelayNode: "r1", ExitNode: "e1"}
	_ = config.SaveGlobalConfig(p, gcfg)
	profVM := &config.VMConfig{Name: "prof-vm", CPUs: 2, MemoryMB: 2048, Timezone: "UTC", Locale: "en_US.UTF-8", Proxy: config.VMProxyConfig{ProfileName: "id-route"}}
	_ = config.SaveVMConfig(p, profVM)
	mgw.probeCalls = 0
	mgw.probeRes = config.ProxyTestResult{OK: true, IP: "203.0.113.10", Country: "ID", Timezone: "Asia/Jakarta"}
	_, _ = doJSON(t, http.MethodPost, ts.URL+"/api/vms/prof-vm/start", map[string]any{})
	if mgw.probeCalls != 1 {
		t.Fatalf("expected ProfileName relay mode to call ProbeExit, got %d", mgw.probeCalls)
	}
	savedProf, _ := config.LoadVMConfig(p, "prof-vm")
	if savedProf.RegionTag != "ID" || savedProf.Timezone != "Asia/Jakarta" || savedProf.Locale != "id_ID.UTF-8" {
		t.Fatalf("unexpected profile exit match: region=%q tz=%q loc=%q", savedProf.RegionTag, savedProf.Timezone, savedProf.Locale)
	}

	// ProbeExit failure preserves existing timezone/locale/region_tag
	mgw.probeRes = config.ProxyTestResult{OK: false, Error: "upstream timeout"}
	mgw.probeErr = fmt.Errorf("upstream timeout")
	failVM := &config.VMConfig{Name: "fail-probe-vm", CPUs: 2, MemoryMB: 2048, Timezone: "Europe/London", Locale: "en_GB.UTF-8", RegionTag: "GB", Proxy: config.VMProxyConfig{Mode: "direct", ExitNode: "e1"}}
	_ = config.SaveVMConfig(p, failVM)
	_, _ = doJSON(t, http.MethodPost, ts.URL+"/api/vms/fail-probe-vm/start", map[string]any{})
	savedFail, _ := config.LoadVMConfig(p, "fail-probe-vm")
	if savedFail.Timezone != "Europe/London" || savedFail.Locale != "en_GB.UTF-8" || savedFail.RegionTag != "GB" {
		t.Fatalf("expected existing identity preserved when ProbeExit fails, got %+v", savedFail)
	}

	// Concurrent proxy/config update while VM is in startingVMs must return 409 Conflict
	d.mu.Lock()
	d.startingVMs["fail-probe-vm"] = true
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.startingVMs, "fail-probe-vm")
		d.mu.Unlock()
	}()
	cResp, _ := doJSON(t, http.MethodPut, ts.URL+"/api/vms/fail-probe-vm/proxy", config.VMProxyConfig{Mode: "system"})
	if cResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for /proxy while VM is starting, got %d", cResp.StatusCode)
	}
	cResp, _ = doJSON(t, http.MethodPut, ts.URL+"/api/vms/fail-probe-vm/config", map[string]any{"timezone": "UTC"})
	if cResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for /config timezone while VM is starting, got %d", cResp.StatusCode)
	}
}
