// Package engine 在进程内运行 Caddy（内核）。只导入需要的模块，不导入 modules/standard。
//
// Changed for fnSite: 去掉 fileserver/filestorage 与 caddy-dns 系模块（证书由 admin 侧
// 用 acmez 申请，Caddy 只加载现成证书文件），加上 modules/logging（访问日志写文件）。
package engine

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/caddyserver/caddy/v2"

	_ "github.com/caddyserver/caddy/v2/modules/caddyevents"
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp"
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/headers"
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/requestbody"
	_ "github.com/caddyserver/caddy/v2/modules/caddyhttp/reverseproxy"
	_ "github.com/caddyserver/caddy/v2/modules/caddytls"
	_ "github.com/caddyserver/caddy/v2/modules/logging"

	"fnsite/internal/caddycfg"
)

type CertEvent struct {
	Name       string
	Identifier string
	Renewal    bool
	Err        string // cert_failed 的错误信息
}

// 事件模块由 Caddy 实例化、拿不到 Engine，只能经包级变量转交回调。
var onCertEvent atomic.Pointer[func(CertEvent)]

func init() {
	caddy.RegisterModule(certEvents{})
}

type certEvents struct{}

func (certEvents) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  caddy.ModuleID("events.handlers." + caddycfg.EventHandlerName),
		New: func() caddy.Module { return new(certEvents) },
	}
}

// Handle 在 Caddy 的 goroutine 里调用，不能同步 caddy.Load，所以异步交给回调。
func (certEvents) Handle(_ context.Context, e caddy.Event) error {
	ev := CertEvent{Name: e.Name()}
	ev.Identifier, _ = e.Data["identifier"].(string)
	ev.Renewal, _ = e.Data["renewal"].(bool)
	if err, ok := e.Data["error"].(error); ok && err != nil {
		ev.Err = err.Error()
	}
	if f := onCertEvent.Load(); f != nil {
		go (*f)(ev)
	}
	return nil
}

func (e *Engine) OnCertEvent(f func(CertEvent)) { onCertEvent.Store(&f) }

// Engine 串行执行 caddy.Load。
type Engine struct {
	mu sync.Mutex
}

// New 把 Caddy 的数据/配置目录指到 home 下：降权后进程 HOME 可能是不可写的 /root。
func New(home string) (*Engine, error) {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	os.Setenv("HOME", home)
	os.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	return &Engine{}, nil
}

// Apply 失败时 Caddy 保持原配置；配置没变就跳过，避免打断进行中的证书申请。
func (e *Engine) Apply(cfg []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return caddy.Load(cfg, false)
}

// ApplyForce 配置没变也重新加载，用于“立即重试”申请。
func (e *Engine) ApplyForce(cfg []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return caddy.Load(cfg, true)
}

func (e *Engine) Stop() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return caddy.Stop()
}
