package api

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"vmdesk/internal/clipboard"
	"vmdesk/internal/config"
	"vmdesk/internal/desktop"
	"vmdesk/internal/doctor"
	"vmdesk/internal/image"
	"vmdesk/internal/proxy"
	"vmdesk/internal/qemu"
	"vmdesk/internal/share"
	"vmdesk/internal/vncproxy"
)

// GatewayController 为 Stage 3 用户态虚拟网络网关 + sing-box 双层代理预留的接口。
type GatewayController interface {
	EnsureGateway(vm *config.VMConfig, gcfg *config.GlobalConfig) (gatewayPort int, gatewayIP string, err error)
	BindHostForwards(vmName string, sshPort, desktopVNC, agentPort int) error
	SetSharePort(vmName string, sharePort int)
	ProbeExit(vmName string) (config.ProxyTestResult, error)
	StopGateway(vmName string)
	Stats(vmName string) map[string]any
}

type JobStatus struct {
	ID        string `json:"id"`
	VM        string `json:"vm"`
	Kind      string `json:"kind"`
	State     string `json:"state"` // running | done | failed
	Output    string `json:"output"`
	Error     string `json:"error,omitempty"`
	StartedAt string `json:"started_at"`
	EndedAt   string `json:"ended_at,omitempty"`
}

type Daemon struct {
	paths  config.Paths
	addr   string
	clip   *clipboard.Broker
	gwCtrl GatewayController
	mu     sync.Mutex
	cfgMu  sync.Mutex
	shares        map[string]*share.Server
	jobs          map[string]*JobStatus
	vncReadyCache map[string]string
	startingVMs   map[string]bool
}

func NewDaemon(p config.Paths, addr string, gw GatewayController) *Daemon {
	if addr == "" {
		addr = "127.0.0.1:17890"
	}
	return &Daemon{
		paths:         p,
		addr:          addr,
		clip:          clipboard.NewBroker(),
		gwCtrl:        gw,
		shares:        map[string]*share.Server{},
		jobs:          map[string]*JobStatus{},
		vncReadyCache: map[string]string{},
		startingVMs:   map[string]bool{},
	}
}

// Handler 构建完整 Daemon HTTP 路由（便于 ListenAndServe 与 httptest 单元测试共用）。
func (d *Daemon) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", d.handleHealth)
	mux.HandleFunc("/api/doctor", d.handleDoctor)
	mux.HandleFunc("/api/images", d.handleImages)
	mux.HandleFunc("/api/images/pull", d.handleImagePull)
	mux.HandleFunc("/api/vms", d.handleVMs)
	mux.HandleFunc("/api/vms/", d.handleVMSub)
	mux.HandleFunc("/api/proxy/nodes", d.handleProxyNodes)
	mux.HandleFunc("/api/proxy/nodes/", d.handleProxyNodeSub)
	mux.HandleFunc("/api/proxy/subscription", d.handleProxySubscription)
	mux.HandleFunc("/api/proxy/profiles", d.handleProxyProfiles)
	mux.HandleFunc("/api/proxy/profiles/", d.handleProxyProfileSub)
	mux.HandleFunc("/api/jobs/", d.handleJob)
	mux.HandleFunc("/api/guest/", d.handleGuestAgent)
	mux.HandleFunc("/ws/vms/", d.handleVNCWS)
	return withCORS(mux)
}

func (d *Daemon) ListenAndServe() error {
	if err := d.paths.EnsureBaseDirs(); err != nil {
		return err
	}
	// 为已在运行的 VM 自动挂起 SFTP 共享服务
	if vms, err := qemu.ListVMs(d.paths); err == nil {
		for _, st := range vms {
			if st.State == "running" {
				go d.ensureHostServicesForVM(st.Config)
			}
		}
	}

	srv := &http.Server{
		Addr:              d.addr,
		Handler:           d.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return srv.ListenAndServe()
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]any{"ok": false, "error": err.Error()})
}

func (d *Daemon) apiPortString() string {
	parts := strings.Split(d.addr, ":")
	if len(parts) > 1 {
		return parts[len(parts)-1]
	}
	return "17890"
}

func (d *Daemon) ensureHostServicesForVM(vm *config.VMConfig) {
	token := d.clip.EnsureToken(vm.Name)

	d.mu.Lock()
	srv, ok := d.shares[vm.Name]
	if !ok {
		s, err := share.NewServer(vm.Name, token, vm.Mounts)
		if err == nil {
			d.shares[vm.Name] = s
			srv = s
		}
	} else {
		srv.UpdateMounts(vm.Mounts)
	}
	d.mu.Unlock()

	if srv == nil {
		return
	}
	if d.gwCtrl != nil {
		d.gwCtrl.SetSharePort(vm.Name, srv.Port())
	}
	if rt, err := config.LoadVMRuntime(d.paths, vm.Name); err == nil {
		rt.SharePort = srv.Port()
		_ = config.SaveVMRuntime(d.paths, vm.Name, rt)
		gwHost := "10.0.2.2"
		if rt.NetworkMode == "netgw" {
			gwHost = "10.88.0.1"
		}
		apiBase := fmt.Sprintf("http://%s:%s", gwHost, d.apiPortString())
		// 异步同步给 Guest Agent（若 Guest 尚未就绪或未装桌面会安静忽略）
		_ = desktop.SyncGuestAgentConfig(d.paths, vm, apiBase, gwHost, token, srv.Port())
		_ = desktop.ApplyGuestRuntimeTuning(d.paths, vm)
	}
}

func (d *Daemon) stopHostServicesForVM(name string) {
	d.mu.Lock()
	if s, ok := d.shares[name]; ok {
		_ = s.Close()
		delete(d.shares, name)
	}
	delete(d.vncReadyCache, name)
	d.mu.Unlock()
	if d.gwCtrl != nil {
		d.gwCtrl.StopGateway(name)
	}
}

func (d *Daemon) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"service": "vmdesk-daemon",
		"home":    d.paths.Home,
		"time":    config.NowRFC3339(),
	})
}

func (d *Daemon) handleDoctor(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "doctor": doctor.Run(d.paths)})
}

func (d *Daemon) handleImages(w http.ResponseWriter, r *http.Request) {
	list, err := image.List(d.paths)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "images": list})
}

