package qemu

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"vmdesk/internal/cloudinit"
	"vmdesk/internal/config"
	"vmdesk/internal/doctor"
	"vmdesk/internal/image"
)

const (
	createNewProcessGroup = 0x00000200
	detachedProcess       = 0x00000008
	createNoWindow        = 0x08000000
)

// VMStatus 汇总单个实例的配置与实时运行态。
type VMStatus struct {
	Name             string                `json:"name"`
	State            string                `json:"state"` // running | stopped
	Config           *config.VMConfig      `json:"config"`
	Runtime          *config.VMRuntime     `json:"runtime,omitempty"`
	DiskPath         string                `json:"disk_path"`
	DiskActualMB     int64                 `json:"disk_actual_mb"`
}

// CreateOptions 创建 VM 实例的参数。
type CreateOptions struct {
	Name       string
	BaseImage  string
	CPUs       int
	MemoryMB   int
	DiskSizeGB int
	Timezone   string
	Locale     string
	RegionTag  string
	Username   string
	Password   string
	Hostname   string
	Accel      string
	MaskHW     bool
	BlockIPv6  bool
}

func CreateVM(p config.Paths, opts CreateOptions) (*config.VMConfig, error) {
	if err := p.EnsureBaseDirs(); err != nil {
		return nil, err
	}
	if err := config.ValidateVMName(opts.Name); err != nil {
		return nil, err
	}
	if _, err := os.Stat(p.VMConfigFile(opts.Name)); err == nil {
		return nil, fmt.Errorf("vm %q already exists", opts.Name)
	}
	basePath, err := image.ResolveImagePath(p, opts.BaseImage)
	if err != nil {
		return nil, err
	}
	if opts.CPUs <= 0 {
		opts.CPUs = 4
	}
	if opts.MemoryMB <= 0 {
		opts.MemoryMB = 4096
	}
	if opts.DiskSizeGB <= 0 {
		opts.DiskSizeGB = 30
	}
	if opts.Timezone == "" {
		opts.Timezone = "UTC"
	}
	if opts.Locale == "" {
		opts.Locale = "en_US.UTF-8"
	}
	if opts.Accel == "" {
		opts.Accel = "auto"
	}
	username := strings.TrimSpace(opts.Username)
	if username == "" {
		username = "alex"
	}
	password := opts.Password
	if password == "" {
		password = username + "1234"
	}
	hostname := strings.TrimSpace(opts.Hostname)
	if hostname == "" {
		hostname = config.GenerateRealisticHostname()
	}

	// 创建每 VM 独立宿主机共享目录
	vmShareDir := p.VMSharedDir(opts.Name)
	if err := os.MkdirAll(vmShareDir, 0o755); err != nil {
		return nil, err
	}

	vm := &config.VMConfig{
		Name:       opts.Name,
		BaseImage:  filepath.Base(basePath),
		CPUs:       opts.CPUs,
		MemoryMB:   opts.MemoryMB,
		DiskSizeGB: opts.DiskSizeGB,
		Timezone:   opts.Timezone,
		Locale:     opts.Locale,
		RegionTag:  opts.RegionTag,
		Hostname:   hostname,
		Username:   username,
		Password:   password,
		Accel:      opts.Accel,
		DesktopInstalled: strings.Contains(strings.ToLower(filepath.Base(basePath)), "desktop"),
		Hardware:   config.GenerateHardwareMask(opts.MaskHW),
		Proxy: config.VMProxyConfig{
			Mode:       "system",
			KillSwitch: true,
			BlockIPv6:  opts.BlockIPv6,
			RemoteDNS:  true,
		},
		Mounts: []config.MountSpec{
			{
				ID:        "default",
				HostPath:  vmShareDir,
				GuestPath: "/mnt/host",
				ReadOnly:  false,
			},
		},
		Clipboard: config.ClipboardConfig{
			Mode: "bidirectional",
		},
		CreatedAt: config.NowRFC3339(),
	}

	if err := os.MkdirAll(p.VMDir(opts.Name), 0o755); err != nil {
		return nil, err
	}
	if err := image.CreateOverlayDisk(p, basePath, p.VMDiskFile(opts.Name), opts.DiskSizeGB); err != nil {
		return nil, err
	}
	if err := cloudinit.GenerateSeedISO(p, vm); err != nil {
		return nil, err
	}
	if err := config.SaveVMConfig(p, vm); err != nil {
		return nil, err
	}
	return vm, nil
}

