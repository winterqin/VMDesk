package api

import (
	"encoding/json"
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
	HotSwitch(vm *config.VMConfig, gcfg *config.GlobalConfig) (int, error)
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
	shares map[string]*share.Server
	jobs   map[string]*JobStatus
}

func NewDaemon(p config.Paths, addr string, gw GatewayController) *Daemon {
	if addr == "" {
		addr = "127.0.0.1:17890"
	}
	return &Daemon{
		paths:  p,
		addr:   addr,
		clip:   clipboard.NewBroker(),
		gwCtrl: gw,
		shares: map[string]*share.Server{},
		jobs:   map[string]*JobStatus{},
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
	}
}

func (d *Daemon) stopHostServicesForVM(name string) {
	d.mu.Lock()
	if s, ok := d.shares[name]; ok {
		_ = s.Close()
		delete(d.shares, name)
	}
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
		vm, err := config.LoadVMConfig(d.paths, name)
		if err != nil {
			writeErr(w, 404, err)
			return
		}
		gwPort := 0
		if d.gwCtrl != nil {
			gcfg, err := config.LoadGlobalConfig(d.paths)
			if err == nil {
				p, _, gerr := d.gwCtrl.EnsureGateway(vm, gcfg)
				if gerr != nil {
					writeErr(w, 500, gerr)
					return
				}
				gwPort = p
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
			writeErr(w, 500, err)
			return
		}
		go func() {
			// 等待 SSH 就绪后自动推送宿主机共享目录与剪贴板配置
			if err := qemu.WaitSSHReady(d.paths, name, 3*time.Minute); err == nil {
				d.ensureHostServicesForVM(vm)
			}
		}()
		writeJSON(w, 200, map[string]any{"ok": true, "runtime": rt})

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
		if err != nil {
			writeJSON(w, 200, map[string]any{"ok": true, "desktop_ready": false})
			return
		}
		ready := probeRFBPort(rt.DesktopVNC)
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
	gcfg, err := config.LoadGlobalConfig(d.paths)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, 200, map[string]any{"ok": true, "nodes": gcfg.ProxyNodes})
	case http.MethodPost:
		var node config.ProxyNode
		if err := json.NewDecoder(r.Body).Decode(&node); err != nil {
			writeErr(w, 400, err)
			return
		}
		if node.Name == "" || node.Server == "" || node.Port <= 0 {
			writeErr(w, 400, fmt.Errorf("name, server and port are required"))
			return
		}
		if node.Type == "" {
			node.Type = "socks5"
		}
		node.CreatedAt = config.NowRFC3339()
		gcfg.ProxyNodes[node.Name] = node
		if err := config.SaveGlobalConfig(d.paths, gcfg); err != nil {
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

	gcfg, err := config.LoadGlobalConfig(d.paths)
	if err != nil {
		writeErr(w, 500, err)
		return
	}

	// POST /api/proxy/nodes/{name}/ping — 测试代理节点 TCP 连通性与延迟
	if len(parts) == 2 && parts[1] == "ping" && r.Method == http.MethodPost {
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

	if r.Method != http.MethodDelete {
		writeErr(w, 405, fmt.Errorf("method not allowed"))
		return
	}
	delete(gcfg.ProxyNodes, nodeName)
	_ = config.SaveGlobalConfig(d.paths, gcfg)
	writeJSON(w, 200, map[string]any{"ok": true, "removed": nodeName})
}

func (d *Daemon) handleProxyProfiles(w http.ResponseWriter, r *http.Request) {
	gcfg, err := config.LoadGlobalConfig(d.paths)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, 200, map[string]any{"ok": true, "profiles": gcfg.ProxyProfiles})
	case http.MethodPost:
		var prof config.ProxyProfile
		if err := json.NewDecoder(r.Body).Decode(&prof); err != nil {
			writeErr(w, 400, err)
			return
		}
		prof.Name = strings.TrimSpace(prof.Name)
		if prof.Name == "" || prof.ExitNode == "" {
			writeErr(w, 400, fmt.Errorf("代理名称与出口节点不能为空"))
			return
		}
		if strings.ContainsAny(prof.Name, `/\`) || strings.Contains(prof.Name, "..") {
			writeErr(w, 400, fmt.Errorf("代理名称不能包含路径分隔符或 '..'"))
			return
		}
		if prof.Mode == "" {
			if prof.RelayNode != "" {
				prof.Mode = "relay"
			} else {
				prof.Mode = "direct"
			}
		}
		if _, ok := gcfg.ProxyNodes[prof.ExitNode]; !ok {
			writeErr(w, 400, fmt.Errorf("出口节点 %q 不存在于节点库", prof.ExitNode))
			return
		}
		if prof.Mode == "relay" {
			if _, ok := gcfg.ProxyNodes[prof.RelayNode]; !ok {
				writeErr(w, 400, fmt.Errorf("中转节点 %q 不存在于节点库", prof.RelayNode))
				return
			}
		} else {
			prof.RelayNode = ""
		}
		if old, exists := gcfg.ProxyProfiles[prof.Name]; exists && prof.LastTest == nil {
			prof.LastTest = old.LastTest
		}
		if prof.CreatedAt == "" {
			prof.CreatedAt = config.NowRFC3339()
		}
		gcfg.ProxyProfiles[prof.Name] = prof
		if err := config.SaveGlobalConfig(d.paths, gcfg); err != nil {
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
	gcfg, err := config.LoadGlobalConfig(d.paths)
	if err != nil {
		writeErr(w, 500, err)
		return
	}

	// POST /api/proxy/profiles/{name}/test — 真实走 sing-box 跑通整条代理链路测速与查出口 IP
	if len(parts) == 2 && parts[1] == "test" && r.Method == http.MethodPost {
		prof, ok := gcfg.ProxyProfiles[profName]
		if !ok {
			writeErr(w, 404, fmt.Errorf("代理线路 %q 不存在", profName))
			return
		}
		res := proxy.TestProfile(d.paths, prof, gcfg)
		prof.LastTest = &res
		gcfg.ProxyProfiles[profName] = prof
		_ = config.SaveGlobalConfig(d.paths, gcfg)
		writeJSON(w, 200, map[string]any{"ok": true, "profile": prof, "result": res})
		return
	}

	if r.Method != http.MethodDelete {
		writeErr(w, 405, fmt.Errorf("method not allowed"))
		return
	}
	delete(gcfg.ProxyProfiles, profName)
	_ = config.SaveGlobalConfig(d.paths, gcfg)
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

	tzChanged := false
	if req.CPUs != nil && *req.CPUs >= 1 && *req.CPUs <= 16 {
		vm.CPUs = *req.CPUs
	}
	if req.MemoryMB != nil && *req.MemoryMB >= 1024 && *req.MemoryMB <= 32768 {
		vm.MemoryMB = *req.MemoryMB
	}
	if req.Timezone != nil && strings.TrimSpace(*req.Timezone) != "" {
		tz := strings.TrimSpace(*req.Timezone)
		if !isSafeTimezone(tz) {
			writeErr(w, 400, fmt.Errorf("invalid timezone %q", tz))
			return
		}
		if tz != vm.Timezone {
			vm.Timezone = tz
			tzChanged = true
		}
	}
	if req.Locale != nil && strings.TrimSpace(*req.Locale) != "" {
		vm.Locale = strings.TrimSpace(*req.Locale)
	}
	if req.RegionTag != nil {
		vm.RegionTag = strings.TrimSpace(*req.RegionTag)
	}
	resChanged := false
	if req.Display != nil {
		if req.Display.ResolutionMode == "fixed" && (req.Display.Width < 640 || req.Display.Width > 7680 || req.Display.Height < 480 || req.Display.Height > 4320) {
			writeErr(w, 400, fmt.Errorf("invalid fixed resolution %dx%d", req.Display.Width, req.Display.Height))
			return
		}
		vm.Display = *req.Display
		if vm.Display.ResolutionMode == "fixed" && vm.Display.Width >= 640 && vm.Display.Height >= 480 {
			resChanged = true
		}
	}

	if err := config.SaveVMConfig(d.paths, vm); err != nil {
		writeErr(w, 500, err)
		return
	}

	appliedLive := []string{}
	if qemu.IsRunning(d.paths, name) {
		if tzChanged {
			_, _, code, err := qemu.ExecSSH(d.paths, name, fmt.Sprintf("sudo timedatectl set-timezone %q", vm.Timezone), 12*time.Second)
			if err == nil && code == 0 {
				appliedLive = append(appliedLive, "timezone")
			}
		}
		if resChanged {
			if err := applyLiveResolution(d.paths, name, vm.Display.Width, vm.Display.Height); err == nil {
				appliedLive = append(appliedLive, fmt.Sprintf("resolution:%dx%d", vm.Display.Width, vm.Display.Height))
			}
		}
	}

	writeJSON(w, 200, map[string]any{
		"ok":           true,
		"vm":           vm,
		"applied_live": appliedLive,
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
  MODELINE=$(cvt %d %d 60 | awk '/Modeline/{$1=""; sub(/^ /,""); print}')
  MNAME=$(echo "$MODELINE" | awk '{print $1}')
  xrandr --newmode $MODELINE 2>/dev/null || true
  xrandr --addmode VNC-0 "$MNAME" 2>/dev/null || true
  xrandr --output VNC-0 --mode "$MNAME"
fi`, w, h, w, h)
	_, stderr, code, err := qemu.ExecSSH(p, name, cmd, 12*time.Second)
	if err != nil || code != 0 {
		return fmt.Errorf("xrandr failed (code=%d): %v %s", code, err, stderr)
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
		var req config.VMProxyConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, err)
			return
		}
		gcfg, err := config.LoadGlobalConfig(d.paths)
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
		closedConns := 0
		if d.gwCtrl != nil && qemu.IsRunning(d.paths, name) {
			if n, herr := d.gwCtrl.HotSwitch(vm, gcfg); herr == nil {
				closedConns = n
			}
		}
		writeJSON(w, 200, map[string]any{"ok": true, "proxy": vm.Proxy, "closed_old_connections": closedConns})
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

func probeRFBPort(port int) bool {
	if port <= 0 {
		return false
	}
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 600*time.Millisecond)
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(800 * time.Millisecond))
	buf := make([]byte, 4)
	n, err := io.ReadFull(c, buf)
	return err == nil && n >= 3 && string(buf[:3]) == "RFB"
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func isSafeTimezone(tz string) bool {
	if tz == "" || len(tz) > 64 || strings.Contains(tz, "..") {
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
