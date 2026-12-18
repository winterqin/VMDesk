package config

import (
	"net"
	"strings"
	"testing"
)

func TestValidateVMName(t *testing.T) {
	valid := []string{"a", "sandbox-a", "Agent_01", "work-2026_test"}
	for _, name := range valid {
		if err := ValidateVMName(name); err != nil {
			t.Errorf("expected valid name %q, got error: %v", name, err)
		}
	}

	invalid := []string{"", "-leading", "_leading", "has space", "../escape", "a/b", "a\\b", strings.Repeat("a", 49)}
	for _, name := range invalid {
		if err := ValidateVMName(name); err == nil {
			t.Errorf("expected invalid name %q to fail validation", name)
		}
	}
}

func TestValidateProxyProfileName(t *testing.T) {
	valid := []string{"route-a", "route_us_01", "美东双跳-A"}
	for _, name := range valid {
		if err := ValidateProxyProfileName(name); err != nil {
			t.Errorf("expected valid profile name %q, got error: %v", name, err)
		}
	}
	invalid := []string{"", "   ", " lead", "../escape", "a/b", "a\\b", "a?b", "a#b", strings.Repeat("a", 65)}
	for _, name := range invalid {
		if err := ValidateProxyProfileName(name); err == nil {
			t.Errorf("expected invalid profile name %q to fail validation", name)
		}
	}
}

func TestGenerateHardwareMask(t *testing.T) {
	hw := GenerateHardwareMask(true)
	if !hw.Enabled {
		t.Fatalf("expected Enabled=true")
	}
	if hw.NICModel != "e1000e" || hw.DiskBus != "nvme" {
		t.Fatalf("unexpected masked models: nic=%s disk=%s", hw.NICModel, hw.DiskBus)
	}
	if strings.HasPrefix(strings.ToLower(hw.MAC), "52:54:00") {
		t.Fatalf("masked MAC must not use QEMU default OUI 52:54:00: %s", hw.MAC)
	}
	if _, err := net.ParseMAC(hw.MAC); err != nil {
		t.Fatalf("invalid MAC %q: %v", hw.MAC, err)
	}
	if len(hw.UUID) != 36 || hw.UUID[14] != '4' {
		t.Fatalf("expected UUIDv4, got %q", hw.UUID)
	}
	if hw.Manufacturer == "" || hw.Product == "" || hw.Serial == "" {
		t.Fatalf("expected populated SMBIOS identity: %+v", hw)
	}

	unmasked := GenerateHardwareMask(false)
	if unmasked.NICModel != "virtio-net-pci" || unmasked.DiskBus != "virtio" {
		t.Fatalf("expected virtio fallback when mask disabled, got nic=%s disk=%s", unmasked.NICModel, unmasked.DiskBus)
	}
}

func TestGenerateRealisticHostname(t *testing.T) {
	h := GenerateRealisticHostname()
	if !strings.HasPrefix(h, "desktop-") || len(h) != len("desktop-")+6 {
		t.Fatalf("unexpected hostname format: %q", h)
	}
}

func TestGlobalConfigAndProxyProfilesRoundTrip(t *testing.T) {
	p := NewPaths(t.TempDir())
	if err := p.EnsureBaseDirs(); err != nil {
		t.Fatalf("EnsureBaseDirs: %v", err)
	}

	// Default load when file does not exist
	defCfg, err := LoadGlobalConfig(p)
	if err != nil {
		t.Fatalf("LoadGlobalConfig default: %v", err)
	}
	if defCfg.DaemonAddr != "127.0.0.1:17890" || defCfg.ProxyNodes == nil || defCfg.ProxyProfiles == nil {
		t.Fatalf("unexpected default global config: %+v", defCfg)
	}

	defCfg.ProxyNodes["relay-gw"] = ProxyNode{
		Name: "relay-gw", Role: "relay", Type: "socks5", Server: "127.0.0.1", Port: 1080,
	}
	defCfg.ProxyNodes["exit-a"] = ProxyNode{
		Name: "exit-a", Role: "exit", Type: "socks5", Server: "127.0.0.1", Port: 1081,
	}
	defCfg.ProxyProfiles["route-a"] = ProxyProfile{
		Name:      "route-a",
		Mode:      "relay",
		RelayNode: "relay-gw",
		ExitNode:  "exit-a",
		Region:    "A",
		LastTest: &ProxyTestResult{
			OK:        true,
			LatencyMs: 88,
			IP:        "203.0.113.10",
			Country:   "US",
			TestedAt:  NowRFC3339(),
		},
	}

	if err := SaveGlobalConfig(p, defCfg); err != nil {
		t.Fatalf("SaveGlobalConfig: %v", err)
	}

	loaded, err := LoadGlobalConfig(p)
	if err != nil {
		t.Fatalf("LoadGlobalConfig reload: %v", err)
	}
	prof, ok := loaded.ProxyProfiles["route-a"]
	if !ok {
		t.Fatalf("missing saved proxy profile route-a")
	}
	if prof.Mode != "relay" || prof.RelayNode != "relay-gw" || prof.ExitNode != "exit-a" {
		t.Fatalf("profile mismatch: %+v", prof)
	}
	if prof.LastTest == nil || !prof.LastTest.OK || prof.LastTest.LatencyMs != 88 || prof.LastTest.IP != "203.0.113.10" {
		t.Fatalf("LastTest mismatch: %+v", prof.LastTest)
	}
}

func TestVMConfigDisplayAndProfileRoundTrip(t *testing.T) {
	p := NewPaths(t.TempDir())
	if err := p.EnsureBaseDirs(); err != nil {
		t.Fatalf("EnsureBaseDirs: %v", err)
	}

	vm := &VMConfig{
		Name:      "sandbox-a",
		BaseImage: "ubuntu-24.04-desktop.qcow2",
		CPUs:      4,
		MemoryMB:  4096,
		Timezone:  "UTC",
		Display: DisplayConfig{
			ResolutionMode:  "fixed",
			Width:           1440,
			Height:          900,
			Quality:         "balanced",
			ScaleMode:       "fit",
			PerformanceMode: true,
		},
		Proxy: VMProxyConfig{
			ProfileName: "route-a",
			Mode:        "relay",
			RelayNode:   "relay-gw",
			ExitNode:    "exit-a",
			KillSwitch:  true,
			BlockIPv6:   true,
			RemoteDNS:   true,
		},
	}

	if err := SaveVMConfig(p, vm); err != nil {
		t.Fatalf("SaveVMConfig: %v", err)
	}

	got, err := LoadVMConfig(p, "sandbox-a")
	if err != nil {
		t.Fatalf("LoadVMConfig: %v", err)
	}
	if got.Display.Width != 1440 || got.Display.Height != 900 || !got.Display.PerformanceMode {
		t.Fatalf("DisplayConfig mismatch: %+v", got.Display)
	}
	if got.Proxy.ProfileName != "route-a" || !got.Proxy.KillSwitch {
		t.Fatalf("VMProxyConfig mismatch: %+v", got.Proxy)
	}
}
