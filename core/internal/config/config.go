package config

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultHome 返回 VMDesk 默认数据根目录（兼容便携/开发/任意 Windows 电脑，不再强依赖 E 盘）。
func DefaultHome() string {
	if v := strings.TrimSpace(os.Getenv("VMDESK_HOME")); v != "" {
		return v
	}
	// 优先检测可执行文件所在目录的上一级（如 E:\VMDesk\bin\vmdesk.exe -> E:\VMDesk）
	if exe, err := os.Executable(); err == nil {
		parent := filepath.Dir(filepath.Dir(exe))
		if _, err1 := os.Stat(filepath.Join(parent, "images")); err1 == nil {
			return parent
		}
		if _, err2 := os.Stat(filepath.Join(parent, "instances")); err2 == nil {
			return parent
		}
	}
	// 默认落到当前用户的 %LOCALAPPDATA%\VMDesk（不进漫游目录，任意盘符电脑均可用）
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		return filepath.Join(localApp, "VMDesk")
	}
	return `E:\VMDesk`
}

// Paths 封装 VMDesk 目录路径（支持只读捆绑运行时 VMDESK_RUNTIME_DIR 与可写数据目录分离）。
type Paths struct {
	Home       string
	RuntimeDir string
}

func NewPaths(home string) Paths {
	if strings.TrimSpace(home) == "" {
		home = DefaultHome()
	}
	abs, err := filepath.Abs(home)
	if err == nil {
		home = abs
	}
	rtDir := strings.TrimSpace(os.Getenv("VMDESK_RUNTIME_DIR"))
	if rtDir != "" {
		if rabs, err := filepath.Abs(rtDir); err == nil {
			rtDir = rabs
		}
	}
	return Paths{Home: home, RuntimeDir: rtDir}
}

