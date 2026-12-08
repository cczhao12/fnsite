// Package server 是管理 API 和界面的 HTTP 服务（内核部分，不依赖任何平台细节）。
package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"sitestation/internal/caddycfg"
	"sitestation/internal/engine"
	"sitestation/internal/model"
	"sitestation/internal/platform"
	"sitestation/internal/store"
	"sitestation/internal/webui"
)

// Server 的所有修改串行执行。
type Server struct {
	p       platform.Platform
	store   *store.Store
	engine  *engine.Engine
	version string
	built   string // 构建时间（UTC，RFC 3339），可能为空
	channel string // 发布渠道：商店版为 "store"，其他为空
	logs    *eventLog
	track   tracker

	mu    sync.Mutex
	state *model.State
	// loadErr 是 state 最近一次加载到 Caddy 失败的原因，成功后清空；不为 nil 时 Caddy 没有按 state 运行。
	loadErr error
	applied bool // Caddy 是否加载过任何一份配置（启动时就失败则为 false，什么都没在运行）

	reloadMu    sync.Mutex
	reloadTimer *time.Timer

	releaseMu sync.Mutex // 撤销目录授权一次只做一批

	shares shareState
}

// New 加载失败不阻止管理界面启动，错误写日志。
func New(p platform.Platform, st *store.Store, eng *engine.Engine, version, built, channel string) (*Server, error) {
	state, usedBackup, err := st.LoadState()
	if err != nil {
		return nil, err
	}
	s := &Server{p: p, store: st, engine: eng, version: version, built: built, channel: channel, state: state, logs: newEventLog(st.Path("events.jsonl"))}
	if usedBackup {
		s.logs.add(lvWarn, catService, "state.json 读取失败，已改用 state.json.bak")
	}
	eng.OnCertEvent(s.onCertEvent)
	if err := caddycfg.WriteBrowseTemplate(st.CaddyDir()); err != nil {
		s.logs.add(lvError, catService, "写入目录列表模板失败："+err.Error())
	}
	if err := s.reload(false); err != nil {
		s.logs.add(lvError, catService, "启动时加载配置失败："+err.Error())
	}
	s.pruneCerts() // 清理以前删除证书时没清掉的文件
	s.logs.add(lvInfo, catService, "服务已启动 "+version)
	return s, nil
}

func (s *Server) reload(force bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := caddycfg.Build(s.state, s.store.LoadSecret, s.store.CaddyDir())
	if err == nil {
		if force {
			err = s.engine.ApplyForce(cfg)
		} else {
			err = s.engine.Apply(cfg)
		}
	}
	s.loadErr = err
	s.applied = s.applied || err == nil
	// 签发、续期后会走到这里；共享只读证书存储，和这次配置加载成不成功无关
	s.syncShares(s.state)
	return err
}

// loadStatus 返回 Caddy 是否在运行某份配置、state 最近一次加载失败的原因及其中被占用的端口。
func (s *Server) loadStatus() (applied bool, err error, port int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadErr != nil {
		port = busyPort(s.loadErr)
	}
	return s.applied, s.loadErr, port
}

func (s *Server) onCertEvent(ev engine.CertEvent) {
	s.track.record(ev)
	what := "签发"
	if ev.Renewal {
		what = "续期"
	}
	switch ev.Name {
	case "cert_obtained":
		s.logs.add(lvInfo, catCert, fmt.Sprintf("%s 已%s", ev.Identifier, what))
		s.scheduleReload()
	case "cert_failed":
		s.logs.add(lvError, catCert, fmt.Sprintf("%s %s失败：%s", ev.Identifier, what, ev.Err))
	}
}

// scheduleReload 稍等再重载，合并接连签发的证书；序列号变了，连接策略要跟着更新。
func (s *Server) scheduleReload() {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	if s.reloadTimer != nil {
		s.reloadTimer.Stop()
	}
	s.reloadTimer = time.AfterFunc(3*time.Second, func() {
		if err := s.reload(false); err != nil {
			s.logs.add(lvError, catService, "证书更新后重新加载配置失败："+err.Error())
		}
	})
}

// 修改流程：校验 → 生成完整 Caddy JSON → caddy.Load → 成功后才写入。

type apiError struct {
	code int
	msg  string
	port int // 端口被别的程序占用时，是哪个端口（界面标在对应的那一行）
}

func (e *apiError) Error() string { return e.msg }

func badRequest(format string, a ...any) error {
	return &apiError{code: http.StatusBadRequest, msg: fmt.Sprintf(format, a...)}
}
func notFound(what string) error {
	return &apiError{code: http.StatusNotFound, msg: what + "不存在"}
}
func conflict(format string, a ...any) error {
	return &apiError{code: http.StatusConflict, msg: fmt.Sprintf(format, a...)}
}

type change struct {
	st     *model.State
	put    map[string]map[string]string
	del    []string
	logMsg string
	logCat string
}

