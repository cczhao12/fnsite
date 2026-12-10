package admin

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"fnsite/internal/model"
	"fnsite/internal/platform"
	"fnsite/internal/secret"
)

// agentTokenBlob 是 token 在密钥库里的名字（与 DNS 凭据同一套加密存储）。
const agentTokenBlob = "agent-token"

// AgentState 是给 UI 看的 agent 通道状态。
type AgentState struct {
	Enabled     bool   `json:"enabled"`
	Port        int    `json:"port"`
	Running     bool   `json:"running"`
	TokenMasked string `json:"token_masked"`
	ListenAddr  string `json:"listen_addr"`
	LastError   string `json:"last_error,omitempty"`
}

// agentRuntime 管监听的生命周期（设置改动后立刻生效，不需要重启应用）。
type agentRuntime struct {
	mu      sync.Mutex
	ln      net.Listener
	srv     *http.Server
	addr    string
	lastErr string
}

// AgentState 返回当前状态。
func (s *Server) AgentState() AgentState {
	st, _, err := s.cfg.Store.Load()
	enabled, port := false, 0
	if err == nil {
		enabled, port = st.Settings.AgentAPI, st.Settings.AgentPort
	}
	out := AgentState{Enabled: enabled, Port: port}
	s.agent.mu.Lock()
	out.Running = s.agent.ln != nil
	out.ListenAddr = s.agent.addr
	out.LastError = s.agent.lastErr
	s.agent.mu.Unlock()

	if raw, ok, _ := s.cfg.Secrets.GetBlob(agentTokenBlob); ok {
		out.TokenMasked = secret.Mask(string(raw))
	}
	return out
}

// AgentReconcile 让监听与设置对齐：开启则监听，关闭则停掉，端口变了则重开。
func (s *Server) AgentReconcile(ctx context.Context) {
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		return
	}
	want := st.Settings.AgentAPI
	addr := fmt.Sprintf("127.0.0.1:%d", st.Settings.AgentPort)

	s.agent.mu.Lock()
	defer s.agent.mu.Unlock()
	if !want {
		s.stopAgentLocked()
		s.agent.lastErr = ""
		return
	}
	if s.agent.ln != nil && s.agent.addr == addr {
		return
	}
	s.stopAgentLocked()

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		s.agent.lastErr = fmt.Sprintf("监听 %s 失败：%v", addr, err)
		fmt.Fprintln(os.Stderr, "[fnsite] "+s.agent.lastErr)
		return
	}
	srv := &http.Server{
		Handler:           s.agentHandler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	s.agent.ln, s.agent.srv, s.agent.addr = ln, srv, addr
	s.agent.lastErr = ""
	fmt.Fprintf(os.Stderr, "[fnsite] agent 接口已监听 %s（仅本机，需 Bearer token）\n", addr)

	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			s.agent.mu.Lock()
			s.agent.lastErr = err.Error()
			s.agent.ln, s.agent.srv = nil, nil
			s.agent.mu.Unlock()
		}
	}()
}

func (s *Server) stopAgentLocked() {
	if s.agent.srv != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = s.agent.srv.Shutdown(shutCtx)
		cancel()
	}
	if s.agent.ln != nil {
		_ = s.agent.ln.Close()
	}
	s.agent.ln, s.agent.srv, s.agent.addr = nil, nil, ""
}

// StopAgent 在进程退出时调用。
func (s *Server) StopAgent() {
	s.agent.mu.Lock()
	defer s.agent.mu.Unlock()
	s.stopAgentLocked()
}

