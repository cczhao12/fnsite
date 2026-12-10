// Package dev 提供一个“非 fnOS 环境”的平台实现，只为本地开发与端到端自测。
//
// 它不做网关鉴权（没有 X-Trim-* 头时按管理员处理），监听本机 TCP 端口，
// 数据目录由命令行指定。正式安装运行时不会用到它。
package dev

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"

	"fnsite/internal/platform"
)

// Dev 是最小平台实现。
type Dev struct {
	addr     string
	dataDir  string
	share    string
	readOnly atomic.Bool
}

// New 构造开发平台。
func New(addr, dataDir string) (*Dev, error) {
	if addr == "" {
		addr = "127.0.0.1:8787"
	}
	if dataDir == "" {
		return nil, errors.New("缺少数据目录")
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	share := filepath.Join(abs, "share")
	if err := os.MkdirAll(share, 0o700); err != nil {
		return nil, err
	}
	return &Dev{addr: addr, dataDir: abs, share: share}, nil
}

// DataDir 返回数据目录。
func (d *Dev) DataDir() string { return d.dataDir }

// BasePath 开发环境没有网关前缀。
func (d *Dev) BasePath() string { return "" }

// Listen 监听本地 TCP。
func (d *Dev) Listen() (net.Listener, error) {
	ln, err := net.Listen("tcp", d.addr)
	if err != nil {
		return nil, fmt.Errorf("监听 %s 失败：%w", d.addr, err)
	}
	return ln, nil
}

// Identify 开发环境下默认是全权限管理员。
func (d *Dev) Identify(r *http.Request) (platform.User, error) {
	return platform.User{ID: "dev", Name: "本地调试", Admin: !d.readOnly.Load()}, nil
}

// ReportStartupError 打到 stderr。
func (d *Dev) ReportStartupError(err error) { fmt.Fprintln(os.Stderr, err) }

// CheckDir 开发环境不做平台限制。
func (d *Dev) CheckDir(string) error { return nil }

// ReleaseDirs 开发环境没有目录选择器，无需撤销。
func (d *Dev) ReleaseDirs(func(string) bool) ([]string, error) { return nil, nil }

// ShareDir 返回开发用的共享目录。
func (d *Dev) ShareDir() string { return d.share }