func (d *Daemon) handleImagePull(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, fmt.Errorf("method not allowed"))
		return
	}
	var req struct {
		Alias string `json:"alias"`
		Force bool   `json:"force"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Alias == "" {
		req.Alias = "ubuntu-24.04"
	}
	info, err := image.Pull(d.paths, req.Alias, req.Force, nil)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "image": info})
}

func (d *Daemon) handleVMs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list, err := qemu.ListVMs(d.paths)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "vms": list})

	case http.MethodPost:
		var req struct {
			Name       string `json:"name"`
			BaseImage  string `json:"base_image"`
			CPUs       int    `json:"cpus"`
			MemoryMB   int    `json:"memory_mb"`
			DiskSizeGB int    `json:"disk_size_gb"`
			Timezone   string `json:"timezone"`
			Locale     string `json:"locale"`
			RegionTag  string `json:"region_tag"`
			Username   string `json:"username"`
			Password   string `json:"password"`
			Hostname   string `json:"hostname"`
			MaskHW     *bool  `json:"mask_hw"`
			BlockIPv6  *bool  `json:"block_ipv6"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, err)
			return
		}
		maskHW := true
		if req.MaskHW != nil {
			maskHW = *req.MaskHW
		}
		blockIPv6 := true
		if req.BlockIPv6 != nil {
			blockIPv6 = *req.BlockIPv6
		}
		vm, err := qemu.CreateVM(d.paths, qemu.CreateOptions{
			Name:       req.Name,
			BaseImage:  req.BaseImage,
			CPUs:       req.CPUs,
			MemoryMB:   req.MemoryMB,
			DiskSizeGB: req.DiskSizeGB,
			Timezone:   req.Timezone,
			Locale:     req.Locale,
			RegionTag:  req.RegionTag,
			Username:   req.Username,
			Password:   req.Password,
			Hostname:   req.Hostname,
			MaskHW:     maskHW,
			BlockIPv6:  blockIPv6,
		})
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "vm": vm})

	default:
		writeErr(w, 405, fmt.Errorf("method not allowed"))
	}
}