// StartOptions 启动选项。
type StartOptions struct {
	AccelOverride string // auto | whpx | tcg
	GatewayPort   int    // >0 时挂载用户态虚拟网关 (-netdev socket)
	WaitSSH       bool
	WaitTimeout   time.Duration
	OnStarted     func(rt *config.VMRuntime) error
}

func StartVM(p config.Paths, name string, opts StartOptions) (*config.VMRuntime, error) {
	vm, err := config.LoadVMConfig(p, name)
	if err != nil {
		return nil, fmt.Errorf("load vm %q: %w", name, err)
	}
	if IsRunning(p, name) {
		rt, _ := config.LoadVMRuntime(p, name)
		return rt, nil
	}
	if _, err := os.Stat(p.QemuBin()); err != nil {
		return nil, fmt.Errorf("qemu binary not found at %s", p.QemuBin())
	}
	// 如果 seed.iso 不存在则重新生成
	if _, err := os.Stat(p.VMSeedISO(name)); err != nil {
		if err := cloudinit.GenerateSeedISO(p, vm); err != nil {
			return nil, err
		}
	}

	accelReq := vm.Accel
	if opts.AccelOverride != "" {
		accelReq = opts.AccelOverride
	}
	accelUsed, err := resolveAccel(accelReq)
	if err != nil {
		return nil, err
	}

	// 分配空闲本地端口
	sshPort, err := allocFreePort(22200, 22999)
	if err != nil {
		return nil, err
	}
	vncDisplay, vncPort, err := allocFreeVNCPort(1, 99)
	if err != nil {
		return nil, err
	}
	desktopVNC, err := allocFreePort(15900, 15999)
	if err != nil {
		return nil, err
	}
	qmpPort, err := allocFreePort(14400, 14999)
	if err != nil {
		return nil, err
	}
	agentPort, err := allocFreePort(17910, 18499)
	if err != nil {
		return nil, err
	}

	args := buildQEMUArgs(p, vm, accelUsed, sshPort, vncDisplay, desktopVNC, qmpPort, agentPort, opts.GatewayPort)

	// 清空上次日志方便本次排障
	_ = os.Remove(p.VMSerialLog(name))
	qemuLogFile, err := os.OpenFile(p.VMQemuLog(name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, err
	}
	defer qemuLogFile.Close()

	cmd := exec.Command(p.QemuBin(), args...)
	cmd.Dir = p.QemuDir()
	cmd.Stdout = qemuLogFile
	cmd.Stderr = qemuLogFile
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNewProcessGroup | detachedProcess,
		HideWindow:    true,
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start qemu failed: %w", err)
	}

	netMode := "system"
	if opts.GatewayPort > 0 {
		netMode = "netgw"
	}

	rt := &config.VMRuntime{
		PID:         cmd.Process.Pid,
		AccelUsed:   accelUsed,
		SSHPort:     sshPort,
		VNCPort:     vncPort,
		DesktopVNC:  desktopVNC,
		QMPPort:     qmpPort,
		AgentPort:   agentPort,
		GatewayPort: opts.GatewayPort,
		NetworkMode: netMode,
		StartedAt:   config.NowRFC3339(),
	}
	if err := config.SaveVMRuntime(p, name, rt); err != nil {
		return nil, err
	}

	// 确认 QEMU 进程启动且 QMP 就绪（防止参数报错秒退）
	qmpReady := false
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if QMPPing(qmpPort) {
			qmpReady = true
			break
		}
		if !isProcessAlive(cmd.Process.Pid) {
			logData, _ := os.ReadFile(p.VMQemuLog(name))
			config.RemoveVMRuntime(p, name)
			return nil, fmt.Errorf("qemu exited immediately: %s", strings.TrimSpace(string(logData)))
		}
		time.Sleep(250 * time.Millisecond)
	}
	if !qmpReady {
		logData, _ := os.ReadFile(p.VMQemuLog(name))
		return nil, fmt.Errorf("qemu started (pid=%d) but QMP not responding: %s", cmd.Process.Pid, strings.TrimSpace(string(logData)))
	}

	if opts.OnStarted != nil {
		if err := opts.OnStarted(rt); err != nil {
			_ = StopVM(p, name, true)
			return nil, err
		}
	}

	if opts.WaitSSH {
		waitDur := opts.WaitTimeout
		if waitDur <= 0 {
			if accelUsed == "whpx" {
				waitDur = 90 * time.Second
			} else {
				// TCG 首次 cloud-init 较慢，给予充分等待时间
				waitDur = 5 * time.Minute
			}
		}
		if err := WaitSSHReady(p, name, waitDur); err != nil {
			return rt, fmt.Errorf("vm started (pid=%d) but ssh not ready within %s: %w", rt.PID, waitDur, err)
		}
	}

	return rt, nil
}

