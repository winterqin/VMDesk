package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"vmdesk/internal/api"
	"vmdesk/internal/config"
	"vmdesk/internal/desktop"
	"vmdesk/internal/doctor"
	"vmdesk/internal/image"
	"vmdesk/internal/netgw"
	"vmdesk/internal/proxy"
	"vmdesk/internal/qemu"
)

type cliContext struct {
	paths    config.Paths
	jsonMode bool
}

func main() {
	home := config.DefaultHome()
	jsonMode := false

	// 预先抽取全局标志（允许 --json / --home 放在命令任意位置，方便 AI 调用）
	args := make([]string, 0, len(os.Args)-1)
	raw := os.Args[1:]
	for i := 0; i < len(raw); i++ {
		a := raw[i]
		if a == "--" {
			args = append(args, raw[i:]...)
			break
		}
		if a == "--json" {
			jsonMode = true
			continue
		}
		if a == "--home" && i+1 < len(raw) {
			home = raw[i+1]
			i++
			continue
		}
		if strings.HasPrefix(a, "--home=") {
			home = strings.TrimPrefix(a, "--home=")
			continue
		}
		args = append(args, a)
	}

	ctx := cliContext{
		paths:    config.NewPaths(home),
		jsonMode: jsonMode,
	}

	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printHelp()
		return
	}

	var err error
	switch args[0] {
	case "doctor":
		err = ctx.cmdDoctor()
	case "image":
		err = ctx.cmdImage(args[1:])
	case "vm":
		err = ctx.cmdVM(args[1:])
	case "mount":
		err = ctx.cmdMount(args[1:])
	case "clipboard":
		err = ctx.cmdClipboard(args[1:])
	case "proxy":
		err = ctx.cmdProxy(args[1:])
	case "daemon":
		err = ctx.cmdDaemon(args[1:])
	default:
		err = fmt.Errorf("unknown command %q (run `vmdesk help`)", args[0])
	}

	if err != nil {
		if ctx.jsonMode {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
				"ok":    false,
				"error": err.Error(),
			})
		} else {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
		os.Exit(1)
	}
}

func (c cliContext) printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func printHelp() {
	fmt.Print(`VMDesk — Windows 轻量隔离虚拟机工作区 CLI (支持全局 --json 与 --home)

用法:
  vmdesk doctor [--json]
  vmdesk image list|pull <ubuntu-24.04|ubuntu-22.04> [--force]
  vmdesk vm create <name> [--image ubuntu-24.04] [--cpus 4] [--memory 4096] [--disk 30] [--tz UTC] [--locale en_US.UTF-8] [--region US] [--user alex] [--password <pwd>] [--hostname desktop-xxx] [--mask-hw=true] [--block-ipv6=true]
  vmdesk vm list
  vmdesk vm start <name> [--accel auto|whpx|tcg] [--wait-ssh] [--timeout 180]
  vmdesk vm stop <name> [--force]
  vmdesk vm status <name>
  vmdesk vm exec <name> -- <command...>
  vmdesk vm logs <name> [--type serial|qemu] [--tail 80]
  vmdesk vm provision-desktop <name>
  vmdesk vm clone <src> <dst> [--tz America/Los_Angeles] [--region US]
  vmdesk vm commit-template <name> --as <template-name>
  vmdesk vm delete <name> [--force]
  vmdesk mount list|add|remove <name> ...
  vmdesk clipboard set <name> --mode off|host-to-guest|bidirectional
  vmdesk proxy node add|list|remove ...
  vmdesk proxy import (--url <https://...> | --file <path|->) [--tag <tag>] [--prune] [--profiles] [--role exit|relay|any] [--region US] [--note ...] [--dry-run]
  vmdesk proxy profile add|list|remove|test <name> ...
  vmdesk proxy set <name> [--profile <profile>] [--mode system|direct|relay] [--exit <node>] [--relay <node>] [--kill-switch=true]
  vmdesk proxy status <name>
  vmdesk daemon [--addr 127.0.0.1:17890]
`)
}

func (c cliContext) cmdDoctor() error {
	rep := doctor.Run(c.paths)
	if c.jsonMode {
		return c.printJSON(map[string]any{"ok": true, "doctor": rep})
	}
	fmt.Printf("VMDesk Home       : %s\n", rep.HomeDir)
	fmt.Printf("QEMU              : %v (%s)\n", rep.QemuInstalled, rep.QemuVersion)
	fmt.Printf("qemu-img          : %v\n", rep.QemuImgInstalled)
	fmt.Printf("WHPX Available    : %v (Recommended accel: %s)\n", rep.WHPXAvailable, rep.RecommendedAccel)
	fmt.Printf("sing-box          : %v\n", rep.SingBoxInstalled)
	fmt.Printf("Images            : %s\n", strings.Join(rep.Images, ", "))
	fmt.Printf("Stage1 Ready      : %v\n", rep.ReadyForStage1)
	for _, w := range rep.Warnings {
		fmt.Printf("[WARN] %s\n", w)
	}
	return nil
}