func (d *Daemon) handleVMSub(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/vms/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeErr(w, 404, fmt.Errorf("missing vm name"))
		return
	}
	name := parts[0]
	if err := config.ValidateVMName(name); err != nil {
		writeErr(w, 400, err)
		return
	}
	sub := ""
	if len(parts) > 1 {
		sub = parts[1]
	}

	if sub == "" {
		switch r.Method {
		case http.MethodGet:
			st, err := qemu.GetVMStatus(d.paths, name)
			if err != nil {
				writeErr(w, 404, err)
				return
			}
			var gwStats map[string]any
			if d.gwCtrl != nil {
				gwStats = d.gwCtrl.Stats(name)
			}
			writeJSON(w, 200, map[string]any{"ok": true, "status": st, "gateway": gwStats})
		case http.MethodDelete:
			force := r.URL.Query().Get("force") == "true"
			d.stopHostServicesForVM(name)
			if err := qemu.DeleteVM(d.paths, name, force); err != nil {
				writeErr(w, 400, err)
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "deleted": name})
		default:
			writeErr(w, 405, fmt.Errorf("method not allowed"))
		}
		return
	}

	switch sub {
	case "start":
		var req struct {
			Accel   string `json:"accel"`
			WaitSSH bool   `json:"wait_ssh"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		// 防止启动（含出口探测）期间与并发 /proxy 或 /config 修改发生 TOCTOU 竞态
		d.mu.Lock()
		if d.startingVMs[name] {
			d.mu.Unlock()
			writeErr(w, 409, fmt.Errorf("虚拟机正在启动中，请稍候再试"))
			return
		}
		d.startingVMs[name] = true
		d.mu.Unlock()
		defer func() {
			d.mu.Lock()
			delete(d.startingVMs, name)
			d.mu.Unlock()
		}()

		vm, err := config.LoadVMConfig(d.paths, name)
		if err != nil {
			writeErr(w, 404, err)
			return
		}
		alreadyRunning := qemu.IsRunning(d.paths, name)
		gwPort := 0
		var exitSync map[string]any
		exitSyncWarning := ""
		createdGateway := false

		if d.gwCtrl != nil {
			d.cfgMu.Lock()
			gcfg, gLoadErr := config.LoadGlobalConfig(d.paths)
			d.cfgMu.Unlock()
			if gLoadErr == nil {
				// 关机状态下重新启动时，先释放可能残留的旧网关，确保使用最新代理配置与干净 DNS 缓存
				if !alreadyRunning {
					d.gwCtrl.StopGateway(name)
				}
				p, _, gerr := d.gwCtrl.EnsureGateway(vm, gcfg)
				if gerr != nil {
					writeErr(w, 500, gerr)
					return
				}
				gwPort = p
				createdGateway = !alreadyRunning

				// 启动前检测代理出口 IP，自动匹配时区 / 语言 / 地区并持久化到 vm.json
				effMode := vm.Proxy.Mode
				if vm.Proxy.ProfileName != "" {
					if prof, ok := gcfg.ProxyProfiles[vm.Proxy.ProfileName]; ok {
						effMode = prof.Mode
					}
				}
				if !alreadyRunning && (effMode == "direct" || effMode == "relay") {
					probeRes, perr := d.gwCtrl.ProbeExit(name)
					if perr == nil && probeRes.OK {
						updated := false
						persistFailed := false
						tz := strings.TrimSpace(probeRes.Timezone)
						if config.IsSafeTimezone(tz) && tz != vm.Timezone {
							vm.Timezone = tz
							updated = true
						}
						country := strings.ToUpper(strings.TrimSpace(probeRes.Country))
						if country != "" && config.IsSafeRegionTag(country) {
							loc := proxy.MatchLocaleForCountry(country)
							if country != vm.RegionTag {
								vm.RegionTag = country
								updated = true
							}
							if loc != vm.Locale {
								vm.Locale = loc
								updated = true
							}
						}
						if updated {
							if serr := config.SaveVMConfig(d.paths, vm); serr != nil {
								persistFailed = true
								exitSyncWarning = fmt.Sprintf("save matched tz/locale failed: %v", serr)
							}
						}
						exitSync = map[string]any{
							"matched":   true,
							"changed":   updated,
							"persisted": !persistFailed,
							"ip":        probeRes.IP,
							"country":   probeRes.Country,
							"city":      probeRes.City,
							"org":       probeRes.Org,
							"timezone":  vm.Timezone,
							"locale":    vm.Locale,
							"region":    vm.RegionTag,
						}
					} else if perr != nil {
						exitSyncWarning = fmt.Sprintf("开机前出口检测失败（沿用已有配置 %s / %s）: %v", vm.Timezone, vm.Locale, perr)
					}
				}
			}
		}
		rt, err := qemu.StartVM(d.paths, name, qemu.StartOptions{
			AccelOverride: req.Accel,
			GatewayPort:   gwPort,
			WaitSSH:       req.WaitSSH,
			OnStarted: func(rt *config.VMRuntime) error {
				if d.gwCtrl != nil && gwPort > 0 {
					return d.gwCtrl.BindHostForwards(name, rt.SSHPort, rt.DesktopVNC, rt.AgentPort)
				}
				return nil
			},
		})
		if err != nil {
			// 仅当 QEMU 确实未在运行时才清理网关，避免 WaitSSH/QMP 超时误拆掉运行中 VM 的网络栈
			if createdGateway && d.gwCtrl != nil && rt == nil && !qemu.IsRunning(d.paths, name) {
				d.gwCtrl.StopGateway(name)
			}
			writeErr(w, 500, err)
			return
		}
		d.mu.Lock()
		delete(d.vncReadyCache, name)
		d.mu.Unlock()
		vmSnap := *vm
		syncGuest := func() {
			if changed, serr := desktop.SyncGuestTimezoneAndLocale(d.paths, &vmSnap); serr != nil {
				fmt.Fprintf(os.Stderr, "warn: sync guest tz/locale for %s failed: %v\n", name, serr)
			} else if changed {
				// 桌面因时区/语言切换而重启，刷新就绪缓存使前端重新探测
				d.mu.Lock()
				delete(d.vncReadyCache, name)
				d.mu.Unlock()
			}
			d.ensureHostServicesForVM(&vmSnap)
		}
		if req.WaitSSH {
			syncGuest()
		} else {
			go func() {
				// 等待 SSH 就绪后自动同步时区/语言、宿主机共享目录、剪贴板与网络/VNC 运行态优化
				if err := qemu.WaitSSHReady(d.paths, name, 3*time.Minute); err == nil {
					syncGuest()
				}
			}()
		}
		writeJSON(w, 200, map[string]any{
			"ok":                true,
			"runtime":           rt,
			"vm":                vm,
			"exit_sync":         exitSync,
			"exit_sync_warning": exitSyncWarning,
		})

	case "stop":
		var req struct {
			Force bool `json:"force"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		d.stopHostServicesForVM(name)
		if err := qemu.StopVM(d.paths, name, req.Force); err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "state": "stopped"})

	case "exec":
		var req struct {
			Command string `json:"command"`
			Timeout int    `json:"timeout"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, err)
			return
		}
		timeout := time.Duration(req.Timeout) * time.Second
		if timeout <= 0 {
			timeout = 2 * time.Minute
		}
		stdout, stderr, code, err := qemu.ExecSSH(d.paths, name, req.Command, timeout)
		writeJSON(w, 200, map[string]any{
			"ok":        err == nil && code == 0,
			"exit_code": code,
			"stdout":    stdout,
			"stderr":    stderr,
			"error":     errStr(err),
		})

	case "logs":
		logType := r.URL.Query().Get("type")
		if logType == "" {
			logType = "serial"
		}
		p := d.paths.VMSerialLog(name)
		if logType == "qemu" {
			p = d.paths.VMQemuLog(name)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			writeJSON(w, 200, map[string]any{"ok": true, "type": logType, "content": ""})
			return
		}
		lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		if len(lines) > 150 {
			lines = lines[len(lines)-150:]
		}
		writeJSON(w, 200, map[string]any{"ok": true, "type": logType, "content": strings.Join(lines, "\n")})

	case "provision-desktop":
		jobID := fmt.Sprintf("prov-%s-%d", name, time.Now().Unix())
		job := &JobStatus{
			ID:        jobID,
			VM:        name,
			Kind:      "provision-desktop",
			State:     "running",
			StartedAt: config.NowRFC3339(),
		}
		d.mu.Lock()
		d.jobs[jobID] = job
		d.mu.Unlock()

		go func() {
			out, err := desktop.ProvisionDesktop(d.paths, name)
			d.mu.Lock()
			job.Output = out
			job.EndedAt = config.NowRFC3339()
			if err != nil {
				job.State = "failed"
				job.Error = err.Error()
			} else {
				job.State = "done"
			}
			d.mu.Unlock()
			if err == nil {
				if vm, verr := config.LoadVMConfig(d.paths, name); verr == nil {
					d.ensureHostServicesForVM(vm)
				}
			}
		}()
		writeJSON(w, 202, map[string]any{"ok": true, "job": job})

	case "commit-template":
		var req struct {
			As string `json:"as"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.As) == "" {
			writeErr(w, 400, fmt.Errorf("missing template name 'as'"))
			return
		}
		if qemu.IsRunning(d.paths, name) {
			writeErr(w, 400, fmt.Errorf("stop vm %q before committing template", name))
			return
		}
		dst, err := image.CommitToTemplate(d.paths, d.paths.VMDiskFile(name), req.As)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "template_path": dst})

	case "clone":
		var req struct {
			DstName   string `json:"dst_name"`
			Timezone  string `json:"timezone"`
			RegionTag string `json:"region_tag"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.DstName) == "" {
			writeErr(w, 400, fmt.Errorf("missing dst_name"))
			return
		}
		cloned, err := qemu.CloneVM(d.paths, name, req.DstName, req.Timezone, req.RegionTag)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "vm": cloned})

	case "mounts":
		d.handleMounts(w, r, name, parts[2:])

	case "clipboard":
		d.handleClipboard(w, r, name, parts[2:])

	case "proxy":
		d.handleVMProxy(w, r, name, parts[2:])

	case "config":
		d.handleVMConfigUpdate(w, r, name)

	case "optimize-desktop":
		d.handleOptimizeDesktop(w, r, name)

	case "vnc-ready":
		rt, err := config.LoadVMRuntime(d.paths, name)
		if err != nil || !qemu.IsRunning(d.paths, name) {
			d.mu.Lock()
			delete(d.vncReadyCache, name)
			d.mu.Unlock()
			writeJSON(w, 200, map[string]any{"ok": true, "desktop_ready": false})
			return
		}
		sessionKey := fmt.Sprintf("%d:%s", rt.PID, rt.StartedAt)
		d.mu.Lock()
		cached := d.vncReadyCache[name] == sessionKey
		d.mu.Unlock()
		if cached {
			writeJSON(w, 200, map[string]any{"ok": true, "desktop_ready": true})
			return
		}
		ready := probeRFBPort(rt.DesktopVNC)
		if ready {
			d.mu.Lock()
			d.vncReadyCache[name] = sessionKey
			d.mu.Unlock()
		}
		writeJSON(w, 200, map[string]any{"ok": true, "desktop_ready": ready})

	default:
		writeErr(w, 404, fmt.Errorf("unknown vm action %q", sub))
	}
}

func (d *Daemon) handleMounts(w http.ResponseWriter, r *http.Request, name string, rest []string) {
	vm, err := config.LoadVMConfig(d.paths, name)
	if err != nil {
		writeErr(w, 404, err)
		return
	}
	if len(rest) == 1 && rest[0] == "sync" && r.Method == http.MethodPost {
		d.ensureHostServicesForVM(vm)
		writeJSON(w, 200, map[string]any{"ok": true, "mounts": vm.Mounts})
		return
	}
	if len(rest) == 1 && r.Method == http.MethodDelete {
		id := rest[0]
		filtered := vm.Mounts[:0]
		for _, m := range vm.Mounts {
			if m.ID != id {
				filtered = append(filtered, m)
			}
		}
		vm.Mounts = filtered
		_ = config.SaveVMConfig(d.paths, vm)
		go d.ensureHostServicesForVM(vm)
		writeJSON(w, 200, map[string]any{"ok": true, "mounts": vm.Mounts})
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, 200, map[string]any{"ok": true, "mounts": vm.Mounts})
	case http.MethodPost:
		var req struct {
			HostPath  string `json:"host_path"`
			GuestPath string `json:"guest_path"`
			ReadOnly  bool   `json:"read_only"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.HostPath == "" {
			writeErr(w, 400, fmt.Errorf("host_path required"))
			return
		}
		id := fmt.Sprintf("share-%d", time.Now().Unix()%10000)
		gpath := req.GuestPath
		if gpath == "" {
			gpath = "/mnt/host/" + id
		}
		vm.Mounts = append(vm.Mounts, config.MountSpec{
			ID:        id,
			HostPath:  req.HostPath,
			GuestPath: gpath,
			ReadOnly:  req.ReadOnly,
		})
		_ = config.SaveVMConfig(d.paths, vm)
		go d.ensureHostServicesForVM(vm)
		writeJSON(w, 200, map[string]any{"ok": true, "mounts": vm.Mounts})
	default:
		writeErr(w, 405, fmt.Errorf("method not allowed"))
	}
}

