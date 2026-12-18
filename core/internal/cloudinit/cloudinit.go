package cloudinit

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"vmdesk/internal/config"
)

// EnsureSSHKeyPair 确保 VMDesk 专用的 Ed25519 SSH 密钥对存在，返回公钥内容。
func EnsureSSHKeyPair(p config.Paths) (string, error) {
	if err := os.MkdirAll(p.SSHKeyDir(), 0o700); err != nil {
		return "", err
	}
	if data, err := os.ReadFile(p.SSHPublicKey()); err == nil {
		pub := strings.TrimSpace(string(data))
		if pub != "" {
			return pub, nil
		}
	}
	// 使用 Windows 内置 OpenSSH ssh-keygen 生成密钥（免交互、无密码，注释不暴露虚拟机框架名）
	_ = os.Remove(p.SSHPrivateKey())
	_ = os.Remove(p.SSHPublicKey())
	cmd := exec.Command("ssh-keygen", "-t", "ed25519", "-N", "", "-C", "user@desktop", "-f", p.SSHPrivateKey())
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0x08000000,
		HideWindow:    true,
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("ssh-keygen failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	data, err := os.ReadFile(p.SSHPublicKey())
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// GenerateSeedISO 为指定 VM 生成 cloud-init NoCloud 种子镜像 (seed.iso)。
func GenerateSeedISO(p config.Paths, vm *config.VMConfig) error {
	pubKey, err := EnsureSSHKeyPair(p)
	if err != nil {
		return err
	}

	hostname := vm.Hostname
	if hostname == "" {
		hostname = config.GenerateRealisticHostname()
	}
	username := vm.Username
	if username == "" {
		username = "alex"
	}
	password := vm.Password
	if password == "" {
		password = "alex1234"
	}
	gecos := strings.ToUpper(username[:1]) + username[1:]
	tz := vm.Timezone
	if tz == "" {
		tz = "UTC"
	}
	locale := vm.Locale
	if locale == "" {
		locale = "en_US.UTF-8"
	}

	instID := vm.Hardware.UUID
	if instID == "" {
		instID = "i-" + hostname
	}
	metaData := fmt.Sprintf("instance-id: %s\nlocal-hostname: %s\n", instID, hostname)

	var ipv6Block string
	if vm.Proxy.BlockIPv6 {
		ipv6Block = `
  - path: /etc/sysctl.d/99-disable-ipv6.conf
    permissions: '0644'
    content: |
      net.ipv6.conf.all.disable_ipv6 = 1
      net.ipv6.conf.default.disable_ipv6 = 1
      net.ipv6.conf.lo.disable_ipv6 = 1
`
	}

	var runcmdExtra string
	if vm.Proxy.BlockIPv6 {
		runcmdExtra += "  - sysctl --system || true\n"
	}

	// 注意：禁用拖慢启动的 snapd / ModemManager / wait-online，且 Guest 内不残留虚拟机框架标识
	userData := fmt.Sprintf(`#cloud-config
hostname: %s
manage_etc_hosts: true
timezone: %s
locale: %s
ssh_pwauth: true
disable_root: false
users:
  - name: %s
    gecos: %s
    groups: [sudo, adm, video, audio]
    shell: /bin/bash
    sudo: ["ALL=(ALL) NOPASSWD:ALL"]
    lock_passwd: false
    plain_text_passwd: %q
    ssh_authorized_keys:
      - %s
write_files:
  - path: /etc/ssh/sshd_config.d/99-local.conf
    permissions: '0644'
    content: |
      PasswordAuthentication yes
      PubkeyAuthentication yes
      UseDNS no
%sruncmd:
  - timedatectl set-timezone %s || true
  - systemctl disable --now snapd.service snapd.socket snapd.seeded.service ModemManager.service systemd-networkd-wait-online.service 2>/dev/null || true
  - systemctl reload ssh 2>/dev/null || true
%s  - sync
`,
		hostname, tz, locale, username, gecos, password, pubKey,
		ipv6Block, tz, runcmdExtra,
	)

	// network-config：自动匹配任意以太网卡（e1000e -> ens*/enp* 或 virtio -> en*），仅开 DHCPv4
	networkConfig := `version: 2
ethernets:
  any-eth:
    match:
      name: "e*"
    dhcp4: true
    dhcp6: false
    optional: true
`

	return WriteCIDATAISO(p.VMSeedISO(vm.Name), "cidata", map[string][]byte{
		"meta-data":      []byte(metaData),
		"user-data":      []byte(userData),
		"network-config": []byte(networkConfig),
	})
}
