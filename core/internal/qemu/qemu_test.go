package qemu

import (
	"slices"
	"strings"
	"testing"

	"vmdesk/internal/config"
)

func argValue(args []string, flag string) (string, bool) {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == flag {
			return args[i+1], true
		}
	}
	return "", false
}

func TestBuildQEMUArgs_WHPXSafeCPUFlags(t *testing.T) {
	p := config.NewPaths(t.TempDir())
	vm := &config.VMConfig{
		Name:     "test-whpx",
		CPUs:     4,
		MemoryMB: 4096,
		Hardware: config.HardwareMask{
			Enabled:      true,
			NICModel:     "e1000e",
			MAC:          "d8:5e:d3:aa:bb:cc",
			BIOSVendor:   "LENOVO",
			BIOSVersion:  "M4MKT32A",
			BIOSDate:     "08/22/2024",
			Manufacturer: "LENOVO",
			Product:      "ThinkCentre M70q Gen 4",
			Serial:       "SN123456",
			UUID:         "994f8d17-a479-4aec-b91a-3022407a56b3",
			BoardProduct: "332B",
			BoardSerial:  "MB123456",
			DiskSerial:   "SSD123456",
		},
	}

	args := buildQEMUArgs(p, vm, "whpx", 22200, 1, 15900, 14400, 17910, 8248)

	accel, ok := argValue(args, "-accel")
	if !ok || accel != "whpx,kernel-irqchip=off" {
		t.Fatalf("expected -accel whpx,kernel-irqchip=off, got %q (ok=%v)", accel, ok)
	}

	cpu, ok := argValue(args, "-cpu")
	if !ok {
		t.Fatalf("expected -cpu flag in args: %v", args)
	}
	features := strings.Split(cpu, ",")
	for _, forbidden := range []string{"+avx", "+avx2", "avx", "avx2"} {
		if slices.Contains(features, forbidden) {
			t.Fatalf("WHPX -cpu must not expose %q (triggers Linux invalid opcode / XSAVE mismatch under WHPX): %q", forbidden, cpu)
		}
	}
	for _, required := range []string{"qemu64", "+ssse3", "+sse4.1", "+sse4.2", "+popcnt", "-svm"} {
		if !slices.Contains(features, required) {
			t.Fatalf("expected WHPX -cpu to include %q, got %q", required, cpu)
		}
	}

	netdev, ok := argValue(args, "-netdev")
	if !ok || netdev != "socket,id=net0,connect=127.0.0.1:8248" {
		t.Fatalf("expected netgw socket netdev, got %q (ok=%v)", netdev, ok)
	}
}

func TestBuildQEMUArgs_TCG(t *testing.T) {
	p := config.NewPaths(t.TempDir())
	vm := &config.VMConfig{
		Name:     "test-tcg",
		CPUs:     2,
		MemoryMB: 2048,
	}

	args := buildQEMUArgs(p, vm, "tcg", 22201, 2, 15901, 14401, 17911, 0)

	accel, ok := argValue(args, "-accel")
	if !ok || accel != "tcg,thread=multi" {
		t.Fatalf("expected -accel tcg,thread=multi, got %q (ok=%v)", accel, ok)
	}
	cpu, ok := argValue(args, "-cpu")
	if !ok || cpu != "max" {
		t.Fatalf("expected -cpu max under TCG, got %q (ok=%v)", cpu, ok)
	}
	netdev, ok := argValue(args, "-netdev")
	if !ok || !strings.HasPrefix(netdev, "user,id=net0,hostfwd=") {
		t.Fatalf("expected user netdev when gatewayPort=0, got %q (ok=%v)", netdev, ok)
	}
}

func TestQemuEscape(t *testing.T) {
	if got := qemuEscape("Inc., Ltd."); got != "Inc.,, Ltd." {
		t.Fatalf("expected escaped comma, got %q", got)
	}
}