func (d *Daemon) handleClipboard(w http.ResponseWriter, r *http.Request, name string, rest []string) {
	vm, err := config.LoadVMConfig(d.paths, name)
	if err != nil {
		writeErr(w, 404, err)
		return
	}
	if len(rest) == 1 && rest[0] == "mode" && (r.Method == http.MethodPut || r.Method == http.MethodPost) {
		var req struct {
			Mode string `json:"mode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, err)
			return
		}
		switch req.Mode {
		case "off", "host-to-guest", "bidirectional":
		default:
			writeErr(w, 400, fmt.Errorf("invalid clipboard mode %q", req.Mode))
			return
		}
		vm.Clipboard.Mode = req.Mode
		_ = config.SaveVMConfig(d.paths, vm)
		writeJSON(w, 200, map[string]any{"ok": true, "clipboard": vm.Clipboard})
		return
	}
	switch r.Method {
	case http.MethodGet:
		entry := d.clip.Get(name, vm.Clipboard.Mode)
		writeJSON(w, 200, map[string]any{"ok": true, "mode": vm.Clipboard.Mode, "entry": entry})
	case http.MethodPost:
		var req struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, err)
			return
		}
		entry, ok := d.clip.Set(name, vm.Clipboard.Mode, "host", req.Text)
		writeJSON(w, 200, map[string]any{"ok": ok, "mode": vm.Clipboard.Mode, "entry": entry})
	default:
		writeErr(w, 405, fmt.Errorf("method not allowed"))
	}
}

func (d *Daemon) handleGuestAgent(w http.ResponseWriter, r *http.Request) {
	// /api/guest/{vm}/{token}/clipboard
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/guest/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) < 3 || parts[2] != "clipboard" {
		writeErr(w, 404, fmt.Errorf("invalid guest endpoint"))
		return
	}
	name, token := parts[0], parts[1]
	if !d.clip.ValidateToken(name, token) {
		writeErr(w, 403, fmt.Errorf("invalid guest token"))
		return
	}
	vm, err := config.LoadVMConfig(d.paths, name)
	if err != nil {
		writeErr(w, 404, err)
		return
	}
	switch r.Method {
	case http.MethodGet:
		e := d.clip.Get(name, vm.Clipboard.Mode)
		writeJSON(w, 200, map[string]any{
			"mode":   vm.Clipboard.Mode,
			"text":   e.Text,
			"source": e.Source,
			"seq":    e.Seq,
		})
	case http.MethodPost:
		var req struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, err)
			return
		}
		e, ok := d.clip.Set(name, vm.Clipboard.Mode, "guest", req.Text)
		writeJSON(w, 200, map[string]any{
			"ok":   ok,
			"mode": vm.Clipboard.Mode,
			"seq":  e.Seq,
		})
	default:
		writeErr(w, 405, fmt.Errorf("method not allowed"))
	}
}

func (d *Daemon) handleProxyNodes(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		d.cfgMu.Lock()
		gcfg, err := config.LoadGlobalConfig(d.paths)
		d.cfgMu.Unlock()
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "nodes": gcfg.ProxyNodes})
	case http.MethodPost:
		var node config.ProxyNode
		if err := json.NewDecoder(r.Body).Decode(&node); err != nil {
			writeErr(w, 400, err)
			return
		}
		node.Name = strings.TrimSpace(node.Name)
		node.Server = strings.TrimSpace(node.Server)
		if node.Name == "" || node.Server == "" || node.Port <= 0 {
			writeErr(w, 400, fmt.Errorf("name, server and port are required"))
			return
		}
		if node.Type == "" {
			node.Type = "socks5"
		}
		node.CreatedAt = config.NowRFC3339()

		d.cfgMu.Lock()
		gcfg, err := config.LoadGlobalConfig(d.paths)
		if err != nil {
			d.cfgMu.Unlock()
			writeErr(w, 500, err)
			return
		}
		gcfg.ProxyNodes[node.Name] = node
		err = config.SaveGlobalConfig(d.paths, gcfg)
		d.cfgMu.Unlock()
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "node": node})
	default:
		writeErr(w, 405, fmt.Errorf("method not allowed"))
	}
}

func (d *Daemon) handleProxyNodeSub(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/proxy/nodes/"), "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) == 0 || parts[0] == "" {
		writeErr(w, 404, fmt.Errorf("missing node name"))
		return
	}
	nodeName := parts[0]

	// POST /api/proxy/nodes/parse — 解析单条分享链接（不保存）。仅拦截 POST，保证名为 "parse" 的节点仍可被删除。
	if len(parts) == 1 && nodeName == "parse" && r.Method == http.MethodPost {
		d.handleProxyNodeParse(w, r)
		return
	}

	// POST /api/proxy/nodes/{name}/ping — 测试代理节点 TCP 连通性与延迟
	if len(parts) == 2 && parts[1] == "ping" && r.Method == http.MethodPost {
		d.cfgMu.Lock()
		gcfg, err := config.LoadGlobalConfig(d.paths)
		d.cfgMu.Unlock()
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		node, ok := gcfg.ProxyNodes[nodeName]
		if !ok {
			writeErr(w, 404, fmt.Errorf("node %q not found", nodeName))
			return
		}
		start := time.Now()
		conn, derr := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", node.Server, node.Port), 4*time.Second)
		elapsed := time.Since(start).Milliseconds()
		if derr != nil {
			writeJSON(w, 200, map[string]any{
				"ok":         true,
				"reachable":  false,
				"latency_ms": elapsed,
				"error":      derr.Error(),
			})
			return
		}
		_ = conn.Close()
		writeJSON(w, 200, map[string]any{
			"ok":         true,
			"reachable":  true,
			"latency_ms": elapsed,
		})
		return
	}

	if len(parts) != 1 {
		writeErr(w, 404, fmt.Errorf("unknown proxy node action"))
		return
	}
	if r.Method != http.MethodDelete {
		writeErr(w, 405, fmt.Errorf("method not allowed"))
		return
	}
	d.cfgMu.Lock()
	gcfg, err := config.LoadGlobalConfig(d.paths)
	if err != nil {
		d.cfgMu.Unlock()
		writeErr(w, 500, err)
		return
	}
	delete(gcfg.ProxyNodes, nodeName)
	err = config.SaveGlobalConfig(d.paths, gcfg)
	d.cfgMu.Unlock()
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "removed": nodeName})
}

// POST /api/proxy/nodes/parse — 把单条分享链接解析为节点草稿（不保存），供桌面端"识别填充"使用。
func (d *Daemon) handleProxyNodeParse(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, fmt.Errorf("method not allowed"))
		return
	}
	var req struct {
		Link string `json:"link"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	node, err := proxy.ParseShareLink(req.Link)
	if err != nil {
		if errors.Is(err, proxy.ErrNotShareLink) {
			writeErr(w, 400, fmt.Errorf("未能识别链接格式，支持 vless:// vmess:// ss:// trojan:// hysteria2:// socks5:// http(s)://"))
			return
		}
		writeErr(w, 400, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "node": node})
}

// POST /api/proxy/subscription — 从订阅 URL 或直接粘贴的正文批量导入节点。
func (d *Daemon) handleProxySubscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, fmt.Errorf("method not allowed"))
		return
	}
	var req struct {
		URL       string `json:"url"`
		Content   string `json:"content"`
		UserAgent string `json:"user_agent"`
		Tag       string `json:"tag"`
		Prune     bool   `json:"prune"`
		Profiles  bool   `json:"profiles"`
		Role      string `json:"role"`
		Region    string `json:"region"`
		Note      string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	if (req.URL == "") == (strings.TrimSpace(req.Content) == "") {
		writeErr(w, 400, fmt.Errorf("provide either url or content"))
		return
	}
	var (
		body []byte
		err  error
	)
	if req.URL != "" {
		body, err = proxy.FetchSubscription(req.URL, 30*time.Second, req.UserAgent)
		if err != nil {
			writeErr(w, 502, err)
			return
		}
	} else {
		body = []byte(req.Content)
	}
	parsed, err := proxy.ParseSubscription(body)
	if err != nil {
		if parsed == nil {
			writeErr(w, 400, err)
			return
		}
		writeErr(w, 400, fmt.Errorf("%v (skipped %d unsupported entries, %d info entries)", err, len(parsed.Skipped), parsed.InfoEntries))
		return
	}

	vmCfgs, vmErr := qemu.ListVMConfigs(d.paths)
	if vmErr != nil && req.Prune {
		writeErr(w, 500, fmt.Errorf("cannot check node references before prune: %w", vmErr))
		return
	}

	d.cfgMu.Lock()
	gcfg, err := config.LoadGlobalConfig(d.paths)
	if err != nil {
		d.cfgMu.Unlock()
		writeErr(w, 500, err)
		return
	}
	summary, err := proxy.ApplyImportedNodes(gcfg, vmCfgs, parsed, proxy.ImportOptions{
		Role:     req.Role,
		Tag:      req.Tag,
		Region:   req.Region,
		Note:     req.Note,
		Prune:    req.Prune,
		Profiles: req.Profiles,
	})
	if err != nil {
		d.cfgMu.Unlock()
		writeErr(w, 400, err)
		return
	}
	err = config.SaveGlobalConfig(d.paths, gcfg)
	d.cfgMu.Unlock()
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "summary": summary})
}

