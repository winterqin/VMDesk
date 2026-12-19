package desktop

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"vmdesk/internal/config"
	"vmdesk/internal/qemu"
)

// GuestAgentScript 是运行在 Ubuntu VM 内的轻量代理（Python3 标准库，零外部依赖）：
// 1) 依据宿主机剪贴板策略（off / host-to-guest / bidirectional）同步 X11 剪贴板；
// 2) 自动将宿主机 SFTP 共享目录通过 sshfs 挂载到 /mnt/host/<id>。
const GuestAgentScript = `#!/usr/bin/env python3
import json
import os
import subprocess
import time
import urllib.request
import urllib.error

CFG_PATH = "/etc/host-sync.json"
LEGACY_CFG_PATH = "/etc/vmdesk-agent.json"
ENV = os.environ.copy()
ENV["DISPLAY"] = ":1"


def load_cfg():
    for path in (CFG_PATH, LEGACY_CFG_PATH):
        try:
            with open(path, "r", encoding="utf-8") as f:
                return json.load(f)
        except Exception:
            continue
    return {}


def get_xclip():
    try:
        p = subprocess.run(
            ["xclip", "-o", "-selection", "clipboard"],
            env=ENV,
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
            timeout=1.5,
        )
        if p.returncode == 0:
            return p.stdout.decode("utf-8", errors="replace")
    except Exception:
        pass
    return None


def set_xclip(text):
    try:
        p = subprocess.Popen(
            ["xclip", "-i", "-selection", "clipboard"],
            env=ENV,
            stdin=subprocess.PIPE,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
        p.communicate(text.encode("utf-8"), timeout=1.5)
    except Exception:
        pass


def ensure_mounts(cfg):
    host = cfg.get("gateway_host") or "10.0.2.2"
    port = int(cfg.get("share_port") or 0)
    token = cfg.get("token") or ""
    mounts = cfg.get("mounts") or []
    if port <= 0 or not token:
        return
    for m in mounts:
        mid = m.get("id")
        gpath = m.get("guest_path") or f"/mnt/host/{mid}"
        ro = m.get("read_only", False)
        if not mid or not gpath:
            continue
        os.makedirs(gpath, exist_ok=True)
        # 已挂载则跳过
        chk = subprocess.run(["mountpoint", "-q", gpath])
        if chk.returncode == 0:
            continue
        opts = [
            "password_stdin",
            "StrictHostKeyChecking=no",
            "UserKnownHostsFile=/dev/null",
            "allow_other",
            "reconnect",
            "cache=no",
            "attr_timeout=1",
            "entry_timeout=1",
            "negative_timeout=0",
            "ServerAliveInterval=15",
            "ServerAliveCountMax=3",
            f"port={port}",
        ]
        if ro:
            opts.append("ro")
        cmd = [
            "sshfs",
            f"share@{host}:/{mid}",
            gpath,
            "-o",
            ",".join(opts),
        ]
        try:
            p = subprocess.Popen(
                cmd,
                stdin=subprocess.PIPE,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
            )
            p.communicate((token + "\n").encode("utf-8"), timeout=8)
        except Exception:
            pass


def main():
    last_seq = 0
    last_guest_text = ""
    last_mount_check = 0.0

    while True:
        cfg = load_cfg()
        api_base = cfg.get("api_base", "").rstrip("/")
        vm_name = cfg.get("vm_name", "")
        token = cfg.get("token", "")
        now = time.time()

        if now - last_mount_check > 5.0:
            ensure_mounts(cfg)
            last_mount_check = now

        if api_base and vm_name and token:
            clip_url = f"{api_base}/api/guest/{vm_name}/{token}/clipboard"
            # 1) 拉取宿主机最新剪贴板
            try:
                req = urllib.request.Request(clip_url, method="GET")
                with urllib.request.urlopen(req, timeout=1.5) as resp:
                    data = json.loads(resp.read().decode("utf-8"))
                    mode = data.get("mode", "off")
                    seq = int(data.get("seq", 0))
                    text = data.get("text", "")
                    source = data.get("source", "")
                    if mode in ("host-to-guest", "bidirectional") and seq > last_seq and source == "host":
                        set_xclip(text)
                        last_guest_text = text
                        last_seq = seq
                    # 2) 若开启双向同步，检测 Guest 剪贴板变化并回传宿主机
                    if mode == "bidirectional":
                        cur = get_xclip()
                        if cur is not None and cur != last_guest_text:
                            last_guest_text = cur
                            payload = json.dumps({"text": cur}).encode("utf-8")
                            preq = urllib.request.Request(
                                clip_url,
                                data=payload,
                                headers={"Content-Type": "application/json"},
                                method="POST",
                            )
                            with urllib.request.urlopen(preq, timeout=1.5) as presp:
                                pdata = json.loads(presp.read().decode("utf-8"))
                                last_seq = int(pdata.get("seq", last_seq))
            except Exception:
                pass

        time.sleep(0.5)


if __name__ == "__main__":
    main()
`