func resolveAccel(req string) (string, error) {
	_, whpxOK := doctor.CheckWHPXAvailable()
	switch strings.ToLower(strings.TrimSpace(req)) {
	case "", "auto":
		if whpxOK {
			return "whpx", nil
		}
		return "tcg", nil
	case "whpx":
		if !whpxOK {
			return "", errors.New("WHPX is requested but currently unavailable (enable Intel VT-x / AMD-V in BIOS)")
		}
		return "whpx", nil
	case "tcg":
		return "tcg", nil
	default:
		return "", fmt.Errorf("unsupported accel %q (use auto|whpx|tcg)", req)
	}
}

func qemuEscape(s string) string {
	return strings.ReplaceAll(s, ",", ",,")
}

func buildQEMUArgs(p config.Paths, vm *config.VMConfig, accel string, sshPort, vncDisplay, desktopVNC, qmpPort, agentPort, gatewayPort int) []string {
	args := []string{
		"-name", "vmdesk-" + vm.Name,
		"-machine", "q35",
		"-m", fmt.Sprintf("%d", vm.MemoryMB),
		"-smp", fmt.Sprintf("%d", vm.CPUs),
	}

	if accel == "whpx" {
		// WHPX 下不能在未完整支持 XSAVE/YMM 状态时暴露 AVX/AVX2（否则 Linux 6.8 内核会在
		// raid6_pq 等模块触发 invalid opcode 并引发 soft lockup 死锁）；关闭 svm 避免 Intel 宿主机告警。
		args = append(args, "-accel", "whpx,kernel-irqchip=off", "-cpu", "qemu64,+ssse3,+sse4.1,+sse4.2,+popcnt,-svm")
	} else {
		args = append(args, "-accel", "tcg,thread=multi", "-cpu", "max")
	}

	// 硬件伪装（主板/BIOS/序列号/UUID），默认启用；QEMU 选项内逗号必须转义为双逗号
	if vm.Hardware.Enabled {
		args = append(args,
			"-smbios", fmt.Sprintf("type=0,vendor=%s,version=%s,date=%s",
				qemuEscape(vm.Hardware.BIOSVendor), qemuEscape(vm.Hardware.BIOSVersion), qemuEscape(vm.Hardware.BIOSDate)),
			"-smbios", fmt.Sprintf("type=1,manufacturer=%s,product=%s,version=1.0,serial=%s,uuid=%s",
				qemuEscape(vm.Hardware.Manufacturer), qemuEscape(vm.Hardware.Product), qemuEscape(vm.Hardware.Serial), qemuEscape(vm.Hardware.UUID)),
			"-smbios", fmt.Sprintf("type=2,manufacturer=%s,product=%s,serial=%s",
				qemuEscape(vm.Hardware.Manufacturer), qemuEscape(vm.Hardware.BoardProduct), qemuEscape(vm.Hardware.BoardSerial)),
		)
	}

	// 系统盘：开启硬件伪装时走 Q35 原生 Intel ICH9 AHCI 控制器并自定义真实 SSD 型号与序列号（避开 QEMU HARDDISK / QEMU NVMe Ctrl）
	args = append(args, "-drive", fmt.Sprintf("id=hd0,file=%s,format=qcow2,if=none", qemuEscape(p.VMDiskFile(vm.Name))))
	if vm.Hardware.Enabled {
		serial := vm.Hardware.DiskSerial
		if serial == "" {
			serial = "S6B4NX0T123456"
		}
		args = append(args, "-device", fmt.Sprintf("ide-hd,drive=hd0,bus=ide.0,bootindex=1,model=Samsung SSD 870 EVO 1TB,serial=%s", qemuEscape(serial)))
	} else {
		args = append(args, "-device", "virtio-blk-pci,drive=hd0,bootindex=1")
	}

	// cloud-init 种子光盘（仅作数据盘，挂在独立 SATA 端口 ide.1，不作为第一启动项）
	args = append(args, "-drive", fmt.Sprintf("id=cd0,file=%s,media=cdrom,readonly=on,if=none", qemuEscape(p.VMSeedISO(vm.Name))))
	args = append(args, "-device", "ide-cd,drive=cd0,bus=ide.1")

	// 网卡与网络后端（禁用 iPXE ROM 加快启动）
	nicModel := vm.Hardware.NICModel
	if nicModel == "" {
		nicModel = "e1000e"
	}
	if gatewayPort > 0 {
		// 阶段 3：对接宿主机每 VM 独立用户态 L2 虚拟网关 (QEMU 4字节长度前缀以太网帧)
		args = append(args,
			"-netdev", fmt.Sprintf("socket,id=net0,connect=127.0.0.1:%d", gatewayPort),
		)
	} else {
		// 阶段 1/2：QEMU 用户态网络 + 本地端口转发 (SSH / Desktop VNC / Guest Agent)
		args = append(args,
			"-netdev", fmt.Sprintf("user,id=net0,hostfwd=tcp:127.0.0.1:%d-:22,hostfwd=tcp:127.0.0.1:%d-:5901,hostfwd=tcp:127.0.0.1:%d-:17900", sshPort, desktopVNC, agentPort),
		)
	}
	nicDev := fmt.Sprintf("%s,netdev=net0,romfile=", nicModel)
	if vm.Hardware.MAC != "" {
		nicDev += ",mac=" + vm.Hardware.MAC
	}
	args = append(args, "-device", nicDev)

	// 图形显示 + VNC + USB 绝对坐标指针（noVNC 鼠标不漂移！）
	args = append(args,
		"-device", "VGA,vgamem_mb=64",
		"-device", "qemu-xhci",
		"-device", "usb-tablet",
		"-vnc", fmt.Sprintf("127.0.0.1:%d", vncDisplay),
		"-display", "none",
	)

	// 串口日志 & QMP 控制通道
	args = append(args,
		"-serial", "file:"+p.VMSerialLog(vm.Name),
		"-qmp", fmt.Sprintf("tcp:127.0.0.1:%d,server=on,wait=off", qmpPort),
	)

	return args
}

