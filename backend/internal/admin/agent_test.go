package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"fnsite/internal/acme"
	"fnsite/internal/core"
	"fnsite/internal/model"
	"fnsite/internal/platform/dev"
	"fnsite/internal/secret"
	"fnsite/internal/store"
)

type fakeCore struct {
	reloads int
	err     error
}

func (f *fakeCore) Reload() error { f.reloads++; return f.err }
func (f *fakeCore) Status() (core.Response, error) {
	return core.Response{OK: true}, nil
}

func newTestServer(t *testing.T) (*Server, *store.Store, *fakeCore) {
	t.Helper()
	dir := t.TempDir()
	sec, err := secret.New(filepath.Join(dir, "secrets"))
	if err != nil {
		t.Fatalf("secret.New: %v", err)
	}
	st, err := store.New(dir, sec)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	plat, err := dev.New("127.0.0.1:0", dir)
	if err != nil {
		t.Fatalf("dev.New: %v", err)
	}
	fc := &fakeCore{}
	srv, err := New(Config{
		Store: st, Secrets: sec, Plat: plat, Core: fc, Version: "test",
		NewACME: func(email string, staging bool) (*acme.Manager, error) {
			return acme.New(acme.Options{CertRoot: st.CertsDir(), Secrets: sec})
		},
	})
	if err != nil {
		t.Fatalf("admin.New: %v", err)
	}
	return srv, st, fc
}

func doAgent(srv *Server, token, method, path, body string) *httptest.ResponseRecorder {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.Header.Set("X-Agent-Name", "test-bot")
	w := httptest.NewRecorder()
	srv.agentHandler().ServeHTTP(w, r)
	return w
}

func TestAgentRequiresToken(t *testing.T) {
	srv, _, _ := newTestServer(t)
	if w := doAgent(srv, "", "GET", "/api/v1/ping", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("无 token 应 401，实际 %d", w.Code)
	}
	if w := doAgent(srv, "fns_wrong", "GET", "/api/v1/ping", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("错误 token 应 401，实际 %d", w.Code)
	}
	token, err := srv.RotateAgentToken()
	if err != nil {
		t.Fatalf("RotateAgentToken: %v", err)
	}
	if w := doAgent(srv, token, "GET", "/api/v1/ping", ""); w.Code != http.StatusOK {
		t.Fatalf("正确 token 应 200，实际 %d：%s", w.Code, w.Body.String())
	}
}