func (d *Daemon) handleProxyProfiles(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		d.cfgMu.Lock()
		gcfg, err := config.LoadGlobalConfig(d.paths)
		d.cfgMu.Unlock()
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "profiles": gcfg.ProxyProfiles})
	case http.MethodPost:
		var prof config.ProxyProfile
		if err := json.NewDecoder(r.Body).Decode(&prof); err != nil {
			writeErr(w, 400, err)
			return
		}
		prof.Name = strings.TrimSpace(prof.Name)
		if err := config.ValidateProxyProfileName(prof.Name); err != nil {
			writeErr(w, 400, err)
			return
		}
		if prof.ExitNode == "" {
			writeErr(w, 400, fmt.Errorf("代理名称与出口节点不能为空"))
			return
		}
		if prof.Mode == "" {
			if prof.RelayNode != "" {
				prof.Mode = "relay"
			} else {
				prof.Mode = "direct"
			}
		}
		if prof.Mode != "direct" && prof.Mode != "relay" {
			writeErr(w, 400, fmt.Errorf("invalid proxy profile mode %q: must be 'direct' or 'relay'", prof.Mode))
			return
		}

		d.cfgMu.Lock()
		gcfg, err := config.LoadGlobalConfig(d.paths)
		if err != nil {
			d.cfgMu.Unlock()
			writeErr(w, 500, err)
			return
		}
		if _, ok := gcfg.ProxyNodes[prof.ExitNode]; !ok {
			d.cfgMu.Unlock()
			writeErr(w, 400, fmt.Errorf("出口节点 %q 不存在于节点库", prof.ExitNode))
			return
		}
		if prof.Mode == "relay" {
			if _, ok := gcfg.ProxyNodes[prof.RelayNode]; !ok {
				d.cfgMu.Unlock()
				writeErr(w, 400, fmt.Errorf("中转节点 %q 不存在于节点库", prof.RelayNode))
				return
			}
		} else {
			prof.RelayNode = ""
		}
		if old, exists := gcfg.ProxyProfiles[prof.Name]; exists {
			chainChanged := old.Mode != prof.Mode || old.RelayNode != prof.RelayNode || old.ExitNode != prof.ExitNode
			if chainChanged {
				prof.LastTest = nil
			} else if prof.LastTest == nil {
				prof.LastTest = old.LastTest
			}
			if prof.CreatedAt == "" {
				prof.CreatedAt = old.CreatedAt
			}
		} else {
			prof.LastTest = nil
		}
		if prof.CreatedAt == "" {
			prof.CreatedAt = config.NowRFC3339()
		}
		gcfg.ProxyProfiles[prof.Name] = prof
		err = config.SaveGlobalConfig(d.paths, gcfg)
		d.cfgMu.Unlock()
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "profile": prof})
	default:
		writeErr(w, 405, fmt.Errorf("method not allowed"))
	}
}