func StopVM(p config.Paths, name string, force bool) error {
	rt, err := config.LoadVMRuntime(p, name)
	if err != nil {
		return nil // 本来就未运行
	}
	defer config.RemoveVMRuntime(p, name)

	if !isProcessAlive(rt.PID) {
		return nil
	}

	if !force {
		if c, err := DialQMP(rt.QMPPort, 2*time.Second); err == nil {
			_, _ = c.Execute("system_powerdown", nil)
			_ = c.Close()
			deadline := time.Now().Add(20 * time.Second)
			for time.Now().Before(deadline) {
				if !isProcessAlive(rt.PID) {
					return nil
				}
				time.Sleep(500 * time.Millisecond)
			}
		}
	}

	// QMP quit 后再强制结束进程
	if c, err := DialQMP(rt.QMPPort, 1*time.Second); err == nil {
		_, _ = c.Execute("quit", nil)
		_ = c.Close()
		time.Sleep(500 * time.Millisecond)
	}
	if isProcessAlive(rt.PID) {
		if proc, err := os.FindProcess(rt.PID); err == nil {
			_ = proc.Kill()
		}
	}
	return nil
}

func IsRunning(p config.Paths, name string) bool {
	rt, err := config.LoadVMRuntime(p, name)
	if err != nil {
		return false
	}
	if !isProcessAlive(rt.PID) {
		config.RemoveVMRuntime(p, name)
		return false
	}
	return true
}