func TestAgentCannotExportPrivateKey(t *testing.T) {
	srv, _, _ := newTestServer(t)
	token, _ := srv.RotateAgentToken()
	w := doAgent(srv, token, "GET", "/api/v1/certificates/x/export", "")
	if w.Code != http.StatusForbidden {
		t.Fatalf("导出私钥应 403，实际 %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "私钥") {
		t.Fatalf("拒绝原因应说明是私钥，实际：%s", w.Body.String())
	}
}

func TestAgentUpsertByHostIsIdempotent(t *testing.T) {
	srv, st, fc := newTestServer(t)
	token, _ := srv.RotateAgentToken()

	body := `{"name":"内网服务","enabled":true,"host":"vv.example.com","port":8443,
	          "upstreams":[{"url":"http://127.0.0.1:8000","weight":1}],"tls":{"mode":"auto","cert_id":""}}`

	w := doAgent(srv, token, "PUT", "/api/v1/sites/by-host/vv.example.com", body)
	if w.Code != http.StatusOK {
		t.Fatalf("首次 upsert 应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	var first struct {
		Site    model.Site `json:"site"`
		Created bool       `json:"created"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &first); err != nil {
		t.Fatalf("解析响应: %v", err)
	}
	if !first.Created {
		t.Fatal("首次应为 created=true")
	}

	// 再 apply 一次（改端口），应更新同一条记录而不是新建
	body2 := strings.Replace(body, "8443", "9443", 1)
	w = doAgent(srv, token, "PUT", "/api/v1/sites/by-host/vv.example.com", body2)
	if w.Code != http.StatusOK {
		t.Fatalf("二次 upsert 应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	var second struct {
		Site    model.Site `json:"site"`
		Created bool       `json:"created"`
	}
	json.Unmarshal(w.Body.Bytes(), &second)
	if second.Created {
		t.Fatal("二次应为 created=false")
	}
	if second.Site.ID != first.Site.ID {
		t.Fatalf("应复用同一条记录，id 从 %s 变成 %s", first.Site.ID, second.Site.ID)
	}

	state, _, _ := st.Load()
	if len(state.Sites) != 1 {
		t.Fatalf("应只有 1 个站点，实际 %d", len(state.Sites))
	}
	if state.Sites[0].Port != 9443 {
		t.Fatalf("端口应被更新为 9443，实际 %d", state.Sites[0].Port)
	}
	if fc.reloads != 2 {
		t.Fatalf("每次落盘都应触发重载，实际 %d 次", fc.reloads)
	}
}

func TestAgentDryRunDoesNotPersist(t *testing.T) {
	srv, st, fc := newTestServer(t)
	token, _ := srv.RotateAgentToken()

	body := `{"name":"x","enabled":true,"host":"dry.example.com","port":8443,
	          "upstreams":[{"url":"http://127.0.0.1:8000","weight":1}],"tls":{"mode":"auto","cert_id":""}}`
	w := doAgent(srv, token, "PUT", "/api/v1/sites/by-host/dry.example.com?dry_run=1", body)
	if w.Code != http.StatusOK {
		t.Fatalf("dry_run 应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["dry_run"] != true {
		t.Fatal("响应应标记 dry_run=true")
	}
	if cfg, _ := resp["config"].(string); !strings.Contains(cfg, "dry.example.com") {
		t.Fatal("dry_run 应返回生成后的配置内容")
	}
	state, _, _ := st.Load()
	if len(state.Sites) != 0 {
		t.Fatalf("dry_run 不能落盘，实际有 %d 个站点", len(state.Sites))
	}
	if fc.reloads != 0 {
		t.Fatalf("dry_run 不应触发重载，实际 %d 次", fc.reloads)
	}
}

func TestAgentDryRunRejectsInvalidSite(t *testing.T) {
	srv, _, _ := newTestServer(t)
	token, _ := srv.RotateAgentToken()
	// 上游缺协议，模型校验应挡住
	body := `{"name":"x","enabled":true,"host":"bad.example.com","port":8443,
	          "upstreams":[{"url":"127.0.0.1:8000","weight":1}]}`
	w := doAgent(srv, token, "PUT", "/api/v1/sites/by-host/bad.example.com?dry_run=1", body)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("非法站点应 400，实际 %d：%s", w.Code, w.Body.String())
	}
}

func TestAgentIssueRateLimit(t *testing.T) {
	srv, st, _ := newTestServer(t)
	state, _, _ := st.Load()
	state.Settings.AgentIssuePerHour = 2
	if err := st.Save(state, "", "test"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	state, _, _ = st.Load()
	if !srv.allowIssueByAgent(state) {
		t.Fatal("第 1 次应放行")
	}
	if !srv.allowIssueByAgent(state) {
		t.Fatal("第 2 次应放行")
	}
	if srv.allowIssueByAgent(state) {
		t.Fatal("第 3 次应被限流")
	}
}

func TestEnablingAgentBootstrapTokenOnce(t *testing.T) {
	srv, _, _ := newTestServer(t)
	body := `{"acme_email":"a@b.com","renew_days":30,"log_keep_days":14,"publish_share":false,
	          "agent_api":true,"agent_port":18790,"agent_issue_per_hour":5,
	          "notify":{"webhook":"","bark":"","telegram":"","on_renew":false,"on_fail":true}}`
	r := httptest.NewRequest("PUT", "/api/v1/settings", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("保存设置应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	json.Unmarshal(w.Body.Bytes(), &resp)
	token, _ := resp["agent_token"].(string)
	if !strings.HasPrefix(token, "fns_") {
		t.Fatalf("首次开启应返回一次性 token，实际 %v", resp["agent_token"])
	}
	if !srv.tokenValid(token) {
		t.Fatal("返回的 token 应当可用")
	}
	// 再开一次不应再给明文
	r2 := httptest.NewRequest("PUT", "/api/v1/settings", strings.NewReader(body))
	r2.Header.Set("Content-Type", "application/json")
	w2 := httptest.NewRecorder()
	srv.mux.ServeHTTP(w2, r2)
	var resp2 map[string]any
	json.Unmarshal(w2.Body.Bytes(), &resp2)
	if _, ok := resp2["agent_token"]; ok {
		t.Fatal("token 已存在时不应再次返回明文")
	}
}