func (c cliContext) cmdImage(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: vmdesk image list|pull")
	}
	switch args[0] {
	case "list":
		list, err := image.List(c.paths)
		if err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "images": list})
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tSIZE(MB)\tMODIFIED")
		for _, img := range list {
			fmt.Fprintf(tw, "%s\t%d\t%s\n", img.Name, img.SizeMB, img.Modified)
		}
		return tw.Flush()

	case "pull":
		fs := flag.NewFlagSet("image pull", flag.ContinueOnError)
		force := fs.Bool("force", false, "re-download even if exists")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		alias := "ubuntu-24.04"
		if fs.NArg() > 0 {
			alias = fs.Arg(0)
		}
		var prog *os.File
		if !c.jsonMode {
			prog = os.Stderr
		}
		info, err := image.Pull(c.paths, alias, *force, prog)
		if err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "image": info})
		}
		fmt.Printf("Ready: %s (%d MB)\n", info.Path, info.SizeMB)
		return nil

	default:
		return fmt.Errorf("unknown image subcommand %q", args[0])
	}
}

func (c cliContext) cmdVM(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: vmdesk vm create|list|start|stop|status|exec|logs|commit-template|delete")
	}
	switch args[0] {
	case "list":
		list, err := qemu.ListVMs(c.paths)
		if err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "vms": list})
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tSTATE\tACCEL\tCPU/RAM\tTZ\tPROXY\tSSH\tVNC")
		for _, vm := range list {
			accel := vm.Config.Accel
			sshP, vncP := "-", "-"
			if vm.Runtime != nil {
				accel = vm.Runtime.AccelUsed
				sshP = fmt.Sprintf("%d", vm.Runtime.SSHPort)
				vncP = fmt.Sprintf("%d", vm.Runtime.VNCPort)
			}
			proxyStr := vm.Config.Proxy.Mode
			if vm.Config.Proxy.Mode == "direct" {
				proxyStr = "direct->" + vm.Config.Proxy.ExitNode
			} else if vm.Config.Proxy.Mode == "relay" {
				proxyStr = vm.Config.Proxy.RelayNode + "->" + vm.Config.Proxy.ExitNode
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%dc/%dM\t%s\t%s\t%s\t%s\n",
				vm.Name, vm.State, accel, vm.Config.CPUs, vm.Config.MemoryMB, vm.Config.Timezone, proxyStr, sshP, vncP)
		}
		return tw.Flush()

	case "create":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk vm create <name> [flags]")
		}
		name := args[1]
		fs := flag.NewFlagSet("vm create", flag.ContinueOnError)
		img := fs.String("image", "ubuntu-24.04", "base image alias or filename")
		cpus := fs.Int("cpus", 4, "vCPU count")
		mem := fs.Int("memory", 4096, "RAM in MB")
		disk := fs.Int("disk", 30, "disk size in GB")
		tz := fs.String("tz", "UTC", "timezone, e.g. Asia/Jakarta")
		locale := fs.String("locale", "en_US.UTF-8", "system locale")
		region := fs.String("region", "", "region tag, e.g. ID / US")
		user := fs.String("user", "alex", "linux login username (default: alex)")
		pass := fs.String("password", "", "linux login password (default: <user>1234)")
		hostname := fs.String("hostname", "", "guest OS hostname (default: random desktop-xxxxxx)")
		accel := fs.String("accel", "auto", "auto|whpx|tcg")
		maskHW := fs.Bool("mask-hw", true, "enable realistic hardware camouflage")
		blockIPv6 := fs.Bool("block-ipv6", true, "disable IPv6 inside VM")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		vm, err := qemu.CreateVM(c.paths, qemu.CreateOptions{
			Name:       name,
			BaseImage:  *img,
			CPUs:       *cpus,
			MemoryMB:   *mem,
			DiskSizeGB: *disk,
			Timezone:   *tz,
			Locale:     *locale,
			RegionTag:  *region,
			Username:   *user,
			Password:   *pass,
			Hostname:   *hostname,
			Accel:      *accel,
			MaskHW:     *maskHW,
			BlockIPv6:  *blockIPv6,
		})
		if err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "vm": vm})
		}
		fmt.Printf("Created VM %q (base=%s, %dc/%dMB, nic=%s mac=%s, tz=%s)\n",
			vm.Name, vm.BaseImage, vm.CPUs, vm.MemoryMB, vm.Hardware.NICModel, vm.Hardware.MAC, vm.Timezone)
		return nil

	case "start":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk vm start <name> [--accel auto|whpx|tcg] [--wait-ssh]")
		}
		name := args[1]
		fs := flag.NewFlagSet("vm start", flag.ContinueOnError)
		accel := fs.String("accel", "", "override accel (auto|whpx|tcg)")
		waitSSH := fs.Bool("wait-ssh", false, "wait until SSH is ready")
		timeoutSec := fs.Int("timeout", 0, "wait-ssh timeout in seconds")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		// 若本地守护进程在线，优先通过守护进程启动（保证共享目录/剪贴板/虚拟网关生命周期常驻）
		if dAddr := c.activeDaemonAddr(); dAddr != "" {
			body, _ := json.Marshal(map[string]any{
				"accel":    *accel,
				"wait_ssh": *waitSSH,
			})
			client := &http.Client{Timeout: 6 * time.Minute}
			resp, derr := client.Post("http://"+dAddr+"/api/vms/"+name+"/start", "application/json", bytes.NewReader(body))
			if derr == nil {
				defer resp.Body.Close()
				raw, _ := io.ReadAll(resp.Body)
				var res struct {
					OK              bool              `json:"ok"`
					Error           string            `json:"error"`
					Runtime         *config.VMRuntime `json:"runtime"`
					ExitSync        map[string]any   `json:"exit_sync"`
					ExitSyncWarning string            `json:"exit_sync_warning"`
				}
				if json.Unmarshal(raw, &res) == nil {
					if !res.OK {
						return fmt.Errorf("%s", res.Error)
					}
					if c.jsonMode {
						out := map[string]any{"ok": true, "runtime": res.Runtime}
						if res.ExitSync != nil {
							out["exit_sync"] = res.ExitSync
						}
						if res.ExitSyncWarning != "" {
							out["exit_sync_warning"] = res.ExitSyncWarning
						}
						return c.printJSON(out)
					}
					fmt.Printf("Started VM %q via daemon (pid=%d, accel=%s, ssh=127.0.0.1:%d, vnc=127.0.0.1:%d, desktop_vnc=127.0.0.1:%d)\n",
						name, res.Runtime.PID, res.Runtime.AccelUsed, res.Runtime.SSHPort, res.Runtime.VNCPort, res.Runtime.DesktopVNC)
					switch {
					case res.ExitSyncWarning != "":
						fmt.Printf("Warning: %s\n", res.ExitSyncWarning)
					case res.ExitSync["matched"] == true:
						fmt.Printf("Pre-boot exit match: ip=%v (%v %v) -> timezone=%v locale=%v region=%v changed=%v\n",
							res.ExitSync["ip"], res.ExitSync["country"], res.ExitSync["city"], res.ExitSync["timezone"],
							res.ExitSync["locale"], res.ExitSync["region"], res.ExitSync["changed"])
					}
					return nil
				}
			}
		}

		rt, err := qemu.StartVM(c.paths, name, qemu.StartOptions{
			AccelOverride: *accel,
			WaitSSH:       *waitSSH,
			WaitTimeout:   time.Duration(*timeoutSec) * time.Second,
		})
		if err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "runtime": rt})
		}
		fmt.Printf("Started VM %q (pid=%d, accel=%s, ssh=127.0.0.1:%d, vnc=127.0.0.1:%d, desktop_vnc=127.0.0.1:%d)\n",
			name, rt.PID, rt.AccelUsed, rt.SSHPort, rt.VNCPort, rt.DesktopVNC)
		return nil

	case "stop":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk vm stop <name> [--force]")
		}
		name := args[1]
		fs := flag.NewFlagSet("vm stop", flag.ContinueOnError)
		force := fs.Bool("force", false, "force kill immediately")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		if dAddr := c.activeDaemonAddr(); dAddr != "" {
			body, _ := json.Marshal(map[string]any{"force": *force})
			client := &http.Client{Timeout: 40 * time.Second}
			if resp, derr := client.Post("http://"+dAddr+"/api/vms/"+name+"/stop", "application/json", bytes.NewReader(body)); derr == nil {
				_ = resp.Body.Close()
				if c.jsonMode {
					return c.printJSON(map[string]any{"ok": true, "name": name, "state": "stopped"})
				}
				fmt.Printf("Stopped VM %q via daemon\n", name)
				return nil
			}
		}
		if err := qemu.StopVM(c.paths, name, *force); err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "name": name, "state": "stopped"})
		}
		fmt.Printf("Stopped VM %q\n", name)
		return nil

	case "status":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk vm status <name>")
		}
		st, err := qemu.GetVMStatus(c.paths, args[1])
		if err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "status": st})
		}
		return c.printJSON(st)

	case "exec":
		if len(args) < 3 {
			return fmt.Errorf("usage: vmdesk vm exec <name> [--timeout 120] -- <command...>")
		}
		name := args[1]
		rest := args[2:]
		timeoutSec := 120
		var cmdParts []string
		for i := 0; i < len(rest); i++ {
			if rest[i] == "--" {
				cmdParts = rest[i+1:]
				break
			}
			if rest[i] == "--timeout" && i+1 < len(rest) {
				fmt.Sscanf(rest[i+1], "%d", &timeoutSec)
				i++
				continue
			}
			cmdParts = rest[i:]
			break
		}
		if len(cmdParts) == 0 {
			return fmt.Errorf("missing command for vm exec")
		}
		remoteCmd := strings.Join(cmdParts, " ")
		stdout, stderr, code, err := qemu.ExecSSH(c.paths, name, remoteCmd, time.Duration(timeoutSec)*time.Second)
		if c.jsonMode {
			_ = c.printJSON(map[string]any{
				"ok":        err == nil && code == 0,
				"exit_code": code,
				"stdout":    stdout,
				"stderr":    stderr,
				"error":     errString(err),
			})
			if err != nil || code != 0 {
				os.Exit(1)
			}
			return nil
		}
		if stdout != "" {
			fmt.Print(stdout)
		}
		if stderr != "" {
			fmt.Fprint(os.Stderr, stderr)
		}
		if err != nil {
			return err
		}
		if code != 0 {
			os.Exit(code)
		}
		return nil

	case "logs":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk vm logs <name> [--type serial|qemu] [--tail 80]")
		}
		name := args[1]
		fs := flag.NewFlagSet("vm logs", flag.ContinueOnError)
		logType := fs.String("type", "serial", "serial|qemu")
		tailN := fs.Int("tail", 80, "last N lines")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		logPath := c.paths.VMSerialLog(name)
		if *logType == "qemu" {
			logPath = c.paths.VMQemuLog(name)
		}
		data, err := os.ReadFile(logPath)
		if err != nil {
			return err
		}
		lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		if *tailN > 0 && len(lines) > *tailN {
			lines = lines[len(lines)-*tailN:]
		}
		out := strings.Join(lines, "\n")
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "type": *logType, "content": out})
		}
		fmt.Println(out)
		return nil

	case "provision-desktop":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk vm provision-desktop <name>")
		}
		name := args[1]
		out, err := desktop.ProvisionDesktop(c.paths, name)
		if c.jsonMode {
			_ = c.printJSON(map[string]any{
				"ok":     err == nil,
				"vm":     name,
				"output": out,
				"error":  errString(err),
			})
			if err != nil {
				os.Exit(1)
			}
			return nil
		}
		fmt.Println(out)
		return err

	case "clone":
		if len(args) < 3 {
			return fmt.Errorf("usage: vmdesk vm clone <src> <dst> [--tz <tz>] [--region <tag>]")
		}
		srcName, dstName := args[1], args[2]
		fs := flag.NewFlagSet("vm clone", flag.ContinueOnError)
		tz := fs.String("tz", "", "override timezone")
		region := fs.String("region", "", "override region tag")
		if err := fs.Parse(args[3:]); err != nil {
			return err
		}
		vm, err := qemu.CloneVM(c.paths, srcName, dstName, *tz, *region)
		if err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "vm": vm})
		}
		fmt.Printf("Cloned %q -> %q (mac=%s, tz=%s)\n", srcName, dstName, vm.Hardware.MAC, vm.Timezone)
		return nil

	case "commit-template":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk vm commit-template <name> --as <template-name>")
		}
		name := args[1]
		fs := flag.NewFlagSet("vm commit-template", flag.ContinueOnError)
		asName := fs.String("as", "", "new template image name")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		if *asName == "" {
			return fmt.Errorf("missing --as <template-name>")
		}
		if qemu.IsRunning(c.paths, name) {
			return fmt.Errorf("vm %q is running; stop it before committing template", name)
		}
		dst, err := image.CommitToTemplate(c.paths, c.paths.VMDiskFile(name), *asName)
		if err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "template_path": dst})
		}
		fmt.Printf("Committed template: %s\n", dst)
		return nil

	case "delete":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk vm delete <name> [--force]")
		}
		name := args[1]
		fs := flag.NewFlagSet("vm delete", flag.ContinueOnError)
		force := fs.Bool("force", false, "force delete even if running")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		if err := qemu.DeleteVM(c.paths, name, *force); err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "deleted": name})
		}
		fmt.Printf("Deleted VM %q\n", name)
		return nil

	default:
		return fmt.Errorf("unknown vm subcommand %q", args[0])
	}
}