func GetVMStatus(p config.Paths, name string) (*VMStatus, error) {
	vm, err := config.LoadVMConfig(p, name)
	if err != nil {
		return nil, err
	}
	st := &VMStatus{
		Name:     name,
		State:    "stopped",
		Config:   vm,
		DiskPath: p.VMDiskFile(name),
	}
	if fi, err := os.Stat(st.DiskPath); err == nil {
		st.DiskActualMB = fi.Size() / (1024 * 1024)
	}
	if IsRunning(p, name) {
		rt, _ := config.LoadVMRuntime(p, name)
		st.State = "running"
		st.Runtime = rt
	}
	return st, nil
}

func ListVMs(p config.Paths) ([]*VMStatus, error) {
	if err := os.MkdirAll(p.InstancesDir(), 0o755); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(p.InstancesDir())
	if err != nil {
		return nil, err
	}
	var list []*VMStatus
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if st, err := GetVMStatus(p, e.Name()); err == nil {
			list = append(list, st)
		}
	}
	return list, nil
}

// ListVMConfigs 返回全部实例的持久化配置（用于检查节点 / 线路引用关系）。
func ListVMConfigs(p config.Paths) ([]*config.VMConfig, error) {
	list, err := ListVMs(p)
	if err != nil {
		return nil, err
	}
	var out []*config.VMConfig
	for _, st := range list {
		if st != nil && st.Config != nil {
			out = append(out, st.Config)
		}
	}
	return out, nil
}

// CloneVM 从已有已关机实例克隆出新的独立差分实例（生成独立 MAC / SMBIOS / 共享目录）。
func CloneVM(p config.Paths, srcName, dstName, tzOverride, regionOverride string) (*config.VMConfig, error) {
	if err := config.ValidateVMName(dstName); err != nil {
		return nil, err
	}
	if _, err := os.Stat(p.VMConfigFile(dstName)); err == nil {
		return nil, fmt.Errorf("destination vm %q already exists", dstName)
	}
	if IsRunning(p, srcName) {
		return nil, fmt.Errorf("source vm %q is running; stop it before cloning", srcName)
	}
	srcCfg, err := config.LoadVMConfig(p, srcName)
	if err != nil {
		return nil, err
	}

	dst := *srcCfg
	dst.Name = dstName
	dst.Hostname = dstName
	if tzOverride != "" {
		dst.Timezone = tzOverride
	}
	if regionOverride != "" {
		dst.RegionTag = regionOverride
	}
	// 克隆出的新实例必须生成全新独立的硬件标识与独立共享目录，防止与原账号关联！
	dst.Hardware = config.GenerateHardwareMask(srcCfg.Hardware.Enabled)
	vmShareDir := p.VMSharedDir(dstName)
	_ = os.MkdirAll(vmShareDir, 0o755)
	dst.Mounts = []config.MountSpec{
		{
			ID:        "default",
			HostPath:  vmShareDir,
			GuestPath: "/mnt/host",
			ReadOnly:  false,
		},
	}
	dst.CreatedAt = config.NowRFC3339()

	if err := os.MkdirAll(p.VMDir(dstName), 0o755); err != nil {
		return nil, err
	}
	// 以源实例磁盘作为 backing file 创建轻量差分克隆
	if err := image.CreateOverlayDisk(p, p.VMDiskFile(srcName), p.VMDiskFile(dstName), dst.DiskSizeGB); err != nil {
		return nil, err
	}
	if err := cloudinit.GenerateSeedISO(p, &dst); err != nil {
		return nil, err
	}
	if err := config.SaveVMConfig(p, &dst); err != nil {
		return nil, err
	}
	return &dst, nil
}

func DeleteVM(p config.Paths, name string, force bool) error {
	if IsRunning(p, name) {
		if !force {
			return fmt.Errorf("vm %q is running; stop it first or pass --force", name)
		}
		_ = StopVM(p, name, true)
	}
	return os.RemoveAll(p.VMDir(name))
}

