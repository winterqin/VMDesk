package image

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"vmdesk/internal/config"
)

// ImageInfo 描述本地已有的模板镜像。
type ImageInfo struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	SizeMB    int64  `json:"size_mb"`
	Modified  string `json:"modified"`
}

// KnownImage 预置官方纯净镜像源（优先高速国内镜像，失败自动回退官方源）。
type KnownImage struct {
	Alias    string
	Filename string
	URLs     []string
	SumsURLs []string
	SumMatch string
}

var Catalog = map[string]KnownImage{
	"ubuntu-24.04": {
		Alias:    "ubuntu-24.04",
		Filename: "ubuntu-24.04-cloud.img",
		URLs: []string{
			"https://mirrors.tuna.tsinghua.edu.cn/ubuntu-cloud-images/noble/current/noble-server-cloudimg-amd64.img",
			"https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-amd64.img",
		},
		SumsURLs: []string{
			"https://mirrors.tuna.tsinghua.edu.cn/ubuntu-cloud-images/noble/current/SHA256SUMS",
			"https://cloud-images.ubuntu.com/noble/current/SHA256SUMS",
		},
		SumMatch: "noble-server-cloudimg-amd64.img",
	},
	"ubuntu-22.04": {
		Alias:    "ubuntu-22.04",
		Filename: "ubuntu-22.04-cloud.img",
		URLs: []string{
			"https://mirrors.tuna.tsinghua.edu.cn/ubuntu-cloud-images/jammy/current/jammy-server-cloudimg-amd64.img",
			"https://cloud-images.ubuntu.com/jammy/current/jammy-server-cloudimg-amd64.img",
		},
		SumsURLs: []string{
			"https://mirrors.tuna.tsinghua.edu.cn/ubuntu-cloud-images/jammy/current/SHA256SUMS",
			"https://cloud-images.ubuntu.com/jammy/current/SHA256SUMS",
		},
		SumMatch: "jammy-server-cloudimg-amd64.img",
	},
}

func List(p config.Paths) ([]ImageInfo, error) {
	if err := os.MkdirAll(p.ImagesDir(), 0o755); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(p.ImagesDir())
	if err != nil {
		return nil, err
	}
	var out []ImageInfo
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".img" && ext != ".qcow2" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, ImageInfo{
			Name:      e.Name(),
			Path:      filepath.Join(p.ImagesDir(), e.Name()),
			SizeBytes: info.Size(),
			SizeMB:    info.Size() / (1024 * 1024),
			Modified:  info.ModTime().Format(time.RFC3339),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ResolveImagePath 将别名（如 ubuntu-24.04）或文件名或绝对路径解析为存在的母镜像路径。
func ResolveImagePath(p config.Paths, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		ref = "ubuntu-24.04"
	}
	if known, ok := Catalog[ref]; ok {
		cand := filepath.Join(p.ImagesDir(), known.Filename)
		if _, err := os.Stat(cand); err == nil {
			return cand, nil
		}
	}
	// 直接匹配 images 目录下文件名（支持省略 .qcow2 / .img 后缀）
	candidates := []string{
		ref,
		filepath.Join(p.ImagesDir(), ref),
		filepath.Join(p.ImagesDir(), ref+".qcow2"),
		filepath.Join(p.ImagesDir(), ref+".img"),
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			abs, err := filepath.Abs(c)
			if err == nil {
				return abs, nil
			}
			return c, nil
		}
	}
	return "", fmt.Errorf("image %q not found in %s (run `vmdesk image pull ubuntu-24.04`)", ref, p.ImagesDir())
}

