package qemu

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"time"
)

// QMPClient 封装与 QEMU Machine Protocol (TCP) 的单次控制交互。
type QMPClient struct {
	conn net.Conn
	r    *bufio.Reader
}

func DialQMP(port int, timeout time.Duration) (*QMPClient, error) {
	if port <= 0 {
		return nil, fmt.Errorf("invalid qmp port %d", port)
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), timeout)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	c := &QMPClient{conn: conn, r: bufio.NewReader(conn)}
	// 读取 greeting
	if _, err := c.readLine(); err != nil {
		conn.Close()
		return nil, err
	}
	// 发送 qmp_capabilities 激活命令模式
	if _, err := c.Execute("qmp_capabilities", nil); err != nil {
		conn.Close()
		return nil, err
	}
	return c, nil
}

func (c *QMPClient) Close() error {
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}

func (c *QMPClient) readLine() ([]byte, error) {
	line, err := c.r.ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	return line, nil
}

func (c *QMPClient) Execute(command string, args map[string]any) (map[string]any, error) {
	req := map[string]any{"execute": command}
	if len(args) > 0 {
		req["arguments"] = args
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')
	if _, err := c.conn.Write(data); err != nil {
		return nil, err
	}
	// 忽略异步事件，直到拿到 return 或 error
	for i := 0; i < 16; i++ {
		line, err := c.readLine()
		if err != nil {
			return nil, err
		}
		var resp map[string]any
		if err := json.Unmarshal(line, &resp); err != nil {
			continue
		}
		if _, isEvent := resp["event"]; isEvent {
			continue
		}
		if errObj, hasErr := resp["error"]; hasErr {
			return nil, fmt.Errorf("qmp %s error: %v", command, errObj)
		}
		return resp, nil
	}
	return nil, fmt.Errorf("qmp %s: no reply", command)
}

func QMPPing(port int) bool {
	c, err := DialQMP(port, 800*time.Millisecond)
	if err != nil {
		return false
	}
	defer c.Close()
	_, err = c.Execute("query-status", nil)
	return err == nil
}
