// Package core 是数据面进程：进程内跑 Caddy，监听用户端口按域名反代。
//
// 它不碰 DNS 凭据、不申请证书，只读 certs/ 下的现成文件；管理面（admin）
// 通过 core.sock 让它重新加载配置。这样即使 admin 侧被攻破，也拿不到 TLS 私钥以外的秘密。
package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"fnsite/internal/caddycfg"
	"fnsite/internal/engine"
	"fnsite/internal/netinfo"
	"fnsite/internal/store"
)

// Request 是管理面发来的命令。
type Request struct {
	Cmd string `json:"cmd"` // reload | status
}

// Response 是命令结果。
type Response struct {
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Sites  int    `json:"sites,omitempty"`
	Listen []int  `json:"listen,omitempty"`
}

// Run 启动数据面，直到 ctx 结束。
func Run(ctx context.Context, st *store.Store, socketPath string) error {
	eng, err := engine.New(st.CaddyDir())
	if err != nil {
		return fmt.Errorf("初始化 Caddy 失败：%w", err)
	}

	cfg, err := buildConfig(st)
	if err != nil {
		return err
	}
	dumpConfig(st, cfg)
	if err := eng.Apply(cfg); err != nil {
		return explainLoadError(err, st)
	}

	ln, err := listenSocket(socketPath)
	if err != nil {
		return err
	}
	defer func() {
		ln.Close()
		os.Remove(socketPath)
		_ = eng.Stop()
	}()

	go func() {
		<-ctx.Done()
		ln.Close()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			default:
			}
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("accept: %w", err)
		}
		go handle(conn, eng, st)
	}
}

func handle(conn net.Conn, eng *engine.Engine, st *store.Store) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Minute))

	var req Request
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&req); err != nil {
		writeResp(conn, Response{Error: "请求格式错误"})
		return
	}
	switch req.Cmd {
	case "reload":
		cfg, err := buildConfig(st)
		if err != nil {
			writeResp(conn, Response{Error: err.Error()})
			return
		}
		dumpConfig(st, cfg)
		if err := eng.Apply(cfg); err != nil {
			writeResp(conn, Response{Error: err.Error()})
			return
		}
		state, _, _ := st.Load()
		resp := Response{OK: true}
		if state != nil {
			resp.Sites = len(state.Sites)
			resp.Listen = state.EnabledPorts()
		}
		writeResp(conn, resp)
	case "status":
		state, _, _ := st.Load()
		resp := Response{OK: true}
		if state != nil {
			resp.Sites = len(state.Sites)
			resp.Listen = state.EnabledPorts()
		}
		writeResp(conn, resp)
	default:
		writeResp(conn, Response{Error: "未知命令：" + req.Cmd})
	}
}

func writeResp(conn net.Conn, r Response) {
	b, _ := json.Marshal(r)
	_, _ = conn.Write(append(b, '\n'))
}

// listenSocket 监听 admin 与 core 之间的控制通道。
//
// 生产环境用 unix socket（0600，仅同 uid 可连）。Windows 上 AF_UNIX 的
// 权限位与残留文件删除都有坑，本地调试改用 TCP 回环：设 FNSITE_CORE_ADDR=127.0.0.1:18788。
func listenSocket(path string) (net.Listener, error) {
	if addr := os.Getenv("FNSITE_CORE_ADDR"); addr != "" {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("监听 %s 失败：%w", addr, err)
		}
		return ln, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("创建 socket 目录失败：%w", err)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("清理旧 socket 失败：%w", err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("监听 %s 失败（若上一次异常退出，请删除该文件）：%w", path, err)
	}
	// 只允许同一应用用户（admin 与 core 同 uid）连接。
	// Windows 不支持对 unix socket 设权限位，本地调试时跳过。
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o600); err != nil {
			ln.Close()
			return nil, fmt.Errorf("设置 socket 权限失败：%w", err)
		}
	}
	return ln, nil
}

// explainLoadError 把「端口被占用」这种常见失败翻译成人话，直接指出占用者。
// 只用在启动阶段：此时本进程还没监听任何端口，探测结果是准的。
func explainLoadError(err error, st *store.Store) error {
	if !strings.Contains(strings.ToLower(err.Error()), "address already in use") {
		return fmt.Errorf("加载配置失败：%w", err)
	}
	state, _, lerr := st.Load()
	if lerr != nil || state == nil {
		return fmt.Errorf("加载配置失败：%w", err)
	}
	var hints []string
	for _, p := range state.EnabledPorts() {
		if netinfo.Probe(p) == nil {
			continue
		}
		owner := netinfo.PortOwner(p)
		if owner == "" {
			owner = "其它程序（可能已退出，重试即可）"
		}
		hints = append(hints, fmt.Sprintf("端口 %d 被 %s 占用", p, owner))
	}
	if len(hints) == 0 {
		return fmt.Errorf("加载配置失败：%w", err)
	}
	return fmt.Errorf("加载配置失败：%s。请先停掉占用者（例如旧的 nginx 容器）再启动本应用：%w",
		strings.Join(hints, "；"), err)
}

// dumpConfig 把最近一次生效的配置留一份到 logs/last-config.json，
// 现场排障时可以直接看到“到底给 Caddy 喂了什么”，不必复现。
func dumpConfig(st *store.Store, cfg []byte) {
	path := filepath.Join(st.LogsDir(), "last-config.json")
	_ = os.WriteFile(path, cfg, 0o600)
}

// buildConfig 从磁盘状态生成 Caddy 配置。
func buildConfig(st *store.Store) ([]byte, error) {
	state, usedBackup, err := st.Load()
	if err != nil {
		return nil, err
	}
	if usedBackup {
		// 主文件损坏、用快照兜底时仍然起服务，但要让用户知道
		fmt.Fprintln(os.Stderr, "警告：state.json 损坏，已用最近快照启动")
	}
	return caddycfg.Build(state, caddycfg.Options{
		AccessLog: filepath.Join(st.LogsDir(), "access.jsonl"),
		CertFiles: st.CertFiles,
	})
}

// Client 是管理面呼叫数据面的客户端。
type Client struct {
	Path string
}

// Reload 让数据面重新加载配置；失败时数据面保持旧配置。
func (c *Client) Reload() error {
	resp, err := c.call(Request{Cmd: "reload"})
	if err != nil {
		return fmt.Errorf("通知转发进程重载失败：%w", err)
	}
	if !resp.OK {
		return errors.New(resp.Error)
	}
	return nil
}

// Status 查询数据面是否在线。
func (c *Client) Status() (Response, error) {
	return c.call(Request{Cmd: "status"})
}

// dialCore 支持 unix socket 与 TCP（本地调试）。
func dialCore(path string) (net.Conn, error) {
	if strings.Contains(path, ":") && !strings.Contains(path, "\\") {
		return net.DialTimeout("tcp", path, 3*time.Second)
	}
	return net.DialTimeout("unix", path, 3*time.Second)
}

func (c *Client) call(req Request) (Response, error) {
	conn, err := dialCore(c.Path)
	if err != nil {
		return Response{}, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Minute))
	b, _ := json.Marshal(req)
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return Response{}, err
	}
	var resp Response
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&resp); err != nil {
		return Response{}, err
	}
	return resp, nil
}