func (c cliContext) cmdMount(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: vmdesk mount list|add|remove <vm> ...")
	}
	sub, name := args[0], args[1]
	vm, err := config.LoadVMConfig(c.paths, name)
	if err != nil {
		return err
	}
	switch sub {
	case "list":
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "mounts": vm.Mounts})
		}
		for _, m := range vm.Mounts {
			fmt.Printf("%s: %s -> %s (ro=%v)\n", m.ID, m.HostPath, m.GuestPath, m.ReadOnly)
		}
		return nil
	case "add":
		if len(args) < 4 {
			return fmt.Errorf("usage: vmdesk mount add <vm> <host-path> <guest-path> [--ro]")
		}
		hostPath, guestPath := args[2], args[3]
		ro := false
		for _, a := range args[4:] {
			if a == "--ro" {
				ro = true
			}
		}
		id := fmt.Sprintf("m-%d", len(vm.Mounts)+1)
		vm.Mounts = append(vm.Mounts, config.MountSpec{
			ID:        id,
			HostPath:  hostPath,
			GuestPath: guestPath,
			ReadOnly:  ro,
		})
		if err := config.SaveVMConfig(c.paths, vm); err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "mounts": vm.Mounts})
		}
		fmt.Printf("Added mount %s -> %s on %q\n", hostPath, guestPath, name)
		return nil
	case "remove":
		if len(args) < 3 {
			return fmt.Errorf("usage: vmdesk mount remove <vm> <id>")
		}
		id := args[2]
		filtered := vm.Mounts[:0]
		for _, m := range vm.Mounts {
			if m.ID != id {
				filtered = append(filtered, m)
			}
		}
		vm.Mounts = filtered
		if err := config.SaveVMConfig(c.paths, vm); err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "mounts": vm.Mounts})
		}
		fmt.Printf("Removed mount %q from %q\n", id, name)
		return nil
	default:
		return fmt.Errorf("unknown mount subcommand %q", sub)
	}
}