// ProvisionDesktop 在运行中的纯净 Ubuntu VM 内安装轻量 XFCE 桌面、TigerVNC、中文字体与 VMDesk Agent。
func ProvisionDesktop(p config.Paths, name string) (string, error) {
	vm, err := config.LoadVMConfig(p, name)
	if err != nil {
		return "", err
	}
	if !qemu.IsRunning(p, name) {
		return "", fmt.Errorf("vm %q is not running", name)
	}

	user := vm.Username
	if user == "" {
		user = "alex"
	}

	agentB64 := base64.StdEncoding.EncodeToString([]byte(GuestAgentScript))

	script := fmt.Sprintf(`set -euo pipefail
export DEBIAN_FRONTEND=noninteractive

echo "[1/5] Checking Ubuntu APT mirror..."
if curl -fsSI --connect-timeout 4 https://mirrors.tuna.tsinghua.edu.cn/ubuntu/ >/dev/null 2>&1; then
  if [ -f /etc/apt/sources.list.d/ubuntu.sources ]; then
    sudo sed -i 's|http://archive.ubuntu.com/ubuntu|https://mirrors.tuna.tsinghua.edu.cn/ubuntu|g; s|http://security.ubuntu.com/ubuntu|https://mirrors.tuna.tsinghua.edu.cn/ubuntu|g' /etc/apt/sources.list.d/ubuntu.sources
  fi
fi

echo "[2/5] Installing lightweight XFCE4 + TigerVNC + SSHFS + XClip + CJK fonts..."
sudo apt-get update -qq
sudo apt-get install -y -qq --no-install-recommends \
  xfce4-session xfwm4 xfce4-panel xfdesktop4 xfce4-settings xfce4-terminal thunar \
  dbus-x11 x11-xserver-utils xfonts-base xauth \
  tigervnc-standalone-server tigervnc-common \
  xclip sshfs fuse3 \
  fonts-wqy-microhei fonts-dejavu-core \
  curl wget ca-certificates dnsutils iproute2 net-tools \
  mousepad

echo "[3/5] Configuring FUSE, cursor, boot speedup & display session..."
sudo sed -i 's/^#user_allow_other/user_allow_other/' /etc/fuse.conf || true
sudo mkdir -p /mnt/host
sudo chown -R %s:%s /mnt/host
sudo systemctl disable --now snapd.service snapd.socket snapd.seeded.service ModemManager.service systemd-networkd-wait-online.service 2>/dev/null || true

mkdir -p /home/%s/.vnc
cat <<'EOF' > /home/%s/.vnc/xstartup
#!/bin/sh
unset SESSION_MANAGER
unset DBUS_SESSION_BUS_ADDRESS
export XDG_SESSION_TYPE=x11
export LANG=en_US.UTF-8
xsetroot -solid "#F3EAD0" -cursor_name left_ptr || true
exec dbus-launch --exit-with-session startxfce4
EOF
chmod +x /home/%s/.vnc/xstartup
sudo chown -R %s:%s /home/%s/.vnc

sudo tee /etc/systemd/system/display-vnc.service >/dev/null <<'EOF'
[Unit]
Description=Local X11 Display Session
After=network-online.target

[Service]
Type=simple
User=%s
Group=%s
Environment=HOME=/home/%s
Environment=USER=%s
WorkingDirectory=/home/%s
ExecStartPre=-/usr/bin/vncserver -kill :1
ExecStart=/usr/bin/Xtigervnc :1 -geometry 1366x820 -depth 24 -SecurityTypes None -localhost no -rfbport 5901 -AcceptSetDesktopSize=1 -AlwaysShared -BlacklistThreshold=0 -BlacklistTimeout=0
ExecStartPost=/bin/bash -c 'sleep 1; DISPLAY=:1 /home/%s/.vnc/xstartup &'
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF

echo "[4/5] Installing local clipboard & folder sync helper..."
sudo mkdir -p /usr/local/libexec
echo %q | base64 -d | sudo tee /usr/local/libexec/host-sync.py >/dev/null
sudo chmod +x /usr/local/libexec/host-sync.py

sudo tee /etc/systemd/system/host-sync.service >/dev/null <<'EOF'
[Unit]
Description=Local Clipboard and Folder Sync Helper
After=display-vnc.service

[Service]
Type=simple
ExecStart=/usr/bin/python3 /usr/local/libexec/host-sync.py
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF

echo "[5/5] Enabling and starting services..."
sudo systemctl daemon-reload
sudo systemctl enable --now display-vnc.service
sudo systemctl enable --now host-sync.service
sleep 3
ss -tlnp | grep 5901 || true
echo "Desktop provisioning complete!"
`, user, user, user, user, user, user, user, user, user, user, user, user, user, user, agentB64)

	stdout, stderr, code, err := qemu.ExecSSH(p, name, script, 18*time.Minute)
	combined := stdout
	if stderr != "" {
		combined += "\n--- STDERR ---\n" + stderr
	}
	if err != nil || code != 0 {
		return combined, fmt.Errorf("provision-desktop failed (exit=%d, err=%v)", code, err)
	}

	vm.DesktopInstalled = true
	_ = config.SaveVMConfig(p, vm)
	return combined, nil
}

