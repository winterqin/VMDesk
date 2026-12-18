package share

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"vmdesk/internal/config"
)

// Server 为单台 VM 提供沙箱化 SFTP 共享目录服务（绑定在 127.0.0.1，仅允许访问该 VM 配置的 Mounts）。
type Server struct {
	mu       sync.RWMutex
	vmName   string
	token    string
	mounts   []config.MountSpec
	listener net.Listener
	port     int
	sshCfg   *ssh.ServerConfig
	closed   bool
}

func NewServer(vmName, token string, mounts []config.MountSpec) (*Server, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return nil, err
	}

	s := &Server{
		vmName: vmName,
		token:  token,
		mounts: append([]config.MountSpec(nil), mounts...),
	}

	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if (c.User() == "share" || c.User() == "vmdesk") && string(pass) == s.token {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("unauthorized share access for %s", vmName)
		},
	}
	cfg.AddHostKey(signer)
	s.sshCfg = cfg

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s.listener = ln
	s.port = ln.Addr().(*net.TCPAddr).Port

	go s.acceptLoop()
	return s, nil
}

func (s *Server) Port() int     { return s.port }
func (s *Server) Token() string { return s.token }

func (s *Server) UpdateMounts(mounts []config.MountSpec) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mounts = append([]config.MountSpec(nil), mounts...)
}

func (s *Server) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	if s.listener != nil {
		return s.listener.Close()
	}
	return nil
}

func (s *Server) acceptLoop() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			s.mu.RLock()
			closed := s.closed
			s.mu.RUnlock()
			if closed {
				return
			}
			continue
		}
		go s.handleConn(conn)
	}
}

func (s *Server) handleConn(raw net.Conn) {
	defer raw.Close()
	sconn, chans, reqs, err := ssh.NewServerConn(raw, s.sshCfg)
	if err != nil {
		return
	}
	defer sconn.Close()
	go ssh.DiscardRequests(reqs)

	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(ssh.UnknownChannelType, "unknown channel type")
			continue
		}
		ch, requests, err := newChan.Accept()
		if err != nil {
			continue
		}
		go func(in <-chan *ssh.Request) {
			for req := range in {
				ok := false
				if req.Type == "subsystem" && len(req.Payload) >= 4 {
					if string(req.Payload[4:]) == "sftp" {
						ok = true
					}
				}
				_ = req.Reply(ok, nil)
			}
		}(requests)

		h := &mountHandler{srv: s}
		server := sftp.NewRequestServer(ch, sftp.Handlers{
			FileGet:  h,
			FilePut:  h,
			FileCmd:  h,
			FileList: h,
		})
		_ = server.Serve()
		_ = ch.Close()
	}
}

// mountHandler 将虚拟路径 /<mount-id>/... 安全映射到对应的宿主机目录，防止越权遍历。
type mountHandler struct {
	srv *Server
}

func (h *mountHandler) resolve(vpath string) (hostPath string, isRoot bool, readOnly bool, err error) {
	clean := path.Clean("/" + strings.ReplaceAll(vpath, "\\", "/"))
	if clean == "/" {
		return "", true, true, nil
	}
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	id := parts[0]
	rel := ""
	if len(parts) > 1 {
		rel = filepath.Join(parts[1:]...)
	}

	h.srv.mu.RLock()
	defer h.srv.mu.RUnlock()
	for _, m := range h.srv.mounts {
		if m.ID == id {
			base, err := filepath.Abs(m.HostPath)
			if err != nil {
				return "", false, m.ReadOnly, err
			}
			_ = os.MkdirAll(base, 0o755)
			full := filepath.Join(base, rel)
			fullAbs, err := filepath.Abs(full)
			if err != nil {
				return "", false, m.ReadOnly, err
			}
			// 严格前缀沙箱校验，防止 .. 逃逸出挂载目录
			baseWithSep := base
			if !strings.HasSuffix(baseWithSep, string(os.PathSeparator)) {
				baseWithSep += string(os.PathSeparator)
			}
			if !strings.EqualFold(fullAbs, base) && !strings.HasPrefix(strings.ToLower(fullAbs), strings.ToLower(baseWithSep)) {
				return "", false, true, os.ErrPermission
			}
			return fullAbs, false, m.ReadOnly, nil
		}
	}
	return "", false, true, os.ErrNotExist
}

func (h *mountHandler) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	p, isRoot, _, err := h.resolve(r.Filepath)
	if err != nil || isRoot {
		return nil, os.ErrNotExist
	}
	return os.Open(p)
}

func (h *mountHandler) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	p, isRoot, ro, err := h.resolve(r.Filepath)
	if err != nil {
		return nil, err
	}
	if isRoot || ro {
		return nil, os.ErrPermission
	}
	flags := os.O_CREATE | os.O_WRONLY
	pflags := r.Pflags()
	if pflags.Trunc {
		flags |= os.O_TRUNC
	}
	if pflags.Append {
		flags |= os.O_APPEND
	}
	return os.OpenFile(p, flags, 0o644)
}

func (h *mountHandler) Filecmd(r *sftp.Request) error {
	p, isRoot, ro, err := h.resolve(r.Filepath)
	if err != nil {
		return err
	}
	if isRoot || ro {
		return os.ErrPermission
	}
	switch r.Method {
	case "Setstat":
		return nil
	case "Rename":
		dst, dstRoot, dstRO, err := h.resolve(r.Target)
		if err != nil {
			return err
		}
		if dstRoot || dstRO {
			return os.ErrPermission
		}
		return os.Rename(p, dst)
	case "Rmdir", "Remove":
		return os.Remove(p)
	case "Mkdir":
		return os.MkdirAll(p, 0o755)
	default:
		return sftp.ErrSSHFxOpUnsupported
	}
}

func (h *mountHandler) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	p, isRoot, _, err := h.resolve(r.Filepath)
	if err != nil {
		return nil, err
	}
	switch r.Method {
	case "List":
		if isRoot {
			h.srv.mu.RLock()
			var infos []os.FileInfo
			for _, m := range h.srv.mounts {
				infos = append(infos, virtualDirInfo{name: m.ID})
			}
			h.srv.mu.RUnlock()
			return listerAt(infos), nil
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return nil, err
		}
		infos := make([]os.FileInfo, 0, len(entries))
		for _, e := range entries {
			if fi, err := e.Info(); err == nil {
				infos = append(infos, fi)
			}
		}
		return listerAt(infos), nil

	case "Stat", "Lstat":
		if isRoot {
			return listerAt([]os.FileInfo{virtualDirInfo{name: "/"}}), nil
		}
		fi, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		return listerAt([]os.FileInfo{fi}), nil
	default:
		return nil, sftp.ErrSSHFxOpUnsupported
	}
}

type listerAt []os.FileInfo

func (l listerAt) ListAt(ls []os.FileInfo, offset int64) (int, error) {
	if offset >= int64(len(l)) {
		return 0, io.EOF
	}
	n := copy(ls, l[offset:])
	if n < len(ls) {
		return n, io.EOF
	}
	return n, nil
}

type virtualDirInfo struct{ name string }

func (v virtualDirInfo) Name() string       { return v.name }
func (v virtualDirInfo) Size() int64        { return 0 }
func (v virtualDirInfo) Mode() os.FileMode  { return os.ModeDir | 0o755 }
func (v virtualDirInfo) ModTime() time.Time { return time.Now() }
func (v virtualDirInfo) IsDir() bool        { return true }
func (v virtualDirInfo) Sys() any           { return nil }