func (c cliContext) cmdClipboard(args []string) error {
	if len(args) < 2 || args[0] != "set" {
		return fmt.Errorf("usage: vmdesk clipboard set <vm> --mode off|host-to-guest|bidirectional")
	}
	name := args[1]
	fs := flag.NewFlagSet("clipboard set", flag.ContinueOnError)
	mode := fs.String("mode", "bidirectional", "off|host-to-guest|bidirectional")
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}
	switch *mode {
	case "off", "host-to-guest", "bidirectional":
	default:
		return fmt.Errorf("invalid clipboard mode %q", *mode)
	}
	vm, err := config.LoadVMConfig(c.paths, name)
	if err != nil {
		return err
	}
	vm.Clipboard.Mode = *mode
	if err := config.SaveVMConfig(c.paths, vm); err != nil {
		return err
	}
	if c.jsonMode {
		return c.printJSON(map[string]any{"ok": true, "vm": name, "clipboard": vm.Clipboard})
	}
	fmt.Printf("Clipboard for %q set to %s\n", name, *mode)
	return nil
}

func (c cliContext) cmdProxy(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: vmdesk proxy node|import|profile|set|status|test ...")
	}
	switch args[0] {
	case "node":
		return c.cmdProxyNode(args[1:])
	case "import":
		return c.cmdProxyImport(args[1:])
	case "profile":
		return c.cmdProxyProfile(args[1:])
	case "set":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk proxy set <vm> [--profile <name>] [--mode system|direct|relay] [--exit <node>] [--relay <node>] [--kill-switch=true]")
		}
		name := args[1]
		fs := flag.NewFlagSet("proxy set", flag.ContinueOnError)
		profileName := fs.String("profile", "", "use a configured proxy profile name")
		mode := fs.String("mode", "direct", "system|direct|relay")
		exitNode := fs.String("exit", "", "exit proxy node name")
		relayNode := fs.String("relay", "", "relay proxy node name")
		killSwitch := fs.Bool("kill-switch", true, "enable kill switch")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		gcfg, err := config.LoadGlobalConfig(c.paths)
		if err != nil {
			return err
		}
		if *profileName != "" {
			prof, ok := gcfg.ProxyProfiles[*profileName]
			if !ok {
				return fmt.Errorf("proxy profile %q not found", *profileName)
			}
			*mode = prof.Mode
			*relayNode = prof.RelayNode
			*exitNode = prof.ExitNode
		}
		if *mode == "direct" || *mode == "relay" {
			if _, ok := gcfg.ProxyNodes[*exitNode]; !ok {
				return fmt.Errorf("exit node %q not found (add with `vmdesk proxy node add`)", *exitNode)
			}
		}
		if *mode == "relay" {
			if _, ok := gcfg.ProxyNodes[*relayNode]; !ok {
				return fmt.Errorf("relay node %q not found", *relayNode)
			}
		}
		vm, err := config.LoadVMConfig(c.paths, name)
		if err != nil {
			return err
		}
		nextProxy := vm.Proxy
		nextProxy.ProfileName = *profileName
		nextProxy.Mode = *mode
		nextProxy.ExitNode = *exitNode
		nextProxy.RelayNode = *relayNode
		nextProxy.KillSwitch = *killSwitch

		// 若守护进程在线，交由守护进程统一校验（含启动/运行态锁定）并落盘，避免被拒绝时 CLI 提前污染 vm.json
		if dAddr := c.activeDaemonAddr(); dAddr != "" {
			body, _ := json.Marshal(nextProxy)
			req, _ := http.NewRequest(http.MethodPut, "http://"+dAddr+"/api/vms/"+name+"/proxy", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			client := &http.Client{Timeout: 15 * time.Second}
			resp, derr := client.Do(req)
			if derr != nil {
				return fmt.Errorf("daemon proxy update failed: %w", derr)
			}
			var res struct {
				Closed int                  `json:"closed_old_connections"`
				Error  string               `json:"error"`
				Proxy  config.VMProxyConfig `json:"proxy"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&res)
			_ = resp.Body.Close()
			if resp.StatusCode >= 400 {
				return fmt.Errorf("daemon rejected proxy update (%d): %s", resp.StatusCode, res.Error)
			}
			if c.jsonMode {
				return c.printJSON(map[string]any{"ok": true, "vm": name, "proxy": res.Proxy, "closed_old_connections": res.Closed})
			}
			fmt.Printf("Updated proxy for %q: mode=%s relay=%s exit=%s kill_switch=%v\n",
				name, res.Proxy.Mode, res.Proxy.RelayNode, res.Proxy.ExitNode, res.Proxy.KillSwitch)
			return nil
		}

		if qemu.IsRunning(c.paths, name) {
			return fmt.Errorf("vm %q is running; stop the VM before changing proxy configuration", name)
		}
		vm.Proxy = nextProxy
		if err := config.SaveVMConfig(c.paths, vm); err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "vm": name, "proxy": vm.Proxy, "closed_old_connections": 0})
		}
		fmt.Printf("Updated proxy for %q: mode=%s relay=%s exit=%s kill_switch=%v\n",
			name, vm.Proxy.Mode, vm.Proxy.RelayNode, vm.Proxy.ExitNode, vm.Proxy.KillSwitch)
		return nil

	case "status":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk proxy status <vm>")
		}
		vm, err := config.LoadVMConfig(c.paths, args[1])
		if err != nil {
			return err
		}
		var gwStats map[string]any
		if dAddr := c.activeDaemonAddr(); dAddr != "" {
			if resp, derr := (&http.Client{Timeout: 3 * time.Second}).Get("http://" + dAddr + "/api/vms/" + args[1] + "/proxy"); derr == nil {
				var res struct {
					Gateway map[string]any `json:"gateway"`
				}
				_ = json.NewDecoder(resp.Body).Decode(&res)
				_ = resp.Body.Close()
				gwStats = res.Gateway
			}
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "vm": vm.Name, "proxy": vm.Proxy, "gateway": gwStats})
		}
		return c.printJSON(map[string]any{"proxy": vm.Proxy, "gateway": gwStats})

	case "test":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk proxy test <vm>")
		}
		name := args[1]
		out, stderr, code, err := qemu.ExecSSH(c.paths, name, "curl -fsS --max-time 10 https://ipinfo.io/json || curl -fsS --max-time 10 http://ip-api.com/json", 20*time.Second)
		if c.jsonMode {
			return c.printJSON(map[string]any{
				"ok":        err == nil && code == 0,
				"exit_code": code,
				"result":    strings.TrimSpace(out),
				"stderr":    strings.TrimSpace(stderr),
				"error":     errString(err),
			})
		}
		fmt.Println(strings.TrimSpace(out))
		if err != nil {
			return err
		}
		return nil

	default:
		return fmt.Errorf("unknown proxy subcommand %q", args[0])
	}
}

func (c cliContext) cmdProxyNode(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: vmdesk proxy node list|add|remove")
	}
	gcfg, err := config.LoadGlobalConfig(c.paths)
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "nodes": gcfg.ProxyNodes})
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tTYPE\tSERVER:PORT\tREGION")
		for _, n := range gcfg.ProxyNodes {
			fmt.Fprintf(tw, "%s\t%s\t%s:%d\t%s\n", n.Name, n.Type, n.Server, n.Port, n.Region)
		}
		return tw.Flush()

	case "add":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk proxy node add <name> --type socks5|http|shadowsocks|vless|vmess|trojan --server <host> --port <port> [...]")
		}
		name := args[1]
		fs := flag.NewFlagSet("proxy node add", flag.ContinueOnError)
		typ := fs.String("type", "socks5", "node type")
		role := fs.String("role", "any", "node role: relay|exit|any")
		server := fs.String("server", "", "server host or IP")
		port := fs.Int("port", 0, "server port")
		user := fs.String("user", "", "username")
		pass := fs.String("pass", "", "password")
		uuid := fs.String("uuid", "", "uuid (vless/vmess)")
		method := fs.String("method", "", "cipher method (shadowsocks)")
		tlsEnabled := fs.Bool("tls", false, "enable TLS")
		sni := fs.String("sni", "", "TLS SNI")
		region := fs.String("region", "", "region label, e.g. ID/US/HK")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		if *server == "" || *port <= 0 {
			return fmt.Errorf("--server and --port are required")
		}
		node := config.ProxyNode{
			Name:      name,
			Role:      strings.ToLower(*role),
			Type:      strings.ToLower(*typ),
			Server:    *server,
			Port:      *port,
			Username:  *user,
			Password:  *pass,
			UUID:      *uuid,
			Method:    *method,
			TLS:       *tlsEnabled,
			SNI:       *sni,
			Region:    *region,
			CreatedAt: config.NowRFC3339(),
		}
		gcfg.ProxyNodes[name] = node
		if err := config.SaveGlobalConfig(c.paths, gcfg); err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "node": node})
		}
		fmt.Printf("Saved proxy node %q (%s %s:%d)\n", node.Name, node.Type, node.Server, node.Port)
		return nil

	case "remove":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk proxy node remove <name>")
		}
		delete(gcfg.ProxyNodes, args[1])
		if err := config.SaveGlobalConfig(c.paths, gcfg); err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "removed": args[1]})
		}
		fmt.Printf("Removed proxy node %q\n", args[1])
		return nil

	default:
		return fmt.Errorf("unknown proxy node subcommand %q", args[0])
	}
}

// cmdProxyImport 批量导入订阅（Base64 链接列表 / Clash YAML / sing-box JSON）或分享链接文本。
func (c cliContext) cmdProxyImport(args []string) error {
	fs := flag.NewFlagSet("proxy import", flag.ContinueOnError)
	subURL := fs.String("url", "", "subscription url (http/https)")
	file := fs.String("file", "", "local file with subscription content, or '-' for stdin")
	userAgent := fs.String("user-agent", proxy.SubscriptionUserAgent, "User-Agent used to fetch the subscription (airports pick Clash YAML / sing-box JSON / base64 links by UA)")
	tag := fs.String("tag", "", "optional node name prefix '<tag>-' that keeps one subscription grouped")
	prune := fs.Bool("prune", false, "remove stale '<tag>-' nodes missing from this fetch (requires --tag; nodes referenced by profiles or VMs are kept)")
	profiles := fs.Bool("profiles", false, "create a direct-mode profile for each imported node")
	role := fs.String("role", "", "force node role: exit|relay|any (default exit)")
	region := fs.String("region", "", "force region tag for all nodes, e.g. US (default: guessed from node names)")
	note := fs.String("note", "", "note for newly imported nodes")
	dryRun := fs.Bool("dry-run", false, "parse and preview without saving")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if (*subURL == "") == (*file == "") {
		return fmt.Errorf("usage: vmdesk proxy import (--url <https://...> | --file <path|->) [--tag <tag>] [--prune] [--profiles] [--role exit|relay|any] [--region US] [--note ...] [--user-agent <ua>] [--dry-run]")
	}

	var (
		body   []byte
		source string
		err    error
	)
	switch {
	case *subURL != "":
		source = "url"
		body, err = proxy.FetchSubscription(*subURL, 30*time.Second, *userAgent)
	case *file == "-":
		source = "stdin"
		body, err = io.ReadAll(os.Stdin)
	default:
		source = "file"
		body, err = os.ReadFile(*file)
	}
	if err != nil {
		return err
	}
	parsed, err := proxy.ParseSubscription(body)
	if err != nil {
		if parsed == nil {
			return err
		}
		return fmt.Errorf("%w (skipped %d unsupported entries, %d info entries)", err, len(parsed.Skipped), parsed.InfoEntries)
	}
	gcfg, err := config.LoadGlobalConfig(c.paths)
	if err != nil {
		return err
	}
	vmCfgs, vmErr := qemu.ListVMConfigs(c.paths)
	if vmErr != nil && *prune {
		return fmt.Errorf("cannot check node references before --prune: %w", vmErr)
	}
	summary, err := proxy.ApplyImportedNodes(gcfg, vmCfgs, parsed, proxy.ImportOptions{
		Role:     *role,
		Tag:      *tag,
		Region:   *region,
		Note:     *note,
		Prune:    *prune,
		Profiles: *profiles,
	})
	if err != nil {
		return err
	}
	if !*dryRun {
		if err := config.SaveGlobalConfig(c.paths, gcfg); err != nil {
			return err
		}
	}
	if c.jsonMode {
		return c.printJSON(map[string]any{"ok": true, "dry_run": *dryRun, "source": source, "summary": summary})
	}

	verb := "Imported"
	if *dryRun {
		verb = "Would import"
	}
	fmt.Printf("%s %d nodes (added %d, updated %d, skipped %d unsupported, %d info entries)\n",
		verb, len(summary.Nodes), len(summary.Added), len(summary.Updated), len(parsed.Skipped), parsed.InfoEntries)
	if len(parsed.Skipped) > 0 {
		fmt.Printf("  skipped entries: %s\n", strings.Join(parsed.Skipped, ", "))
	}
	if len(summary.Pruned) > 0 {
		fmt.Printf("  pruned %d stale nodes: %s\n", len(summary.Pruned), strings.Join(summary.Pruned, ", "))
	}
	if len(summary.PruneKept) > 0 {
		fmt.Printf("  kept %d referenced nodes: %s\n", len(summary.PruneKept), strings.Join(summary.PruneKept, ", "))
	}
	if len(summary.ProfilesCreated) > 0 {
		fmt.Printf("  created %d direct profiles\n", len(summary.ProfilesCreated))
	}
	if *dryRun {
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tTYPE\tSERVER:PORT\tREGION")
		for _, n := range summary.Nodes {
			fmt.Fprintf(tw, "%s\t%s\t%s:%d\t%s\n", n.Name, n.Type, n.Server, n.Port, n.Region)
		}
		return tw.Flush()
	}
	fmt.Println(`Next: vmdesk proxy node list --json | vmdesk proxy profile test <profile> | vmdesk proxy set <vm> --profile <profile>`)
	return nil
}

func (c cliContext) cmdProxyProfile(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: vmdesk proxy profile list|add|remove|test ...")
	}
	gcfg, err := config.LoadGlobalConfig(c.paths)
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "profiles": gcfg.ProxyProfiles})
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tMODE\tCHAIN\tLAST_TEST")
		for _, prof := range gcfg.ProxyProfiles {
			chain := prof.ExitNode
			if prof.Mode == "relay" {
				chain = prof.RelayNode + " -> " + prof.ExitNode
			}
			lt := "-"
			if prof.LastTest != nil {
				if prof.LastTest.OK {
					lt = fmt.Sprintf("%dms (%s %s)", prof.LastTest.LatencyMs, prof.LastTest.IP, prof.LastTest.Country)
				} else {
					lt = "FAIL: " + prof.LastTest.Error
				}
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", prof.Name, prof.Mode, chain, lt)
		}
		return tw.Flush()

	case "add":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk proxy profile add <name> --exit <exit-node> [--relay <relay-node>] [--region US] [--note ...]")
		}
		name := strings.TrimSpace(args[1])
		if err := config.ValidateProxyProfileName(name); err != nil {
			return err
		}
		fs := flag.NewFlagSet("proxy profile add", flag.ContinueOnError)
		exitNode := fs.String("exit", "", "exit node name")
		relayNode := fs.String("relay", "", "optional relay node name")
		region := fs.String("region", "", "region label")
		note := fs.String("note", "", "note")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		if *exitNode == "" {
			return fmt.Errorf("--exit is required")
		}
		if _, ok := gcfg.ProxyNodes[*exitNode]; !ok {
			return fmt.Errorf("exit node %q not found", *exitNode)
		}
		mode := "direct"
		if *relayNode != "" {
			if _, ok := gcfg.ProxyNodes[*relayNode]; !ok {
				return fmt.Errorf("relay node %q not found", *relayNode)
			}
			mode = "relay"
		}
		prof := config.ProxyProfile{
			Name:      name,
			Mode:      mode,
			RelayNode: *relayNode,
			ExitNode:  *exitNode,
			Region:    *region,
			Note:      *note,
			CreatedAt: config.NowRFC3339(),
		}
		gcfg.ProxyProfiles[name] = prof
		if err := config.SaveGlobalConfig(c.paths, gcfg); err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "profile": prof})
		}
		fmt.Printf("Saved proxy profile %q (%s)\n", prof.Name, prof.Mode)
		return nil

	case "remove":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk proxy profile remove <name>")
		}
		delete(gcfg.ProxyProfiles, args[1])
		if err := config.SaveGlobalConfig(c.paths, gcfg); err != nil {
			return err
		}
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": true, "removed": args[1]})
		}
		fmt.Printf("Removed proxy profile %q\n", args[1])
		return nil

	case "test":
		if len(args) < 2 {
			return fmt.Errorf("usage: vmdesk proxy profile test <name>")
		}
		prof, ok := gcfg.ProxyProfiles[args[1]]
		if !ok {
			return fmt.Errorf("proxy profile %q not found", args[1])
		}
		res := proxy.TestProfile(c.paths, prof, gcfg)
		prof.LastTest = &res
		gcfg.ProxyProfiles[prof.Name] = prof
		_ = config.SaveGlobalConfig(c.paths, gcfg)
		if c.jsonMode {
			return c.printJSON(map[string]any{"ok": res.OK, "profile": prof.Name, "result": res})
		}
		if res.OK {
			fmt.Printf("[OK] %s: %d ms | IP=%s | %s %s | %s | TZ=%s\n",
				prof.Name, res.LatencyMs, res.IP, res.Country, res.City, res.Org, res.Timezone)
		} else {
			return fmt.Errorf("profile %q test failed: %s", prof.Name, res.Error)
		}
		return nil

	default:
		return fmt.Errorf("unknown proxy profile subcommand %q", args[0])
	}
}

func (c cliContext) activeDaemonAddr() string {
	gcfg, err := config.LoadGlobalConfig(c.paths)
	addr := "127.0.0.1:17890"
	if err == nil && gcfg.DaemonAddr != "" {
		addr = gcfg.DaemonAddr
	}
	client := &http.Client{Timeout: 400 * time.Millisecond}
	resp, err := client.Get("http://" + addr + "/api/health")
	if err != nil {
		return ""
	}
	_ = resp.Body.Close()
	if resp.StatusCode == 200 {
		return addr
	}
	return ""
}

func (c cliContext) cmdDaemon(args []string) error {
	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:17890", "listen address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	apiPort := 17890
	if parts := strings.Split(*addr, ":"); len(parts) > 1 {
		fmt.Sscanf(parts[len(parts)-1], "%d", &apiPort)
	}
	gwMgr := netgw.NewManager(c.paths, apiPort)
	fmt.Fprintf(os.Stderr, "VMDesk daemon listening on http://%s (home=%s, netgw=gVisor+sing-box)\n", *addr, c.paths.Home)
	d := api.NewDaemon(c.paths, *addr, gwMgr)
	return d.ListenAndServe()
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