// agentHandler 是独立监听上的处理器：只认 Bearer token，不走飞牛网关身份。
func (s *Server) agentHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r)
		if token == "" {
			writeErr(w, http.StatusUnauthorized, "缺少 Authorization: Bearer <token>")
			return
		}
		if !s.tokenValid(token) {
			writeErr(w, http.StatusUnauthorized, "token 不正确（在「设置 → 本机 agent 接口」里重新生成）")
			return
		}
		if why := agentForbidden(r); why != "" {
			s.events.Add(Event{Actor: "agent", Action: "agent.denied", Target: r.URL.Path, Detail: why, Result: "error"})
			writeErr(w, http.StatusForbidden, why)
			return
		}
		name := agentName(r)
		ctx := withUser(r.Context(), platform.User{ID: "agent", Name: "agent:" + name, Admin: true, Agent: true})
		s.mux.ServeHTTP(w, r.WithContext(ctx))
	})
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) < 8 || !strings.EqualFold(h[:7], "bearer ") {
		return ""
	}
	return strings.TrimSpace(h[7:])
}

func (s *Server) tokenValid(token string) bool {
	raw, ok, err := s.cfg.Secrets.GetBlob(agentTokenBlob)
	if err != nil || !ok {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), raw) == 1
}

// agentName 从 X-Agent-Name 取个自报名字，仅用于审计展示。
func agentName(r *http.Request) string {
	n := strings.TrimSpace(r.Header.Get("X-Agent-Name"))
	if n == "" {
		return "unnamed"
	}
	if len(n) > 64 {
		n = n[:64]
	}
	var b strings.Builder
	for _, c := range n {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteRune(c)
		}
	}
	if b.Len() == 0 {
		return "unnamed"
	}
	return b.String()
}

// agentForbidden 返回拒绝原因；空串表示允许。
//
// 原则：agent 能改"配置"，但不能把"秘密"读走。
func agentForbidden(r *http.Request) string {
	p := r.URL.Path
	if strings.Contains(p, "/certificates/") && strings.HasSuffix(p, "/export") {
		return "agent 通道不允许导出证书私钥，请在界面里手动导出"
	}
	return ""
}

// IssueLimiter 限制 agent 每小时能提交多少次证书申请（LE 有周限额，别被脚本刷爆）。
func (s *Server) allowIssueByAgent(st *model.State) bool {
	limit := st.Settings.AgentIssuePerHour
	if limit < 0 {
		return true
	}
	if limit == 0 {
		limit = 5
	}
	s.issueMu.Lock()
	defer s.issueMu.Unlock()
	cutoff := time.Now().Add(-time.Hour)
	kept := s.issueTimes[:0]
	for _, t := range s.issueTimes {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	s.issueTimes = kept
	if len(s.issueTimes) >= limit {
		return false
	}
	s.issueTimes = append(s.issueTimes, time.Now())
	return true
}

// RotateAgentToken 生成新 token，返回明文（只回这一次）。
func (s *Server) RotateAgentToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成 token 失败：%w", err)
	}
	token := "fns_" + base64.RawURLEncoding.EncodeToString(buf)
	if err := s.cfg.Secrets.PutBlob(agentTokenBlob, []byte(token)); err != nil {
		return "", fmt.Errorf("保存 token 失败：%w", err)
	}
	return token, nil
}

// ensureAgentToken 在开启开关但还没有 token 时自动生成一个（不返回明文）。
func (s *Server) ensureAgentToken() {
	if _, ok, _ := s.cfg.Secrets.GetBlob(agentTokenBlob); ok {
		return
	}
	if _, err := s.RotateAgentToken(); err != nil {
		fmt.Fprintln(os.Stderr, "[fnsite] 初始化 agent token 失败："+err.Error())
	}
}

// handleAgentState 返回通道状态（token 只给掩码）。
func (s *Server) handleAgentState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.AgentState())
}

// handleAgentRotate 重新生成 token，明文只回这一次。
func (s *Server) handleAgentRotate(w http.ResponseWriter, r *http.Request) {
	token, err := s.RotateAgentToken()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	actor := userOf(r.Context()).Name
	s.events.Add(Event{Actor: actor, Action: "agent.token_rotate", Result: "ok"})
	writeJSON(w, http.StatusOK, map[string]any{
		"token":   token,
		"masked":  secret.Mask(token),
		"warning": "这串 token 只显示这一次，请立刻保存；旧 token 已失效",
		"state":   s.AgentState(),
	})
}