func (d *Daemon) handleProxyProfileSub(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/proxy/profiles/"), "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) == 0 || parts[0] == "" {
		writeErr(w, 404, fmt.Errorf("missing profile name"))
		return
	}
	profName := parts[0]

	// POST /api/proxy/profiles/{name}/test — 真实走 sing-box 跑通整条代理链路测速与查出口 IP
	if len(parts) == 2 && parts[1] == "test" && r.Method == http.MethodPost {
		d.cfgMu.Lock()
		snapCfg, err := config.LoadGlobalConfig(d.paths)
		d.cfgMu.Unlock()
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		prof, ok := snapCfg.ProxyProfiles[profName]
		if !ok {
			writeErr(w, 404, fmt.Errorf("代理线路 %q 不存在", profName))
			return
		}
		// Run end-to-end sing-box probe WITHOUT holding cfgMu, then reload latest config before persisting.
		res := proxy.TestProfile(d.paths, prof, snapCfg)

		d.cfgMu.Lock()
		latestCfg, lerr := config.LoadGlobalConfig(d.paths)
		if lerr != nil {
			d.cfgMu.Unlock()
			writeErr(w, 500, lerr)
			return
		}
		latestProf, stillExists := latestCfg.ProxyProfiles[profName]
		if stillExists {
			// Only attach LastTest if the profile's chain wasn't mutated while the probe ran.
			if latestProf.Mode == prof.Mode && latestProf.RelayNode == prof.RelayNode && latestProf.ExitNode == prof.ExitNode {
				latestProf.LastTest = &res
				latestCfg.ProxyProfiles[profName] = latestProf
				if serr := config.SaveGlobalConfig(d.paths, latestCfg); serr != nil {
					d.cfgMu.Unlock()
					writeErr(w, 500, serr)
					return
				}
			}
			prof = latestProf
		}
		d.cfgMu.Unlock()

		writeJSON(w, 200, map[string]any{"ok": true, "profile": prof, "result": res})
		return
	}

	if len(parts) != 1 {
		writeErr(w, 404, fmt.Errorf("unknown proxy profile action"))
		return
	}
	if r.Method != http.MethodDelete {
		writeErr(w, 405, fmt.Errorf("method not allowed"))
		return
	}
	d.cfgMu.Lock()
	gcfg, err := config.LoadGlobalConfig(d.paths)
	if err != nil {
		d.cfgMu.Unlock()
		writeErr(w, 500, err)
		return
	}
	delete(gcfg.ProxyProfiles, profName)
	err = config.SaveGlobalConfig(d.paths, gcfg)
	d.cfgMu.Unlock()
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "removed": profName})
}