// ExecSSH 通过纯 Go 内置 SSH 客户端（golang.org/x/crypto/ssh）在运行中的 VM 内执行命令，
// 全程内存直连，不拉起任何外部 cmd/ssh.exe 子进程，彻底杜绝 Windows 黑框闪烁。
func ExecSSH(p config.Paths, name string, remoteCmd string, timeout time.Duration) (string, string, int, error) {
	vm, err := config.LoadVMConfig(p, name)
	if err != nil {
		return "", "", -1, err
	}
	rt, err := config.LoadVMRuntime(p, name)
	if err != nil || !isProcessAlive(rt.PID) {
		return "", "", -1, fmt.Errorf("vm %q is not running", name)
	}
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	user := vm.Username
	if user == "" {
		user = "alex"
	}

	var auths []ssh.AuthMethod
	if keyBytes, kerr := os.ReadFile(p.SSHPrivateKey()); kerr == nil {
		if signer, serr := ssh.ParsePrivateKey(keyBytes); serr == nil {
			auths = append(auths, ssh.PublicKeys(signer))
		}
	}
	if vm.Password != "" {
		auths = append(auths, ssh.Password(vm.Password))
	}

	sshCfg := &ssh.ClientConfig{
		User:            user,
		Auth:            auths,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         5 * time.Second,
	}

	addr := fmt.Sprintf("127.0.0.1:%d", rt.SSHPort)
	rawConn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return "", "", -1, err
	}
	_ = rawConn.SetDeadline(time.Now().Add(8 * time.Second))
	cconn, chans, reqs, err := ssh.NewClientConn(rawConn, addr, sshCfg)
	if err != nil {
		_ = rawConn.Close()
		return "", "", -1, err
	}
	_ = rawConn.SetDeadline(time.Time{})

	client := ssh.NewClient(cconn, chans, reqs)
	defer client.Close()

	sess, err := client.NewSession()
	if err != nil {
		return "", "", -1, err
	}
	defer sess.Close()

	var stdout, stderr bytes.Buffer
	sess.Stdout = &stdout
	sess.Stderr = &stderr

	done := make(chan error, 1)
	go func() {
		done <- sess.Run(remoteCmd)
	}()

	select {
	case err := <-done:
		if err != nil {
			var exitErr *ssh.ExitError
			if errors.As(err, &exitErr) {
				return stdout.String(), stderr.String(), exitErr.ExitStatus(), nil
			}
			return stdout.String(), stderr.String(), -1, err
		}
		return stdout.String(), stderr.String(), 0, nil
	case <-time.After(timeout):
		_ = sess.Close()
		_ = client.Close()
		return stdout.String(), stderr.String(), -1, fmt.Errorf("ssh exec timed out after %s", timeout)
	}
}

func WaitSSHReady(p config.Paths, name string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !IsRunning(p, name) {
			return fmt.Errorf("vm %q stopped unexpectedly while waiting for ssh", name)
		}
		out, _, code, err := ExecSSH(p, name, "echo VMDESK_SSH_OK", 10*time.Second)
		if err == nil && code == 0 && strings.Contains(out, "VMDESK_SSH_OK") {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("timeout waiting for ssh on %s", name)
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	const processQueryLimitedInfo = 0x1000
	h, err := syscall.OpenProcess(processQueryLimitedInfo, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var exitCode uint32
	if err := syscall.GetExitCodeProcess(h, &exitCode); err != nil {
		return false
	}
	// STILL_ACTIVE = 259
	return exitCode == 259
}

func allocFreePort(minPort, maxPort int) (int, error) {
	for port := minPort; port <= maxPort; port++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			_ = ln.Close()
			return port, nil
		}
	}
	return 0, fmt.Errorf("no free tcp port in range %d..%d", minPort, maxPort)
}

func allocFreeVNCPort(minDisp, maxDisp int) (int, int, error) {
	for d := minDisp; d <= maxDisp; d++ {
		port := 5900 + d
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			_ = ln.Close()
			return d, port, nil
		}
	}
	return 0, 0, fmt.Errorf("no free vnc port in 5900+%d..%d", minDisp, maxDisp)
}
