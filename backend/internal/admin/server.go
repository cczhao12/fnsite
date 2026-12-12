// Package admin 是控制面：在 app.sock 上提供管理 API 与内嵌 UI。
//
// 它持有全部敏感信息（DNS 凭据、ACME 账户密钥），并把「正在生效的配置」交给 core 进程；
// 任何一次变更都是「写状态 → 通知 core 重载 → 失败则回滚」的闭环。
package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"fnsite/internal/acme"
	"fnsite/internal/core"
	"fnsite/internal/model"
	"fnsite/internal/platform"
	"fnsite/internal/secret"
	"fnsite/internal/store"
)

// CoreClient 是管理面对数据面的最小依赖（接口化便于单测替身）。
type CoreClient interface {
	Reload() error
	Status() (core.Response, error)
}

// Config 是控制面的依赖。
type Config struct {
	Store   *store.Store
	Secrets *secret.Manager
	// NewACME 按当前设置的邮箱/测试环境构造签发器（设置变更后立即生效，不必重启）。
	NewACME func(email string, staging bool) (*acme.Manager, error)
	Plat    platform.Platform
	Core    CoreClient
	UI      fs.FS
	Version string
}

// Server 是控制面 HTTP 服务。
type Server struct {
	cfg    Config
	mux    *http.ServeMux
	events *EventLog

	mu     sync.Mutex        // 串行化状态变更，避免并发写坏 state
	certMu sync.Mutex        // 串行化证书签发（避免同时向 CA 下多单）
	jobs   map[string]string // certID -> 进行中的阶段说明
	jobsMu sync.Mutex

	agent      agentRuntime // 本机 agent 通道（token + 回环监听）
	issueMu    sync.Mutex   // 保护 issueTimes
	issueTimes []time.Time  // agent 提交签发的时间戳，用于每小时限流
}

// New 构造控制面服务。
func New(cfg Config) (*Server, error) {
	if cfg.Store == nil || cfg.Secrets == nil || cfg.NewACME == nil || cfg.Plat == nil {
		return nil, errors.New("admin: 缺少必要依赖")
	}
	ev, err := OpenEventLog(cfg.Store.LogsDir())
	if err != nil {
		return nil, err
	}
	s := &Server{cfg: cfg, events: ev, jobs: map[string]string{}}
	// 保存时若抹掉「应用从未加载过」的条目（典型：运行期间被手工注入到 state.json 的
	// localhost 站点），留下事件告警而不是静默丢弃——出过整条链路静默下线的事故。
	cfg.Store.OnDiscard = func(removed []string) {
		ev.Add(Event{Actor: "system", Action: "state.discard",
			Target: "state.json", Detail: strings.Join(removed, "；"), Result: "warn"})
		fmt.Fprintf(os.Stderr, "[fnsite] 警告：本次保存抹掉了 state.json 中应用未加载过的条目：%s\n",
			strings.Join(removed, "；"))
	}
	s.routes()
	return s, nil
}

// Handler 返回可挂到 app.sock 上的处理器（已处理网关前缀、鉴权、SPA 回退）。
func (s *Server) Handler() http.Handler {
	base := s.cfg.Plat.BasePath()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if base != "" {
			if !strings.HasPrefix(r.URL.Path, base) {
				http.NotFound(w, r)
				return
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = strings.TrimPrefix(r.URL.Path, base)
			if r2.URL.Path == "" {
				r2.URL.Path = "/"
			}
			r = r2
		}
		s.serve(w, r)
	})
	return h
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		// 管理 API：必须经飞牛网关（有可信身份头）
		user, err := s.cfg.Plat.Identify(r)
		if err != nil {
			writeErr(w, http.StatusForbidden, "未经过飞牛统一网关，拒绝访问")
			return
		}
		// 非管理员只能读
		if !user.Admin && r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeErr(w, http.StatusForbidden, "当前 fnOS 用户没有管理员权限，只能查看")
			return
		}
		r = r.WithContext(withUser(r.Context(), user))
		s.mux.ServeHTTP(w, r)
		return
	}
	s.serveUI(w, r)
}