func (d *Daemon) handleVMConfigUpdate(w http.ResponseWriter, r *http.Request, name string) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		writeErr(w, 405, fmt.Errorf("method not allowed"))
		return
	}
	vm, err := config.LoadVMConfig(d.paths, name)
	if err != nil {
		writeErr(w, 404, err)
		return
	}
	var req struct {
		CPUs      *int                  `json:"cpus"`
		MemoryMB  *int                  `json:"memory_mb"`
		Timezone  *string               `json:"timezone"`
		Locale    *string               `json:"locale"`
		RegionTag *string               `json:"region_tag"`
		Display   *config.DisplayConfig `json:"display"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}

	isRunning := qemu.IsRunning(d.paths, name)
	d.mu.Lock()
	isStarting := d.startingVMs[name]
	d.mu.Unlock()
	isLocked := isRunning || isStarting
	if req.CPUs != nil {
		if *req.CPUs < 1 || *req.CPUs > 16 {
			writeErr(w, 400, fmt.Errorf("invalid cpus %d: must be 1..16", *req.CPUs))
			return
		}
		if isLocked && *req.CPUs != vm.CPUs {
			writeErr(w, 409, fmt.Errorf("虚拟机运行或启动中，已锁定 CPU 核数，请先关机后再修改"))
			return
		}
		vm.CPUs = *req.CPUs
	}
	if req.MemoryMB != nil {
		if *req.MemoryMB < 1024 || *req.MemoryMB > 32768 {
			writeErr(w, 400, fmt.Errorf("invalid memory_mb %d: must be 1024..32768", *req.MemoryMB))
			return
		}
		if isLocked && *req.MemoryMB != vm.MemoryMB {
			writeErr(w, 409, fmt.Errorf("虚拟机运行或启动中，已锁定内存大小，请先关机后再修改"))
			return
		}
		vm.MemoryMB = *req.MemoryMB
	}
	if req.Timezone != nil && strings.TrimSpace(*req.Timezone) != "" {
		tz := strings.TrimSpace(*req.Timezone)
		if !config.IsSafeTimezone(tz) {
			writeErr(w, 400, fmt.Errorf("invalid timezone %q", tz))
			return
		}
		if isLocked && tz != vm.Timezone {
			writeErr(w, 409, fmt.Errorf("虚拟机运行或启动中，已锁定系统时区，请先关机后再修改"))
			return
		}
		vm.Timezone = tz
	}
	if req.Locale != nil && strings.TrimSpace(*req.Locale) != "" {
		loc := strings.TrimSpace(*req.Locale)
		if !config.IsSafeLocale(loc) {
			writeErr(w, 400, fmt.Errorf("invalid locale %q", loc))
			return
		}
		if isLocked && loc != vm.Locale {
			writeErr(w, 409, fmt.Errorf("虚拟机运行或启动中，已锁定系统语言，请先关机后再修改"))
			return
		}
		vm.Locale = loc
	}
	if req.RegionTag != nil {
		tag := strings.TrimSpace(*req.RegionTag)
		if !config.IsSafeRegionTag(tag) {
			writeErr(w, 400, fmt.Errorf("invalid region_tag %q", tag))
			return
		}
		if isLocked && tag != vm.RegionTag {
			writeErr(w, 409, fmt.Errorf("虚拟机运行或启动中，已锁定地区标签，请先关机后再修改"))
			return
		}
		vm.RegionTag = tag
	}
	resChanged := false
	if req.Display != nil {
		prevDisp := vm.Display
		nextDisp := prevDisp
		if req.Display.ResolutionMode != "" {
			if req.Display.ResolutionMode != "auto" && req.Display.ResolutionMode != "fixed" {
				writeErr(w, 400, fmt.Errorf("invalid resolution_mode %q", req.Display.ResolutionMode))
				return
			}
			nextDisp.ResolutionMode = req.Display.ResolutionMode
		}
		if req.Display.Width != 0 {
			nextDisp.Width = req.Display.Width
		}
		if req.Display.Height != 0 {
			nextDisp.Height = req.Display.Height
		}
		if req.Display.Quality != "" {
			if req.Display.Quality != "fast" && req.Display.Quality != "balanced" && req.Display.Quality != "sharp" {
				writeErr(w, 400, fmt.Errorf("invalid quality %q", req.Display.Quality))
				return
			}
			nextDisp.Quality = req.Display.Quality
		}
		if req.Display.ScaleMode != "" {
			if req.Display.ScaleMode != "fit" && req.Display.ScaleMode != "native" {
				writeErr(w, 400, fmt.Errorf("invalid scale_mode %q", req.Display.ScaleMode))
				return
			}
			nextDisp.ScaleMode = req.Display.ScaleMode
		}
		if req.Display.PerformanceMode {
			nextDisp.PerformanceMode = true
		}
		if nextDisp.ResolutionMode == "fixed" && (nextDisp.Width < 640 || nextDisp.Width > 7680 || nextDisp.Height < 480 || nextDisp.Height > 4320) {
			writeErr(w, 400, fmt.Errorf("invalid fixed resolution %dx%d", nextDisp.Width, nextDisp.Height))
			return
		}
		vm.Display = nextDisp
		if nextDisp.ResolutionMode == "fixed" &&
			(prevDisp.ResolutionMode != nextDisp.ResolutionMode || prevDisp.Width != nextDisp.Width || prevDisp.Height != nextDisp.Height) {
			resChanged = true
		}
	}

	if err := config.SaveVMConfig(d.paths, vm); err != nil {
		writeErr(w, 500, err)
		return
	}

	appliedLive := []string{}
	liveWarnings := []string{}
	if isRunning {
		if resChanged {
			if err := applyLiveResolution(d.paths, name, vm.Display.Width, vm.Display.Height); err == nil {
				appliedLive = append(appliedLive, fmt.Sprintf("resolution:%dx%d", vm.Display.Width, vm.Display.Height))
			} else {
				liveWarnings = append(liveWarnings, err.Error())
			}
		}
	}

	writeJSON(w, 200, map[string]any{
		"ok":            true,
		"vm":            vm,
		"applied_live":  appliedLive,
		"live_warnings": liveWarnings,
	})
}

func applyLiveResolution(p config.Paths, name string, w, h int) error {
	// 先尝试匹配已有 xrandr 模式，不存在则用 cvt 生成并添加到 VNC-0 实时切换
	cmd := fmt.Sprintf(`set -e
export DISPLAY=:1
MODE="%dx%d"
if xrandr | grep -q " ${MODE} "; then
  xrandr --output VNC-0 --mode "$MODE"
else
  command -v cvt >/dev/null 2>&1 || { echo "cvt not installed (install xcvt)" >&2; exit 1; }
  MODELINE=$(cvt %d %d 60 | awk '/Modeline/{$1=""; sub(/^ /,""); gsub(/"/,""); print}')
  MNAME=$(printf '%%s\n' "$MODELINE" | awk '{print $1}')
  xrandr --newmode $MODELINE 2>/dev/null || true
  xrandr --addmode VNC-0 "$MNAME" 2>/dev/null || true
  xrandr --output VNC-0 --mode "$MNAME"
fi`, w, h, w, h)
	_, stderr, code, err := qemu.ExecSSH(p, name, cmd, 12*time.Second)
	if err != nil || code != 0 {
		return fmt.Errorf("xrandr failed (code=%d): %v %s", code, err, strings.TrimSpace(stderr))
	}
	return nil
}

func (d *Daemon) handleOptimizeDesktop(w http.ResponseWriter, r *http.Request, name string) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, fmt.Errorf("method not allowed"))
		return
	}
	vm, err := config.LoadVMConfig(d.paths, name)
	if err != nil {
		writeErr(w, 404, err)
		return
	}
	if !qemu.IsRunning(d.paths, name) {
		writeErr(w, 400, fmt.Errorf("vm %q is not running", name))
		return
	}
	script := `set -e
export DISPLAY=:1
# 1) 关闭 XFCE 窗口透明/阴影合成特效（软渲染下拖动窗口提速明显）
xfconf-query -c xfwm4 -p /general/use_compositing -s false 2>/dev/null || true
xfconf-query -c xfwm4 -p /general/show_frame_shadow -s false 2>/dev/null || true
xfconf-query -c xfwm4 -p /general/show_popup_shadow -s false 2>/dev/null || true
xfconf-query -c xfwm4 -p /general/box_move -s true 2>/dev/null || true

# 2) 为 Firefox 写入面向 VNC 的流畅配置（关平滑滚动与动画、减少无谓全屏重绘）
sudo mkdir -p /etc/firefox
sudo tee /etc/firefox/syspref.js >/dev/null <<'EOF'
pref("general.smoothScroll", false);
pref("toolkit.cosmeticAnimations.enabled", false);
pref("ui.prefersReducedMotion", 1);
pref("gfx.webrender.software", true);
pref("layers.acceleration.disabled", true);
pref("browser.tabs.animate", false);
pref("browser.download.animateNotifications", false);
pref("network.http.http3.enable", false);
pref("network.dns.disableIPv6", true);
EOF

for prof in /home/*/.mozilla/firefox/*.default* /home/*/.mozilla/firefox/*; do
  if [ -d "$prof" ] && [ -f "$prof/prefs.js" ]; then
    cat <<'EOF' > "$prof/user.js"
user_pref("general.smoothScroll", false);
user_pref("toolkit.cosmeticAnimations.enabled", false);
user_pref("ui.prefersReducedMotion", 1);
user_pref("gfx.webrender.software", true);
user_pref("layers.acceleration.disabled", true);
user_pref("browser.tabs.animate", false);
user_pref("network.http.http3.enable", false);
user_pref("network.dns.disableIPv6", true);
EOF
  fi
done
echo "DESKTOP_OPTIMIZED_OK"
`
	out, stderr, code, err := qemu.ExecSSH(d.paths, name, script, 20*time.Second)
	if err != nil || code != 0 {
		writeErr(w, 500, fmt.Errorf("optimize failed (code=%d): %v %s", code, err, stderr))
		return
	}
	_ = desktop.ApplyGuestRuntimeTuning(d.paths, vm)
	vm.Display.PerformanceMode = true
	_ = config.SaveVMConfig(d.paths, vm)
	writeJSON(w, 200, map[string]any{"ok": true, "output": strings.TrimSpace(out), "vm": vm})
}

func (d *Daemon) handleVMProxy(w http.ResponseWriter, r *http.Request, name string, rest []string) {
	vm, err := config.LoadVMConfig(d.paths, name)
	if err != nil {
		writeErr(w, 404, err)
		return
	}
	if len(rest) == 1 && rest[0] == "test" && r.Method == http.MethodPost {
		out, stderr, code, err := qemu.ExecSSH(d.paths, name, "curl -fsS --max-time 10 https://ipinfo.io/json || curl -fsS --max-time 10 http://ip-api.com/json", 20*time.Second)
		writeJSON(w, 200, map[string]any{
			"ok":        err == nil && code == 0,
			"exit_code": code,
			"result":    strings.TrimSpace(out),
			"stderr":    strings.TrimSpace(stderr),
			"error":     errStr(err),
		})
		return
	}
	switch r.Method {
	case http.MethodGet:
		var stats map[string]any
		if d.gwCtrl != nil {
			stats = d.gwCtrl.Stats(name)
		}
		writeJSON(w, 200, map[string]any{"ok": true, "proxy": vm.Proxy, "gateway": stats})
	case http.MethodPut, http.MethodPost:
		// 严格锁定：运行或启动中禁止修改代理/出口 IP 与 Kill Switch，仅允许关机前修改
		d.mu.Lock()
		isStarting := d.startingVMs[name]
		d.mu.Unlock()
		if qemu.IsRunning(d.paths, name) || isStarting {
			writeErr(w, 409, fmt.Errorf("虚拟机运行或启动中，已锁定代理/IP 配置，请先关机后再修改"))
			return
		}
		var req config.VMProxyConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, err)
			return
		}
		d.cfgMu.Lock()
		gcfg, err := config.LoadGlobalConfig(d.paths)
		d.cfgMu.Unlock()
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		if req.ProfileName != "" {
			prof, ok := gcfg.ProxyProfiles[req.ProfileName]
			if !ok {
				writeErr(w, 400, fmt.Errorf("代理线路 %q 不存在", req.ProfileName))
				return
			}
			req.Mode = prof.Mode
			req.RelayNode = prof.RelayNode
			req.ExitNode = prof.ExitNode
		}
		if req.Mode == "direct" || req.Mode == "relay" {
			if _, ok := gcfg.ProxyNodes[req.ExitNode]; !ok {
				writeErr(w, 400, fmt.Errorf("exit node %q not found", req.ExitNode))
				return
			}
		}
		if req.Mode == "relay" {
			if _, ok := gcfg.ProxyNodes[req.RelayNode]; !ok {
				writeErr(w, 400, fmt.Errorf("relay node %q not found", req.RelayNode))
				return
			}
		}
		vm.Proxy = req
		if err := config.SaveVMConfig(d.paths, vm); err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "proxy": vm.Proxy, "closed_old_connections": 0})
	default:
		writeErr(w, 405, fmt.Errorf("method not allowed"))
	}
}

func (d *Daemon) handleJob(w http.ResponseWriter, r *http.Request) {
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/jobs/"), "/")
	d.mu.Lock()
	job, ok := d.jobs[id]
	d.mu.Unlock()
	if !ok {
		writeErr(w, 404, fmt.Errorf("job %q not found", id))
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "job": job})
}

func (d *Daemon) handleVNCWS(w http.ResponseWriter, r *http.Request) {
	// /ws/vms/{name}/vnc?target=auto|desktop|console
	trimmed := strings.TrimPrefix(r.URL.Path, "/ws/vms/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) < 2 || parts[1] != "vnc" {
		http.Error(w, "invalid vnc ws path", 404)
		return
	}
	name := parts[0]
	rt, err := config.LoadVMRuntime(d.paths, name)
	if err != nil {
		http.Error(w, "vm not running", 404)
		return
	}
	target := r.URL.Query().Get("target")
	switch target {
	case "console":
		vncproxy.BridgeWebSocket(w, r, 0, rt.VNCPort)
	case "desktop":
		vncproxy.BridgeWebSocket(w, r, rt.DesktopVNC, 0)
	default:
		// auto: 优先连 Guest 内 XFCE 桌面 TigerVNC，未就绪则回退 QEMU VGA 控制台
		vncproxy.BridgeWebSocket(w, r, rt.DesktopVNC, rt.VNCPort)
	}
}

// probeRFBPort 按 RFC 6143 完成最小化安全握手探测（SecurityType=None），
// 避免半开连接中断触发 TigerVNC 的 "Too many security failures" IP 黑名单。
func probeRFBPort(port int) bool {
	if port <= 0 {
		return false
	}
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 600*time.Millisecond)
	if err != nil {
		return false
	}
	defer c.Close()
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	_ = c.SetDeadline(time.Now().Add(1500 * time.Millisecond))

	var banner [12]byte
	if _, err := io.ReadFull(c, banner[:]); err != nil {
		return false
	}
	ver := string(banner[:])
	if !strings.HasPrefix(ver, "RFB ") {
		return false
	}

	if strings.HasPrefix(ver, "RFB 003.008") {
		if _, err := c.Write([]byte("RFB 003.008\n")); err != nil {
			return false
		}
		var nTypes [1]byte
		if _, err := io.ReadFull(c, nTypes[:]); err != nil || nTypes[0] == 0 {
			return false
		}
		types := make([]byte, int(nTypes[0]))
		if _, err := io.ReadFull(c, types); err != nil {
			return false
		}
		hasNone := false
		for _, t := range types {
			if t == 1 {
				hasNone = true
				break
			}
		}
		if !hasNone {
			return true
		}
		if _, err := c.Write([]byte{1}); err != nil {
			return false
		}
		var res [4]byte
		if _, err := io.ReadFull(c, res[:]); err != nil {
			return false
		}
		return binary.BigEndian.Uint32(res[:]) == 0
	}

	// RFB 3.3（注意 TigerVNC 拉黑客户端时会发 RFB 003.003\n + secType=0 + "Too many security failures"）
	if _, err := c.Write([]byte("RFB 003.003\n")); err != nil {
		return false
	}
	var secType [4]byte
	if _, err := io.ReadFull(c, secType[:]); err != nil {
		return false
	}
	st := binary.BigEndian.Uint32(secType[:])
	return st == 1 || st == 2
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