func (s *Server) mutate(fn func(c *change) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := &change{st: s.state.Clone(), put: map[string]map[string]string{}, logCat: catConfig}
	if err := fn(c); err != nil {
		return err
	}
	secretOf := func(id string) (map[string]string, error) {
		if v, ok := c.put[id]; ok {
			return v, nil
		}
		for _, d := range c.del {
			if d == id {
				return nil, os.ErrNotExist
			}
		}
		return s.store.LoadSecret(id)
	}
	cfg, err := caddycfg.Build(c.st, secretOf, s.store.CaddyDir())
	if err != nil {
		return badRequest("%s", err.Error())
	}
	if err := s.engine.Apply(cfg); err != nil {
		if port := busyPort(err); port > 0 {
			return &apiError{code: http.StatusUnprocessableEntity, msg: fmt.Sprintf("端口 %d 被别的程序占用了", port), port: port}
		}
		return &apiError{code: http.StatusUnprocessableEntity, msg: "配置没有生效，原配置继续运行：" + err.Error()}
	}
	for id, v := range c.put {
		if err := s.store.SaveSecret(id, v); err != nil {
			return fmt.Errorf("保存机密失败：%w", err)
		}
	}
	if err := s.store.SaveState(c.st); err != nil {
		return fmt.Errorf("保存配置失败：%w", err)
	}
	for _, id := range c.del {
		if err := s.store.DeleteSecret(id); err != nil {
			log.Printf("删除机密 %s 失败：%v", id, err)
		}
	}
	old := s.state
	s.state = c.st
	s.loadErr, s.applied = nil, true
	s.releaseDirs(old, c.st)
	s.syncShares(c.st)
	if c.logMsg != "" {
		s.logs.add(lvInfo, c.logCat, c.logMsg)
	}
	return nil
}

// busyPort 从 Caddy 的加载错误里找出被占用的端口（listen tcp :443: bind: address already in use）。
func busyPort(err error) int {
	msg := err.Error()
	i := strings.Index(msg, "listen tcp ")
	if i < 0 || !strings.Contains(msg, "address already in use") {
		return 0
	}
	f := strings.Fields(msg[i+len("listen tcp "):])
	if len(f) == 0 {
		return 0
	}
	addr := strings.TrimSuffix(f[0], ":")
	port, _ := strconv.Atoi(addr[strings.LastIndex(addr, ":")+1:])
	return port
}

// pruneCerts 删除已删除证书的存储文件，否则同名新证书会直接用旧文件不重新签发；和修改串行，免得删掉新建中的。
func (s *Server) pruneCerts() {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed, err := caddycfg.PruneStorage(s.state, s.store.CaddyDir())
	for _, k := range removed {
		log.Printf("已删除不再使用的证书文件：%s", k)
	}
	if err != nil {
		s.logs.add(lvWarn, catCert, "清理证书文件失败："+err.Error())
	}
}

// releaseDirs 在后台撤销不再有站点使用的目录授权，失败只记日志。
func (s *Server) releaseDirs(old, cur *model.State) {
	dirs := func(st *model.State) map[string]bool {
		m := map[string]bool{}
		for _, site := range st.Sites {
			if site.Kind == model.KindDir && site.Dir != "" {
				m[site.Dir] = true
			}
		}
		return m
	}
	now := dirs(cur)
	gone := false
	for d := range dirs(old) {
		gone = gone || !now[d]
	}
	if !gone {
		return
	}
	go func() {
		s.releaseMu.Lock()
		defer s.releaseMu.Unlock()
		// 按执行时最新的站点判断。授权 g 也覆盖它下面的子目录：还有站点用 g 或 g 下面的目录时都不撤销
		latest := dirs(s.current())
		inUse := func(g string) bool {
			for d := range latest {
				if d == g || strings.HasPrefix(d, strings.TrimSuffix(g, "/")+"/") {
					return true
				}
			}
			return false
		}
		done, err := s.p.ReleaseDirs(inUse)
		for _, d := range done {
			log.Printf("目录不再使用，已撤销授权：%s", d)
		}
		if err != nil {
			s.logs.add(lvWarn, catConfig, "撤销目录授权失败："+err.Error())
		}
	}()
}

func newID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Server) Run(ctx context.Context) error {
	ln, err := s.p.Listen()
	if err != nil {
		return err
	}
	base := s.p.BasePath()
	mux := http.NewServeMux()
	s.routes(mux, base+"/api")
	mux.Handle(base+"/", http.StripPrefix(base, http.FileServerFS(webui.FS())))
	mux.HandleFunc("GET "+base, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, base+"/", http.StatusMovedPermanently)
	})

	srv := &http.Server{Handler: s.guard(mux), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := srv.Shutdown(shutdownCtx)
		s.engine.Stop()
		return err
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

type ctxKey struct{}

func userOf(r *http.Request) platform.User {
	u, _ := r.Context().Value(ctxKey{}).(platform.User)
	return u
}

// guard：所有请求必须有平台给出的用户身份，而且是管理员；修改类请求还要通过同源检查。
// 只给管理员用：能用站点管理就能代理任意服务、看 DNS 密钥、导出私钥，不做多用户（见设计文档 7.2）。
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := s.p.Identify(r)
		if err != nil {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		if !u.Admin {
			http.Error(w, "只有管理员可以使用站点管理", http.StatusForbidden)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if !sameOrigin(r) {
				http.Error(w, "请求来源与本机不一致", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	})
}

// sameOrigin：有 Sec-Fetch-Site 时以它为准；HTTP 下浏览器不发，改比 Origin 或 Referer 与 Host 的主机名。
// 只比主机名不比端口，因为统一网关会去掉 Host 里的端口。两者都没有时拒绝。
func sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin"
	}
	src := r.Header.Get("Origin")
	if src == "" || src == "null" {
		src = r.Header.Get("Referer")
	}
	if src == "" {
		return false
	}
	u, err := url.Parse(src)
	if err != nil || u.Hostname() == "" {
		return false
	}
	return strings.EqualFold(u.Hostname(), hostname(r.Host))
}

func hostname(hostport string) string {
	if u, err := url.Parse("//" + hostport); err == nil {
		return u.Hostname()
	}
	return hostport
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		body := map[string]any{"error": ae.msg}
		if ae.port > 0 {
			body["port"] = ae.port
		}
		writeJSON(w, ae.code, body)
		return
	}
	log.Printf("内部错误：%v", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		return badRequest("请求格式错误：%v", err)
	}
	return nil
}