// SyncGuestAgentConfig 把宿主机最新共享端口、挂载列表与剪贴板令牌写入 VM 配置（兼容新旧服务名）。
func SyncGuestAgentConfig(p config.Paths, vm *config.VMConfig, apiBase, gatewayHost, token string, sharePort int) error {
	if !qemu.IsRunning(p, vm.Name) {
		return nil
	}
	payload := map[string]any{
		"vm_name":      vm.Name,
		"api_base":     apiBase,
		"gateway_host": gatewayHost,
		"token":        token,
		"share_port":   sharePort,
		"mounts":       vm.Mounts,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	b64 := base64.StdEncoding.EncodeToString(raw)
	cmd := fmt.Sprintf("if [ -f /etc/systemd/system/vmdesk-agent.service ]; then echo %s | base64 -d | sudo tee /etc/vmdesk-agent.json >/dev/null && sudo systemctl restart vmdesk-agent.service 2>/dev/null || true; else echo %s | base64 -d | sudo tee /etc/host-sync.json >/dev/null && sudo systemctl restart host-sync.service 2>/dev/null || true; fi", b64, b64)
	_, _, _, err = qemu.ExecSSH(p, vm.Name, cmd, 15*time.Second)
	return err
}

// ApplyGuestRuntimeTuning 向运行中的 Guest 写入幂等网络延迟优化（BBR、关闭空闲慢启动、IPv6 与 Firefox QUIC/HTTP3 策略）
// 并为既有桌面实例的 Xtigervnc 启动脚本补齐 -BlacklistThreshold=0 -BlacklistTimeout=0，防止本地网关被误拉黑。
func ApplyGuestRuntimeTuning(p config.Paths, vm *config.VMConfig) error {
	if !qemu.IsRunning(p, vm.Name) {
		return nil
	}
	disableIPv6 := 0
	if vm.Proxy.BlockIPv6 {
		disableIPv6 = 1
	}
	script := fmt.Sprintf(`set -e
# 1) 补齐 Xtigervnc 防误拉黑参数（幂等，不中断当前桌面会话，下次重启生效）
for f in /usr/local/libexec/start-desktop.sh /etc/systemd/system/display-vnc.service; do
  if [ -f "$f" ] && grep -q "Xtigervnc" "$f" && ! grep -q "BlacklistThreshold" "$f"; then
    sudo sed -i 's|-AlwaysShared|-AlwaysShared -BlacklistThreshold=0 -BlacklistTimeout=0|g' "$f" || true
  fi
done
if [ -f /etc/systemd/system/display-vnc.service ]; then
  sudo systemctl daemon-reload 2>/dev/null || true
fi

# 2) 内核高延迟代理链路 TCP 调优（BBR + fq + 关闭 idle 慢启动重置 + 大缓冲）
sudo modprobe tcp_bbr 2>/dev/null || true
CC="cubic"
if sysctl -n net.ipv4.tcp_available_congestion_control 2>/dev/null | grep -qw bbr; then
  CC="bbr"
fi
sudo tee /etc/sysctl.d/99-vmdesk-net.conf >/dev/null <<EOF
net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = ${CC}
net.ipv4.tcp_slow_start_after_idle = 0
net.ipv4.tcp_fastopen = 3
net.core.rmem_max = 16777216
net.core.wmem_max = 16777216
net.ipv4.tcp_rmem = 4096 262144 16777216
net.ipv4.tcp_wmem = 4096 262144 16777216
net.ipv6.conf.all.disable_ipv6 = %d
net.ipv6.conf.default.disable_ipv6 = %d
EOF
sudo sysctl -p /etc/sysctl.d/99-vmdesk-net.conf >/dev/null 2>&1 || true

# 3) Firefox 禁用被虚拟网关阻断的 HTTP/3 QUIC (UDP 443) 与无用 IPv6 解析，消除数百次 UDP 探测超时
sudo mkdir -p /etc/firefox
if [ ! -f /etc/firefox/syspref.js ] || ! grep -q "network.http.http3.enable" /etc/firefox/syspref.js 2>/dev/null; then
  sudo tee -a /etc/firefox/syspref.js >/dev/null <<'EOF'
pref("network.http.http3.enable", false);
pref("network.dns.disableIPv6", true);
EOF
fi
for prof in /home/*/.mozilla/firefox/*.default* /home/*/.mozilla/firefox/*; do
  if [ -d "$prof" ] && [ -f "$prof/prefs.js" ]; then
    if ! grep -q "network.http.http3.enable" "$prof/user.js" 2>/dev/null; then
      cat <<'EOF' >> "$prof/user.js"
user_pref("network.http.http3.enable", false);
user_pref("network.dns.disableIPv6", true);
EOF
    fi
  fi
done
`, disableIPv6, disableIPv6)
	_, _, _, err := qemu.ExecSSH(p, vm.Name, script, 15*time.Second)
	return err
}

// SyncGuestTimezoneAndLocale 将 vm.json 中已匹配的时区与语言幂等同步到 Guest OS 与桌面会话。
// 仅在 Guest 实际 TZ/LANG 与目标值不一致时才重启桌面会话，避免无谓中断开机速度或已有窗口。
func SyncGuestTimezoneAndLocale(p config.Paths, vm *config.VMConfig) (bool, error) {
	if vm == nil || !qemu.IsRunning(p, vm.Name) {
		return false, nil
	}
	tz := strings.TrimSpace(vm.Timezone)
	if !config.IsSafeTimezone(tz) {
		tz = "UTC"
	}
	loc := strings.TrimSpace(vm.Locale)
	if !config.IsSafeLocale(loc) {
		loc = "en_US.UTF-8"
	}
	script := fmt.Sprintf(`set -e
TARGET_TZ=%q
TARGET_LOC=%q
CHANGED=0

CUR_TZ="$(timedatectl show -p Timezone --value 2>/dev/null || cat /etc/timezone 2>/dev/null || true)"
if [ "$CUR_TZ" != "$TARGET_TZ" ]; then
  if [ -f "/usr/share/zoneinfo/$TARGET_TZ" ]; then
    sudo timedatectl set-timezone -- "$TARGET_TZ" 2>/dev/null || sudo ln -sf "/usr/share/zoneinfo/$TARGET_TZ" /etc/localtime
    printf '%%s\n' "$TARGET_TZ" | sudo tee /etc/timezone >/dev/null
    CHANGED=1
  else
    echo "WARN: zoneinfo missing for $TARGET_TZ" >&2
  fi
fi

# 确保目标 Locale 可用（若未生成则按需调用 locale-gen；缺失定义文件时回退 en_US.UTF-8 避免破坏终端与桌面）
EFFECTIVE_LOC="$TARGET_LOC"
LOC_NORM="$(printf '%%s' "$TARGET_LOC" | tr '[:upper:]' '[:lower:]' | sed 's/utf-8/utf8/')"
if ! locale -a 2>/dev/null | tr '[:upper:]' '[:lower:]' | grep -qFx "$LOC_NORM"; then
  if command -v locale-gen >/dev/null 2>&1; then
    sudo locale-gen "$TARGET_LOC" >/dev/null 2>&1 || true
  fi
  if ! locale -a 2>/dev/null | tr '[:upper:]' '[:lower:]' | grep -qFx "$LOC_NORM"; then
    EFFECTIVE_LOC="en_US.UTF-8"
    echo "WARN: locale $TARGET_LOC unavailable, keeping $EFFECTIVE_LOC" >&2
  fi
fi

CUR_LANG="$(grep '^LANG=' /etc/default/locale 2>/dev/null | head -n1 | cut -d= -f2- | tr -d '"' || true)"
if [ "$CUR_LANG" != "$EFFECTIVE_LOC" ]; then
  if command -v update-locale >/dev/null 2>&1; then
    sudo update-locale "LANG=$EFFECTIVE_LOC" >/dev/null 2>&1 || printf 'LANG=%%s\n' "$EFFECTIVE_LOC" | sudo tee /etc/default/locale >/dev/null
  else
    printf 'LANG=%%s\n' "$EFFECTIVE_LOC" | sudo tee /etc/default/locale >/dev/null
  fi
  CHANGED=1
fi

# 写入全局 shell/桌面环境变量，保证新打开的终端与浏览器直接继承匹配后的时区和语言
PROFILE_CONTENT="$(printf 'export TZ=%%s\nexport LANG=%%s\n' "$TARGET_TZ" "$EFFECTIVE_LOC")"
CUR_PROFILE="$(cat /etc/profile.d/99-vmdesk-locale.sh 2>/dev/null || true)"
if [ "$CUR_PROFILE" != "$PROFILE_CONTENT" ]; then
  printf '%%s\n' "$PROFILE_CONTENT" | sudo tee /etc/profile.d/99-vmdesk-locale.sh >/dev/null
  sudo chmod 644 /etc/profile.d/99-vmdesk-locale.sh
  CHANGED=1
fi

# 同步更新桌面用户的 ~/.vnc/xstartup 中的 TZ 与 LANG（仅在内容实际变化时写入并标记 CHANGED=1）
for xs in /home/*/.vnc/xstartup; do
  [ -f "$xs" ] || continue
  XS_OLD="$(cat "$xs")"
  XS_TMP="$(mktemp)"
  cp "$xs" "$XS_TMP"
  if grep -q '^export LANG=' "$XS_TMP"; then
    sed -i "s|^export LANG=.*|export LANG=$EFFECTIVE_LOC|" "$XS_TMP"
  elif grep -q '^export XDG_SESSION_TYPE=' "$XS_TMP"; then
    sed -i "/^export XDG_SESSION_TYPE=/a export LANG=$EFFECTIVE_LOC" "$XS_TMP"
  else
    sed -i "1a export LANG=$EFFECTIVE_LOC" "$XS_TMP"
  fi
  if grep -q '^export TZ=' "$XS_TMP"; then
    sed -i "s|^export TZ=.*|export TZ=$TARGET_TZ|" "$XS_TMP"
  else
    sed -i "/^export LANG=/a export TZ=$TARGET_TZ" "$XS_TMP"
  fi
  XS_NEW="$(cat "$XS_TMP")"
  if [ "$XS_OLD" != "$XS_NEW" ]; then
    sudo install -m 755 "$XS_TMP" "$xs"
    XS_OWNER="$(stat -c '%%U:%%G' "$(dirname "$xs")" 2>/dev/null || true)"
    if [ -n "$XS_OWNER" ]; then sudo chown "$XS_OWNER" "$xs" || true; fi
    CHANGED=1
  fi
  rm -f "$XS_TMP"
done

if [ "$CHANGED" = "1" ]; then
  if systemctl is-active --quiet vmdesk-desktop.service 2>/dev/null; then
    sudo systemctl restart vmdesk-desktop.service 2>/dev/null || true
  elif systemctl is-active --quiet display-vnc.service 2>/dev/null; then
    sudo systemctl restart display-vnc.service 2>/dev/null || true
  fi
  echo "LOCALE_TZ_UPDATED"
else
  echo "LOCALE_TZ_UNCHANGED"
fi
`, tz, loc)
	out, stderr, code, err := qemu.ExecSSH(p, vm.Name, script, 35*time.Second)
	if err != nil || code != 0 {
		return false, fmt.Errorf("sync guest tz/locale failed (code=%d): %v %s", code, err, strings.TrimSpace(stderr))
	}
	return strings.Contains(out, "LOCALE_TZ_UPDATED"), nil
}

// FixupXStartupIfNeeded 保留供后续扩展：检查 VNC 桌面状态。
func CheckDesktopVNC(p config.Paths, name string) bool {
	out, _, code, err := qemu.ExecSSH(p, name, "ss -tln | grep ':5901 '", 8*time.Second)
	return err == nil && code == 0 && strings.Contains(out, ":5901")
}