// Pull 下载预置官方纯净镜像并校验 SHA256。
func Pull(p config.Paths, alias string, force bool, progress io.Writer) (ImageInfo, error) {
	known, ok := Catalog[alias]
	if !ok {
		return ImageInfo{}, fmt.Errorf("unknown image alias %q (supported: ubuntu-24.04, ubuntu-22.04)", alias)
	}
	if err := os.MkdirAll(p.ImagesDir(), 0o755); err != nil {
		return ImageInfo{}, err
	}
	dst := filepath.Join(p.ImagesDir(), known.Filename)
	if !force {
		if st, err := os.Stat(dst); err == nil && st.Size() > 10*1024*1024 {
			return ImageInfo{
				Name:      known.Filename,
				Path:      dst,
				SizeBytes: st.Size(),
				SizeMB:    st.Size() / (1024 * 1024),
				Modified:  st.ModTime().Format(time.RFC3339),
			}, nil
		}
	}

	var expectedHash string
	for _, u := range known.SumsURLs {
		if h, err := fetchExpectedSHA256(u, known.SumMatch); err == nil && h != "" {
			expectedHash = h
			break
		}
	}

	part := dst + ".part"
	var lastErr error
	for _, u := range known.URLs {
		if progress != nil {
			fmt.Fprintf(progress, "Downloading %s from %s ...\n", known.Filename, u)
		}
		gotHash, err := downloadFile(u, part)
		if err != nil {
			lastErr = err
			continue
		}
		if expectedHash != "" && !strings.EqualFold(gotHash, expectedHash) {
			_ = os.Remove(part)
			lastErr = fmt.Errorf("sha256 mismatch: got %s expected %s", gotHash, expectedHash)
			continue
		}
		if err := os.Rename(part, dst); err != nil {
			return ImageInfo{}, err
		}
		st, err := os.Stat(dst)
		if err != nil {
			return ImageInfo{}, err
		}
		return ImageInfo{
			Name:      known.Filename,
			Path:      dst,
			SizeBytes: st.Size(),
			SizeMB:    st.Size() / (1024 * 1024),
			Modified:  st.ModTime().Format(time.RFC3339),
		}, nil
	}
	return ImageInfo{}, fmt.Errorf("failed to download %s: %w", alias, lastErr)
}

func fetchExpectedSHA256(url, matchName string) (string, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("http %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == matchName {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", nil
}

func downloadFile(url, dst string) (string, error) {
	client := &http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("http %d from %s", resp.StatusCode, url)
	}
	f, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// CreateOverlayDisk 基于母镜像创建 qcow2 差分盘并扩容到指定 GB（写时复制，秒级创建）。
func CreateOverlayDisk(p config.Paths, baseImagePath, dstDiskPath string, sizeGB int) error {
	qemuImg := p.QemuImgBin()
	if _, err := os.Stat(qemuImg); err != nil {
		return fmt.Errorf("qemu-img not found at %s", qemuImg)
	}
	if sizeGB <= 0 {
		sizeGB = 30
	}
	if err := os.MkdirAll(filepath.Dir(dstDiskPath), 0o755); err != nil {
		return err
	}
	// 创建 backing file 差分盘
	cmd := exec.Command(qemuImg, "create", "-f", "qcow2", "-b", baseImagePath, "-F", "qcow2", dstDiskPath, fmt.Sprintf("%dG", sizeGB))
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000, HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("qemu-img create failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// CommitToTemplate 将某个已关机实例的磁盘合并固化为一个新的独立母镜像，供后续实例直接复用。
func CommitToTemplate(p config.Paths, vmDiskPath, templateName string) (string, error) {
	qemuImg := p.QemuImgBin()
	if !strings.HasSuffix(strings.ToLower(templateName), ".qcow2") {
		templateName += ".qcow2"
	}
	dst := filepath.Join(p.ImagesDir(), templateName)
	tmp := dst + ".part"
	_ = os.Remove(tmp)
	cmd := exec.Command(qemuImg, "convert", "-O", "qcow2", "-c", vmDiskPath, tmp)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000, HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("qemu-img convert failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if err := os.Rename(tmp, dst); err != nil {
		return "", err
	}
	return dst, nil
}
