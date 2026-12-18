package doctor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"vmdesk/internal/config"
)

const createNoWindow = 0x08000000

var (
	qemuVerMu     sync.Mutex
	qemuVerPath   string
	qemuVerCached string
)

// Report 汇总本机运行 VMDesk 所需的软硬件就绪状态。
type Report struct {
	HomeDir             string   `json:"home_dir"`
	QemuInstalled       bool     `json:"qemu_installed"`
	QemuPath            string   `json:"qemu_path"`
	QemuVersion         string   `json:"qemu_version"`
	QemuImgInstalled    bool     `json:"qemu_img_installed"`
	WHPXDLLPresent      bool     `json:"whpx_dll_present"`
	WHPXAvailable       bool     `json:"whpx_available"`
	RecommendedAccel    string   `json:"recommended_accel"`
	BIOSVirtualization  string   `json:"bios_virtualization"`
	SingBoxInstalled    bool     `json:"singbox_installed"`
	SingBoxPath         string   `json:"singbox_path"`
	Images              []string `json:"images"`
	Warnings            []string `json:"warnings"`
	ReadyForStage1      bool     `json:"ready_for_stage1"`
}

// CheckWHPXAvailable 直接调用 Windows WinHvPlatform.dll 检查 WHPX 是否已就绪。
func CheckWHPXAvailable() (dllPresent bool, available bool) {
	dll := syscall.NewLazyDLL("WinHvPlatform.dll")
	if err := dll.Load(); err != nil {
		return false, false
	}
	proc := dll.NewProc("WHvGetCapability")
	if err := proc.Find(); err != nil {
		return true, false
	}
	var val uint64
	var written uint32
	// WHvCapabilityCodeHypervisorPresent = 0x00000000
	hr, _, _ := proc.Call(
		uintptr(0),
		uintptr(unsafe.Pointer(&val)),
		uintptr(unsafe.Sizeof(val)),
		uintptr(unsafe.Pointer(&written)),
	)
	if hr == 0 && val != 0 {
		return true, true
	}
	return true, false
}

func Run(p config.Paths) Report {
	rep := Report{
		HomeDir:     p.Home,
		QemuPath:    p.QemuBin(),
		SingBoxPath: p.SingBoxBin(),
		Images:      []string{},
		Warnings:    []string{},
	}

	if _, err := os.Stat(p.QemuBin()); err == nil {
		rep.QemuInstalled = true
		rep.QemuVersion = cachedQemuVersion(p.QemuBin())
	} else {
		rep.Warnings = append(rep.Warnings, "QEMU 未安装到 "+p.QemuDir())
	}

	if _, err := os.Stat(p.QemuImgBin()); err == nil {
		rep.QemuImgInstalled = true
	}

	if _, err := os.Stat(p.SingBoxBin()); err == nil {
		rep.SingBoxInstalled = true
	}

	rep.WHPXDLLPresent, rep.WHPXAvailable = CheckWHPXAvailable()
	if rep.WHPXAvailable {
		rep.RecommendedAccel = "whpx"
		rep.BIOSVirtualization = "enabled"
	} else {
		rep.RecommendedAccel = "tcg"
		rep.BIOSVirtualization = "disabled_or_hypervisor_off"
		rep.Warnings = append(rep.Warnings,
			"当前 WHPX 未激活（实测固件/BIOS Intel VT-x 关闭或 Hypervisor 未启动）。"+
				"当前将自动回退到 TCG 多线程软加速以便立即使用；如需满速硬件加速，请重启进入 BIOS 开启 Intel Virtualization Technology (VT-x)，开启后 VMDesk 会自动切换至 WHPX。")
	}

	entries, err := os.ReadDir(p.ImagesDir())
	if err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext == ".img" || ext == ".qcow2" || ext == ".iso" {
				rep.Images = append(rep.Images, e.Name())
			}
		}
	}
	if len(rep.Images) == 0 {
		rep.Warnings = append(rep.Warnings, "镜像目录为空，请运行 `vmdesk image pull ubuntu-24.04`")
	}

	rep.ReadyForStage1 = rep.QemuInstalled && rep.QemuImgInstalled && len(rep.Images) > 0
	return rep
}

func cachedQemuVersion(qemuBin string) string {
	qemuVerMu.Lock()
	defer qemuVerMu.Unlock()
	if qemuVerPath == qemuBin && qemuVerCached != "" {
		return qemuVerCached
	}
	cmd := exec.Command(qemuBin, "--version")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNoWindow,
		HideWindow:    true,
	}
	if out, err := cmd.CombinedOutput(); err == nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(lines) > 0 {
			qemuVerPath = qemuBin
			qemuVerCached = strings.TrimSpace(lines[0])
			return qemuVerCached
		}
	}
	return ""
}