func (s *Server) serveUI(w http.ResponseWriter, r *http.Request) {
	ui := s.cfg.UI
	if ui == nil {
		writeErr(w, http.StatusServiceUnavailable, "前端资源未构建")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	if st, err := fs.Stat(ui, path); err == nil && !st.IsDir() {
		// 静态资源带强缓存（文件名含 hash 时不至于过期）
		if strings.HasPrefix(path, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		http.ServeFileFS(w, r, ui, path)
		return
	}
	// SPA 回退
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFileFS(w, r, ui, "index.html")
}

func (s *Server) routes() {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/v1/ping", s.handlePing)
	m.HandleFunc("GET /api/v1/overview", s.handleOverview)
	m.HandleFunc("GET /api/v1/state", s.handleState)
	m.HandleFunc("GET /api/v1/providers", s.handleProviders)

	m.HandleFunc("GET /api/v1/sites", s.handleSitesList)
	m.HandleFunc("POST /api/v1/sites", s.handleSiteCreate)
	m.HandleFunc("PUT /api/v1/sites/by-host/{host}", s.handleSiteUpsertByHost)
	m.HandleFunc("PUT /api/v1/sites/{id}", s.handleSiteUpdate)
	m.HandleFunc("DELETE /api/v1/sites/{id}", s.handleSiteDelete)
	m.HandleFunc("POST /api/v1/sites/{id}/toggle", s.handleSiteToggle)
	m.HandleFunc("POST /api/v1/sites/{id}/probe", s.handleSiteProbe)

	m.HandleFunc("GET /api/v1/credentials", s.handleCredList)
	m.HandleFunc("POST /api/v1/credentials", s.handleCredCreate)
	m.HandleFunc("PUT /api/v1/credentials/{id}", s.handleCredUpdate)
	m.HandleFunc("DELETE /api/v1/credentials/{id}", s.handleCredDelete)
	m.HandleFunc("POST /api/v1/credentials/{id}/test", s.handleCredTest)

	m.HandleFunc("GET /api/v1/certificates", s.handleCertList)
	m.HandleFunc("POST /api/v1/certificates", s.handleCertIssue)
	m.HandleFunc("POST /api/v1/certificates/import", s.handleCertImport)
	m.HandleFunc("POST /api/v1/certificates/selfsigned", s.handleCertSelfSigned)
	m.HandleFunc("POST /api/v1/certificates/{id}/retry", s.handleCertRetry)
	m.HandleFunc("DELETE /api/v1/certificates/{id}", s.handleCertDelete)
	m.HandleFunc("GET /api/v1/certificates/{id}/export", s.handleCertExport)
	m.HandleFunc("GET /api/v1/selfca.pem", s.handleSelfCA)

	m.HandleFunc("GET /api/v1/snapshots", s.handleSnapshotList)
	m.HandleFunc("POST /api/v1/snapshots/{id}/restore", s.handleSnapshotRestore)

	m.HandleFunc("GET /api/v1/logs/access", s.handleAccessLog)
	m.HandleFunc("GET /api/v1/logs/events", s.handleEventLog)
	m.HandleFunc("POST /api/v1/logs/clear", s.handleLogsClear)

	m.HandleFunc("PUT /api/v1/settings", s.handleSettingsUpdate)
	m.HandleFunc("GET /api/v1/agent", s.handleAgentState)
	m.HandleFunc("POST /api/v1/agent/rotate", s.handleAgentRotate)
	m.HandleFunc("GET /api/v1/clientconfig", s.handleClientConfig)

	s.mux = m
}

// ---- 通用工具 ----

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

// readJSON 严格解码：出现不认识的字段直接报错。
//
// 真实踩过：把 api_token 平铺在顶层（而不是放进 fields）时，普通解码会静默忽略，
// 结果存了一份空凭据，直到签发才报错。这里让错误在保存那一刻就暴露。
func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		if strings.Contains(err.Error(), "unknown field") {
			hint := "请检查字段名是否拼写正确"
			if strings.Contains(r.URL.Path, "/credentials") {
				hint = `DNS 凭据字段要放在 fields 里，例如 {"provider":"cloudflare","fields":{"api_token":"..."}}`
			} else if strings.Contains(r.URL.Path, "/sites") {
				hint = "站点字段见 GET /api/v1/state；上游地址写在 upstreams[].url，跳转端口是 http_port（数值，0 表示不跳转）"
			}
			return fmt.Errorf("请求里有无法识别的字段（%v）。%s", err, hint)
		}
		return fmt.Errorf("请求体不是合法 JSON：%w", err)
	}
	return nil
}

type ctxKeyUser struct{}

func withUser(ctx context.Context, u platform.User) context.Context {
	return context.WithValue(ctx, ctxKeyUser{}, u)
}

func userOf(ctx context.Context) platform.User {
	if u, ok := ctx.Value(ctxKeyUser{}).(platform.User); ok {
		return u
	}
	return platform.User{}
}

// mutateQuiet 与 mutate 相同，但不留快照：只用于 last_test、进度这类运行时字段
// （它们不影响生成的 Caddy 配置，没必要占一份历史版本）。
func (s *Server) mutateQuiet(actor, note string, fn func(st *model.State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if actor == "" {
		actor = "unknown"
	}
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		return err
	}
	if err := fn(st); err != nil {
		return err
	}
	return s.cfg.Store.SaveQuiet(st, note, actor)
}

// mutate 是「改状态 → 落盘 → 通知 core → 失败回滚」的唯一入口。
func (s *Server) mutate(actor, note string, fn func(st *model.State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if actor == "" {
		actor = "unknown"
	}
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		return err
	}
	if err := fn(st); err != nil {
		return err
	}
	if err := s.cfg.Store.Save(st, note, actor); err != nil {
		return err
	}
	if err := s.cfg.Core.Reload(); err != nil {
		if _, rbErr := s.cfg.Store.RollbackLast(actor); rbErr != nil {
			return fmt.Errorf("%w（且自动回滚失败：%v，请到「历史版本」手动回滚）", err, rbErr)
		}
		if err2 := s.cfg.Core.Reload(); err2 != nil {
			return fmt.Errorf("配置被转发进程拒绝，已回滚到上一版本，但重载旧配置也失败：%v", err2)
		}
		return fmt.Errorf("配置被转发进程拒绝，已自动回滚：%w", err)
	}
	return nil
}

// nextID 生成短随机 ID（与上游风格一致，便于人工核对）。
func nextID() string {
	return fmt.Sprintf("%x", time.Now().UnixNano()&0xFFFFFFFFFFFF)
}