func (p Paths) resolveRuntime(sub ...string) string {
	if p.RuntimeDir != "" {
		cand := filepath.Join(append([]string{p.RuntimeDir}, sub...)...)
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return filepath.Join(append([]string{p.Home, "runtime"}, sub...)...)
}

func (p Paths) QemuDir() string          { return p.resolveRuntime("qemu") }
func (p Paths) QemuBin() string          { return filepath.Join(p.QemuDir(), "qemu-system-x86_64.exe") }
func (p Paths) QemuImgBin() string       { return filepath.Join(p.QemuDir(), "qemu-img.exe") }
func (p Paths) SingBoxBin() string       { return p.resolveRuntime("sing-box", "sing-box.exe") }
func (p Paths) ImagesDir() string        { return filepath.Join(p.Home, "images") }
func (p Paths) InstancesDir() string     { return filepath.Join(p.Home, "instances") }
func (p Paths) SharedDir() string        { return filepath.Join(p.Home, "shared") }
func (p Paths) GlobalConfigFile() string { return filepath.Join(p.Home, "config.json") }
func (p Paths) SSHKeyDir() string        { return filepath.Join(p.Home, "runtime", "ssh") }
func (p Paths) SSHPrivateKey() string    { return filepath.Join(p.SSHKeyDir(), "id_ed25519") }
func (p Paths) SSHPublicKey() string     { return filepath.Join(p.SSHKeyDir(), "id_ed25519.pub") }

func (p Paths) VMDir(name string) string         { return filepath.Join(p.InstancesDir(), name) }
func (p Paths) VMConfigFile(name string) string  { return filepath.Join(p.VMDir(name), "vm.json") }
func (p Paths) VMRuntimeFile(name string) string { return filepath.Join(p.VMDir(name), "run.json") }
func (p Paths) VMDiskFile(name string) string    { return filepath.Join(p.VMDir(name), "disk.qcow2") }
func (p Paths) VMSeedISO(name string) string     { return filepath.Join(p.VMDir(name), "seed.iso") }
func (p Paths) VMSerialLog(name string) string   { return filepath.Join(p.VMDir(name), "serial.log") }
func (p Paths) VMQemuLog(name string) string     { return filepath.Join(p.VMDir(name), "qemu.log") }
func (p Paths) VMSharedDir(name string) string   { return filepath.Join(p.SharedDir(), name) }

func (p Paths) EnsureBaseDirs() error {
	dirs := []string{
		p.Home,
		p.ImagesDir(),
		p.InstancesDir(),
		p.SharedDir(),
		p.SSHKeyDir(),
		filepath.Join(p.Home, "runtime", "qemu"),
		filepath.Join(p.Home, "runtime", "sing-box"),
		filepath.Join(p.Home, "bin"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// ProxyNode 定义一个中转节点或出口节点。
type ProxyNode struct {
	Name      string         `json:"name"`
	Role      string         `json:"role,omitempty"` // relay | exit | any
	Type      string         `json:"type"`           // socks5 | http | shadowsocks | vmess | vless | trojan | hysteria2 | direct
	Server    string         `json:"server"`
	Port      int            `json:"port"`
	Username  string         `json:"username,omitempty"`
	Password  string         `json:"password,omitempty"`
	UUID      string         `json:"uuid,omitempty"`
	Method    string         `json:"method,omitempty"`
	TLS       bool           `json:"tls,omitempty"`
	SNI       string         `json:"sni,omitempty"`
	Region    string         `json:"region,omitempty"`
	Note      string         `json:"note,omitempty"`
	Extra     map[string]any `json:"extra,omitempty"`
	CreatedAt string         `json:"created_at,omitempty"`
}

// ProxyTestResult 记录某条代理线路最近一次真实端到端测速结果。
type ProxyTestResult struct {
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latency_ms"`
	IP        string `json:"ip,omitempty"`
	Country   string `json:"country,omitempty"`
	City      string `json:"city,omitempty"`
	Org       string `json:"org,omitempty"`
	Timezone  string `json:"timezone,omitempty"`
	Error     string `json:"error,omitempty"`
	TestedAt  string `json:"tested_at"`
}

// ProxyProfile 定义一条组合好的代理线路（单出口直连，或 1 个中转节点 + 1 个出口节点）。
type ProxyProfile struct {
	Name      string           `json:"name"`
	Mode      string           `json:"mode"` // direct | relay
	RelayNode string           `json:"relay_node,omitempty"`
	ExitNode  string           `json:"exit_node"`
	Region    string           `json:"region,omitempty"`
	Note      string           `json:"note,omitempty"`
	LastTest  *ProxyTestResult `json:"last_test,omitempty"`
	CreatedAt string           `json:"created_at,omitempty"`
}

// GlobalConfig 存放全局节点库、组合好的代理线路库及默认配置。
type GlobalConfig struct {
	DaemonAddr    string                  `json:"daemon_addr"`
	DefaultImage  string                  `json:"default_image"`
	ProxyNodes    map[string]ProxyNode    `json:"proxy_nodes"`
	ProxyProfiles map[string]ProxyProfile `json:"proxy_profiles"`
}

func LoadGlobalConfig(p Paths) (*GlobalConfig, error) {
	cfg := &GlobalConfig{
		DaemonAddr:    "127.0.0.1:17890",
		DefaultImage:  "ubuntu-24.04-cloud.img",
		ProxyNodes:    map[string]ProxyNode{},
		ProxyProfiles: map[string]ProxyProfile{},
	}
	data, err := os.ReadFile(p.GlobalConfigFile())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	if cfg.ProxyNodes == nil {
		cfg.ProxyNodes = map[string]ProxyNode{}
	}
	if cfg.ProxyProfiles == nil {
		cfg.ProxyProfiles = map[string]ProxyProfile{}
	}
	if cfg.DaemonAddr == "" {
		cfg.DaemonAddr = "127.0.0.1:17890"
	}
	return cfg, nil
}

func SaveGlobalConfig(p Paths, cfg *GlobalConfig) error {
	if err := p.EnsureBaseDirs(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	dst := p.GlobalConfigFile()
	tmp, err := os.CreateTemp(filepath.Dir(dst), "config-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	_ = os.Chmod(tmpPath, 0o600)
	if err := os.Rename(tmpPath, dst); err != nil {
		// Windows fallback if destination exists under older filesystems
		if werr := os.WriteFile(dst, data, 0o600); werr != nil {
			_ = os.Remove(tmpPath)
			return werr
		}
		_ = os.Remove(tmpPath)
	}
	return nil
}

// HardwareMask 定义虚拟机硬件特征伪装参数，按 VM 持久化保持一致。
type HardwareMask struct {
	Enabled      bool   `json:"enabled"`
	NICModel     string `json:"nic_model"` // e1000e | virtio-net-pci
	MAC          string `json:"mac"`
	BIOSVendor   string `json:"bios_vendor"`
	BIOSVersion  string `json:"bios_version"`
	BIOSDate     string `json:"bios_date"`
	Manufacturer string `json:"manufacturer"`
	Product      string `json:"product"`
	Serial       string `json:"serial"`
	UUID         string `json:"uuid"`
	BoardProduct string `json:"board_product"`
	BoardSerial  string `json:"board_serial"`
	DiskBus      string `json:"disk_bus"` // nvme | virtio
	DiskSerial   string `json:"disk_serial"`
}

// VMProxyConfig 定义单台 VM 的双层代理策略（可引用全局代理线路 ProfileName）。
type VMProxyConfig struct {
	ProfileName string `json:"profile_name,omitempty"` // 关联的全局代理线路名称
	Mode        string `json:"mode"`                   // system | direct | relay
	ExitNode    string `json:"exit_node"`              // 出口节点名称
	RelayNode   string `json:"relay_node"`             // 中转节点名称（mode=relay 时生效）
	KillSwitch  bool   `json:"kill_switch"`            // 代理异常时断网不回落宿主机
	BlockIPv6   bool   `json:"block_ipv6"`             // 禁用 IPv6 防止泄漏
	RemoteDNS   bool   `json:"remote_dns"`             // DNS 全走远端出口解析
}

// DisplayConfig 控制单个工作区的分辨率、缩放与 VNC 流畅度设置。
type DisplayConfig struct {
	ResolutionMode  string `json:"resolution_mode,omitempty"` // auto | fixed
	Width           int    `json:"width,omitempty"`
	Height          int    `json:"height,omitempty"`
	Quality         string `json:"quality,omitempty"`          // fast | balanced | sharp
	ScaleMode       string `json:"scale_mode,omitempty"`       // fit | native
	PerformanceMode bool   `json:"performance_mode,omitempty"` // 关闭 XFCE 窗口特效 + Firefox 顺滑优化
}

// MountSpec 定义宿主机到 VM 的目录挂载。
type MountSpec struct {
	ID        string `json:"id"`
	HostPath  string `json:"host_path"`
	GuestPath string `json:"guest_path"`
	ReadOnly  bool   `json:"read_only"`
}

// ClipboardConfig 控制宿主机与 VM 之间的剪贴板隔离策略。
type ClipboardConfig struct {
	Mode string `json:"mode"` // off | host-to-guest | bidirectional
}

// VMConfig 为单个虚拟机实例的持久化配置。
type VMConfig struct {
	Name             string          `json:"name"`
	BaseImage        string          `json:"base_image"`
	CPUs             int             `json:"cpus"`
	MemoryMB         int             `json:"memory_mb"`
	DiskSizeGB       int             `json:"disk_size_gb"`
	Timezone         string          `json:"timezone"`
	Locale           string          `json:"locale"`
	RegionTag        string          `json:"region_tag,omitempty"`
	Hostname         string          `json:"hostname"`
	Username         string          `json:"username"`
	Password         string          `json:"password"`
	Accel            string          `json:"accel"` // auto | whpx | tcg
	DesktopInstalled bool            `json:"desktop_installed"`
	Hardware         HardwareMask    `json:"hardware"`
	Display          DisplayConfig   `json:"display"`
	Proxy            VMProxyConfig   `json:"proxy"`
	Mounts           []MountSpec     `json:"mounts"`
	Clipboard        ClipboardConfig `json:"clipboard"`
	CreatedAt        string          `json:"created_at"`
}

// VMRuntime 为运行中实例的动态端口与进程信息。
type VMRuntime struct {
	PID          int    `json:"pid"`
	AccelUsed    string `json:"accel_used"`
	SSHPort      int    `json:"ssh_port"`
	VNCPort      int    `json:"vnc_port"`       // QEMU 自身 VNC（显示 BIOS/控制台或桌面）
	DesktopVNC   int    `json:"desktop_vnc"`    // 转发自 Guest 内部 5901 的桌面 VNC
	QMPPort      int    `json:"qmp_port"`       // QEMU QMP 管理端口
	AgentPort    int    `json:"agent_port"`     // 转发自 Guest 内部 Agent（剪贴板/状态）
	GatewayPort  int    `json:"gateway_port"`   // Stage 3: 用户态虚拟网关 TCP stream 端口
	SharePort    int    `json:"share_port"`     // 宿主机 WebDAV 文件共享端口
	NetworkMode  string `json:"network_mode"`   // system | netgw
	StartedAt    string `json:"started_at"`
}

func LoadVMConfig(p Paths, name string) (*VMConfig, error) {
	data, err := os.ReadFile(p.VMConfigFile(name))
	if err != nil {
		return nil, err
	}
	var cfg VMConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func SaveVMConfig(p Paths, cfg *VMConfig) error {
	if err := os.MkdirAll(p.VMDir(cfg.Name), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p.VMConfigFile(cfg.Name), data, 0o600)
}

func LoadVMRuntime(p Paths, name string) (*VMRuntime, error) {
	data, err := os.ReadFile(p.VMRuntimeFile(name))
	if err != nil {
		return nil, err
	}
	var rt VMRuntime
	if err := json.Unmarshal(data, &rt); err != nil {
		return nil, err
	}
	return &rt, nil
}

func SaveVMRuntime(p Paths, name string, rt *VMRuntime) error {
	data, err := json.MarshalIndent(rt, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p.VMRuntimeFile(name), data, 0o600)
}

func RemoveVMRuntime(p Paths, name string) {
	_ = os.Remove(p.VMRuntimeFile(name))
}

// ValidateVMName 校验实例名（仅允许字母、数字、-、_）。
func ValidateVMName(name string) error {
	if name == "" || len(name) > 48 {
		return fmt.Errorf("invalid vm name %q: must be 1..48 chars", name)
	}
	for i, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || (i > 0 && (r == '-' || r == '_'))
		if !ok {
			return fmt.Errorf("invalid vm name %q: only alphanumeric, '-' and '_' allowed", name)
		}
	}
	return nil
}

// ValidateProxyProfileName 校验代理线路名称（禁止空值、路径分隔符与 '..'，支持中英文、数字与常见连接符）。
func ValidateProxyProfileName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || len(trimmed) > 64 {
		return fmt.Errorf("invalid proxy profile name %q: must be 1..64 chars", name)
	}
	if trimmed != name {
		return fmt.Errorf("invalid proxy profile name %q: leading/trailing whitespace not allowed", name)
	}
	if strings.ContainsAny(name, `/\?#%`) || strings.Contains(name, "..") {
		return fmt.Errorf("invalid proxy profile name %q: path separators, URL delimiters, and '..' are not allowed", name)
	}
	return nil
}

// GenerateHardwareMask 生成逼真且按实例固定的非虚拟化硬件标识。
func GenerateHardwareMask(enabled bool) HardwareMask {
	// 选用常见真实 Intel / Lenovo / ASUS 风格 OUI，避开 QEMU 默认 52:54:00
	ouis := [][3]byte{
		{0x3C, 0x97, 0x0E}, // Wistron / Lenovo
		{0xB4, 0x2E, 0x99}, // Giga-Byte
		{0xD8, 0x5E, 0xD3}, // Giga-Byte
		{0xA8, 0xA1, 0x59}, // ASRock
		{0x04, 0xD9, 0xF5}, // ASUSTek
		{0x70, 0x85, 0xC2}, // ASRock
	}
	var b [24]byte
	_, _ = rand.Read(b[:])
	oui := ouis[int(b[0])%len(ouis)]
	mac := fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", oui[0], oui[1], oui[2], b[1], b[2], b[3])

	// UUID v4
	u := b[4:20]
	u[6] = (u[6] & 0x0f) | 0x40
	u[8] = (u[8] & 0x3f) | 0x80
	uuid := fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])

	profiles := []struct {
		mfr, prod, board, biosVendor, biosVer, biosDate string
	}{
		{"ASUSTeK COMPUTER INC.", "PRIME B760M-A", "PRIME B760M-A D4", "American Megatrends Inc.", "1604", "05/14/2024"},
		{"LENOVO", "ThinkCentre M70q Gen 4", "332B", "LENOVO", "M4MKT32A", "08/22/2024"},
		{"Dell Inc.", "OptiPlex 7010", "0G2M8Y", "Dell Inc.", "1.18.0", "07/11/2024"},
		{"Micro-Star International Co., Ltd.", "MS-7D98", "PRO B760M-A WIFI", "American Megatrends International, LLC.", "A.70", "06/03/2024"},
	}
	prof := profiles[int(b[20])%len(profiles)]

	serial := fmt.Sprintf("SN%02X%02X%02X%02X%02X", b[21], b[22], b[23], b[1], b[2])
	boardSerial := fmt.Sprintf("MB%02X%02X%02X%02X", b[3], b[20], b[21], b[22])
	diskSerial := fmt.Sprintf("S6B4NX0T%02X%02X%02X", b[2], b[23], b[21])

	nic := "e1000e"
	diskBus := "nvme"
	if !enabled {
		nic = "virtio-net-pci"
		diskBus = "virtio"
	}

	return HardwareMask{
		Enabled:      enabled,
		NICModel:     nic,
		MAC:          mac,
		BIOSVendor:   prof.biosVendor,
		BIOSVersion:  prof.biosVer,
		BIOSDate:     prof.biosDate,
		Manufacturer: prof.mfr,
		Product:      prof.prod,
		Serial:       serial,
		UUID:         uuid,
		BoardProduct: prof.board,
		BoardSerial:  boardSerial,
		DiskBus:      diskBus,
		DiskSerial:   diskSerial,
	}
}

// GenerateRealisticHostname 生成类似普通个人电脑的主机名（避免暴露虚拟机管理框架名称）。
func GenerateRealisticHostname() string {
	const chars = "abcdefghjkmnpqrstuvwxyz23456789"
	var b [6]byte
	_, _ = rand.Read(b[:])
	out := make([]byte, 6)
	for i := range out {
		out[i] = chars[int(b[i])%len(chars)]
	}
	return "desktop-" + string(out)
}

func NowRFC3339() string {
	return time.Now().Format(time.RFC3339)
}

// IsSafeTimezone 校验 IANA 时区标识，防止命令注入与选项注入。
func IsSafeTimezone(tz string) bool {
	if tz == "" || len(tz) > 64 || strings.Contains(tz, "..") {
		return false
	}
	first := tz[0]
	if !((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z')) {
		return false
	}
	for _, r := range tz {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '/' || r == '_' || r == '-' || r == '+'
		if !ok {
			return false
		}
	}
	return true
}

// IsSafeLocale 校验 POSIX/Ubuntu Locale 标识（如 en_US.UTF-8、id_ID.UTF-8）。
func IsSafeLocale(loc string) bool {
	if loc == "" || len(loc) > 48 {
		return false
	}
	first := loc[0]
	if !((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z')) {
		return false
	}
	for _, r := range loc {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '.' || r == '-' || r == '@'
		if !ok {
			return false
		}
	}
	return true
}

// IsSafeRegionTag 校验地区代码标签（如 US、ID、SG、JP）。
func IsSafeRegionTag(tag string) bool {
	if tag == "" {
		return true
	}
	if len(tag) > 16 {
		return false
	}
	for _, r := range tag {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_'
		if !ok {
			return false
		}
	}
	return true
}
