package admin

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"fnsite/internal/acme"
	"fnsite/internal/model"
	"fnsite/internal/secret"
)

// ---- 基础信息 ----

func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"app": "fnsite", "version": s.cfg.Version, "time": time.Now().UTC(),
	})
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	st, usedBackup, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	coreResp, coreErr := s.cfg.Core.Status()
	pending := []string{}
	now := time.Now()

	sites := make([]map[string]any, 0, len(st.Sites))
	for _, site := range st.Sites {
		certOK := false
		var certName string
		var expiresIn int
		for _, c := range st.Certificates {
			if c.Status != model.CertValid {
				continue
			}
			covered := false
			for _, n := range c.Names {
				if model.Covers(n, site.Host) >= 0 {
					covered = true
					break
				}
			}
			if !covered {
				continue
			}
			if site.TLS.Mode == "pinned" && site.TLS.CertID != "" && c.ID != site.TLS.CertID {
				continue
			}
			certOK = true
			certName = c.Name
			expiresIn = int(c.NotAfter.Sub(now).Hours() / 24)
			break
		}
		if site.Enabled && !certOK {
			pending = append(pending, fmt.Sprintf("站点 %s 没有可用证书，客户端会报证书错误", site.Host))
		}
		sites = append(sites, map[string]any{
			"id": site.ID, "name": site.Name, "host": site.Host, "port": site.Port,
			"enabled": site.Enabled, "cert_ok": certOK, "cert_name": certName,
			"expires_in": expiresIn, "upstreams": site.Upstreams,
		})
	}
	certs := make([]map[string]any, 0, len(st.Certificates))
	for _, c := range st.Certificates {
		days := int(c.NotAfter.Sub(now).Hours() / 24)
		if c.Status == model.CertValid {
			if days < 0 {
				pending = append(pending, fmt.Sprintf("证书 %s 已过期", c.Name))
			} else if days <= 7 {
				pending = append(pending, fmt.Sprintf("证书 %s 仅剩 %d 天", c.Name, days))
			} else if days <= st.Settings.RenewDays {
				pending = append(pending, fmt.Sprintf("证书 %s 将在 %d 天后到期，等待自动续期", c.Name, days))
			}
		} else if c.Status == model.CertError {
			pending = append(pending, fmt.Sprintf("证书 %s 签发/续期失败：%s", c.Name, c.LastError))
		}
		certs = append(certs, map[string]any{
			"id": c.ID, "name": c.Name, "source": c.Source, "status": c.Status,
			"names": c.Names, "not_after": c.NotAfter, "days_left": days,
			"san_ok": c.SANOK, "last_error": c.LastError,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":        s.cfg.Version,
		"core_ok":        coreErr == nil && coreResp.OK,
		"core_error":     errString(coreErr),
		"listen":         coreResp.Listen,
		"state_restored": usedBackup,
		"settings":       st.Settings,
		"sites":          sites,
		"certificates":   certs,
		"pending":        pending,
		"now":            now.UTC(),
	})
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// 凭据只回显元信息，绝不回显明文
	creds := make([]map[string]any, 0, len(st.Credentials))
	for _, c := range st.Credentials {
		masked := map[string]string{}
		if fields, err := s.cfg.Secrets.GetCredential(c.ID); err == nil {
			for k, v := range fields {
				masked[k] = secret.Mask(v)
			}
		}
		creds = append(creds, map[string]any{
			"id": c.ID, "name": c.Name, "provider": c.Provider,
			"last_test": c.LastTest, "masked": masked,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":     st.Settings,
		"credentials":  creds,
		"sites":        st.Sites,
		"certificates": st.Certificates,
	})
}

func (s *Server) handleProviders(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"providers": acme.Providers()})
}

// ---- 站点 ----

func (s *Server) handleSitesList(w http.ResponseWriter, r *http.Request) {
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sites": st.Sites})
}

func (s *Server) handleSiteCreate(w http.ResponseWriter, r *http.Request) {
	var site model.Site
	if err := readJSON(r, &site); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	site.ID = nextID()
	now := time.Now().UTC()
	site.CreatedAt, site.UpdatedAt = now, now
	actor := userOf(r.Context()).Name

	if err := s.mutate(actor, "新建站点 "+site.Name, func(st *model.State) error {
		for _, x := range st.Sites {
			if strings.EqualFold(x.Host, site.Host) && x.Port == site.Port {
				return fmt.Errorf("已有站点使用 %s:%d", site.Host, site.Port)
			}
		}
		if err := s.checkPortFree(st, site.Port, ""); err != nil {
			return err
		}
		if site.HTTPPort > 0 {
			if err := s.checkPortFree(st, site.HTTPPort, ""); err != nil {
				return err
			}
		}
		st.Sites = append(st.Sites, site)
		return nil
	}); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.events.Add(Event{Actor: actor, Action: "site.create", Target: site.Host, Result: "ok"})
	writeJSON(w, http.StatusOK, map[string]any{"site": site})
}

func (s *Server) handleSiteUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var patch model.Site
	if err := readJSON(r, &patch); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	actor := userOf(r.Context()).Name
	var saved model.Site
	if err := s.mutate(actor, "修改站点 "+patch.Name, func(st *model.State) error {
		cur, idx := st.FindSite(id)
		if cur == nil {
			return errors.New("站点不存在")
		}
		oldPort := cur.Port
		patch.ID = cur.ID
		patch.CreatedAt = cur.CreatedAt
		patch.UpdatedAt = time.Now().UTC()
		for _, x := range st.Sites {
			if x.ID != id && strings.EqualFold(x.Host, patch.Host) && x.Port == patch.Port {
				return fmt.Errorf("已有站点使用 %s:%d", patch.Host, patch.Port)
			}
		}
		if patch.Port != oldPort {
			if err := s.checkPortFree(st, patch.Port, id); err != nil {
				return err
			}
		}
		if patch.HTTPPort > 0 {
			if err := s.checkPortFree(st, patch.HTTPPort, id); err != nil {
				return err
			}
		}
		st.Sites[idx] = patch
		saved = patch
		return nil
	}); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.events.Add(Event{Actor: actor, Action: "site.update", Target: saved.Host, Result: "ok"})
	writeJSON(w, http.StatusOK, map[string]any{"site": saved})
}

func (s *Server) handleSiteDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	actor := userOf(r.Context()).Name
	var host string
	if err := s.mutate(actor, "删除站点", func(st *model.State) error {
		_, idx := st.FindSite(id)
		if idx < 0 {
			return errors.New("站点不存在")
		}
		host = st.Sites[idx].Host
		st.Sites = append(st.Sites[:idx], st.Sites[idx+1:]...)
		return nil
	}); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.events.Add(Event{Actor: actor, Action: "site.delete", Target: host, Result: "ok"})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSiteToggle(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	actor := userOf(r.Context()).Name
	if err := s.mutate(actor, "切换站点状态", func(st *model.State) error {
		site, _ := st.FindSite(id)
		if site == nil {
			return errors.New("站点不存在")
		}
		if body.Enabled {
			if err := s.checkPortFree(st, site.Port, site.ID); err != nil {
				return err
			}
		}
		site.Enabled = body.Enabled
		site.UpdatedAt = time.Now().UTC()
		return nil
	}); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleSiteProbe 真实请求一次上游的 /（或健康检查路径），用于 UI 上的“测一下”。
func (s *Server) handleSiteProbe(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	site, _ := st.FindSite(id)
	if site == nil {
		writeErr(w, http.StatusNotFound, "站点不存在")
		return
	}
	type result struct {
		URL    string `json:"url"`
		OK     bool   `json:"ok"`
		Status int    `json:"status,omitempty"`
		MS     int64  `json:"ms"`
		Error  string `json:"error,omitempty"`
	}
	out := make([]result, 0, len(site.Upstreams))
	path := "/"
	if site.Health != nil && site.Health.Path != "" {
		path = site.Health.Path
	}
	client := &http.Client{Timeout: 5 * time.Second}
	for _, u := range site.Upstreams {
		start := time.Now()
		res := result{URL: u.URL}
		resp, err := client.Get(strings.TrimSuffix(u.URL, "/") + path)
		res.MS = time.Since(start).Milliseconds()
		if err != nil {
			res.Error = err.Error()
		} else {
			res.Status = resp.StatusCode
			res.OK = resp.StatusCode < 500
			resp.Body.Close()
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": out})
}

// ---- 凭据 ----

func (s *Server) handleCredList(w http.ResponseWriter, r *http.Request) {
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(st.Credentials))
	for _, c := range st.Credentials {
		masked := map[string]string{}
		if fields, err := s.cfg.Secrets.GetCredential(c.ID); err == nil {
			for k, v := range fields {
				masked[k] = secret.Mask(v)
			}
		}
		out = append(out, map[string]any{
			"id": c.ID, "name": c.Name, "provider": c.Provider,
			"last_test": c.LastTest, "masked": masked,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"credentials": out})
}

type credBody struct {
	Name     string            `json:"name"`
	Provider string            `json:"provider"`
	Fields   map[string]string `json:"fields"`
	Domain   string            `json:"domain"` // 测试连通性用
}

func (s *Server) handleCredCreate(w http.ResponseWriter, r *http.Request) {
	var body credBody
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		writeErr(w, http.StatusBadRequest, "请填写名称")
		return
	}
	actor := userOf(r.Context()).Name

	// 先真实测一次：能读不代表能写，必须写一条再删掉
	latency, testErr := s.testCredential(body)
	now := time.Now().UTC()
	cred := model.Credential{ID: nextID(), Name: body.Name, Provider: body.Provider, CreatedAt: now, UpdatedAt: now}
	cred.LastTest = &model.TestResult{OK: testErr == nil, At: now, Latency: int(latency.Milliseconds())}
	if testErr != nil {
		cred.LastTest.Message = testErr.Error()
	}

	if err := s.cfg.Secrets.PutCredential(cred.ID, body.Fields); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存凭据失败："+err.Error())
		return
	}
	if err := s.mutate(actor, "新建 DNS 凭据 "+cred.Name, func(st *model.State) error {
		st.Credentials = append(st.Credentials, cred)
		return nil
	}); err != nil {
		s.cfg.Secrets.DeleteCredential(cred.ID)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.events.Add(Event{Actor: actor, Action: "credential.create", Target: cred.Name, Detail: cred.Provider, Result: "ok"})
	writeJSON(w, http.StatusOK, map[string]any{"id": cred.ID, "test": cred.LastTest})
}

func (s *Server) handleCredUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body credBody
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	cur, _ := st.FindCredential(id)
	if cur == nil {
		writeErr(w, http.StatusNotFound, "凭据不存在")
		return
	}
	// 只更新用户填了的字段，留空的保持原值（UI 上显示的是掩码，不可能回填明文）
	fields, _ := s.cfg.Secrets.GetCredential(id)
	if fields == nil {
		fields = map[string]string{}
	}
	for k, v := range body.Fields {
		if strings.TrimSpace(v) != "" {
			fields[k] = strings.TrimSpace(v)
		}
	}
	if err := s.cfg.Secrets.PutCredential(id, fields); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	provider := body.Provider
	if provider == "" {
		provider = cur.Provider
	}
	latency, testErr := s.testCredential(credBody{Name: cur.Name, Provider: provider, Fields: fields, Domain: body.Domain})
	now := time.Now().UTC()
	actor := userOf(r.Context()).Name
	if err := s.mutate(actor, "修改 DNS 凭据 "+cur.Name, func(st *model.State) error {
		c, _ := st.FindCredential(id)
		if c == nil {
			return errors.New("凭据不存在")
		}
		if body.Name != "" {
			c.Name = body.Name
		}
		c.Provider = provider
		c.UpdatedAt = now
		c.LastTest = &model.TestResult{OK: testErr == nil, At: now, Latency: int(latency.Milliseconds())}
		if testErr != nil {
			c.LastTest.Message = testErr.Error()
		}
		return nil
	}); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.events.Add(Event{Actor: actor, Action: "credential.update", Target: cur.Name, Result: "ok"})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "test_ok": testErr == nil, "test_error": errString(testErr)})
}

func (s *Server) handleCredDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	actor := userOf(r.Context()).Name
	var name string
	if err := s.mutate(actor, "删除 DNS 凭据", func(st *model.State) error {
		c, idx := st.FindCredential(id)
		if c == nil {
			return errors.New("凭据不存在")
		}
		for _, cert := range st.Certificates {
			if cert.CredentialID == id && cert.Source == model.SourceACME {
				return fmt.Errorf("证书 %s 正在使用该凭据，请先删除或改用其它凭据", cert.Name)
			}
		}
		name = c.Name
		st.Credentials = append(st.Credentials[:idx], st.Credentials[idx+1:]...)
		return nil
	}); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.cfg.Secrets.DeleteCredential(id)
	s.events.Add(Event{Actor: actor, Action: "credential.delete", Target: name, Result: "ok"})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleCredTest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	cred, _ := st.FindCredential(id)
	if cred == nil {
		writeErr(w, http.StatusNotFound, "凭据不存在")
		return
	}
	fields, err := s.cfg.Secrets.GetCredential(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var body struct {
		Domain string `json:"domain"`
	}
	_ = readJSON(r, &body)
	domain := body.Domain
	if domain == "" {
		for _, c := range st.Certificates {
			if c.CredentialID == id && len(c.Names) > 0 {
				domain = c.Names[len(c.Names)-1]
				break
			}
		}
	}
	latency, testErr := s.testCredential(credBody{Name: cred.Name, Provider: cred.Provider, Fields: fields, Domain: domain})
	now := time.Now().UTC()
	_ = s.mutate(userOf(r.Context()).Name, "测试 DNS 凭据 "+cred.Name, func(st *model.State) error {
		c, _ := st.FindCredential(id)
		if c == nil {
			return errors.New("凭据不存在")
		}
		c.LastTest = &model.TestResult{OK: testErr == nil, At: now, Latency: int(latency.Milliseconds())}
		if testErr != nil {
			c.LastTest.Message = testErr.Error()
		}
		return nil
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": testErr == nil, "latency_ms": latency.Milliseconds(), "error": errString(testErr),
	})
}

func (s *Server) testCredential(body credBody) (time.Duration, error) {
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		return 0, err
	}
	m, err := s.cfg.NewACME(st.Settings.ACMEEmail, st.Settings.ACMEStaging)
	if err != nil {
		return 0, err
	}
	domain := body.Domain
	if domain == "" {
		return 0, errors.New("请先填写一个属于该域的域名用于测试（例如 example.com）")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	return m.TestCredential(ctx, body.Provider, body.Fields, domain)
}

// ---- 快照 ----

func (s *Server) handleSnapshotList(w http.ResponseWriter, r *http.Request) {
	snaps, err := s.cfg.Store.Snapshots()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"snapshots": snaps})
}

func (s *Server) handleSnapshotRestore(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	actor := userOf(r.Context()).Name
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.cfg.Store.Restore(id, actor); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.cfg.Core.Reload(); err != nil {
		writeErr(w, http.StatusBadRequest, "已回滚状态，但重载失败："+err.Error())
		return
	}
	s.events.Add(Event{Actor: actor, Action: "snapshot.restore", Target: id, Result: "ok"})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- 日志 ----

func (s *Server) handleAccessLog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	entries, err := readAccess(s.cfg.Store.LogsDir(), limit, q.Get("host"), q.Get("status"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (s *Server) handleEventLog(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	events, err := s.events.Tail(limit, r.URL.Query().Get("action"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

// ---- 设置 ----

func (s *Server) handleSettingsUpdate(w http.ResponseWriter, r *http.Request) {
	var in model.Settings
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	actor := userOf(r.Context()).Name
	var saved model.Settings
	if err := s.mutate(actor, "修改设置", func(st *model.State) error {
		in.Notify.OnFail = in.Notify.OnFail || in.Notify.Webhook != ""
		st.Settings = in
		saved = in
		return nil
	}); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.events.Add(Event{Actor: actor, Action: "settings.update", Result: "ok"})
	writeJSON(w, http.StatusOK, map[string]any{"settings": saved})
}

// ---- 客户端配置生成 ----

// handleClientConfig 生成 AdGuard rewrite 行与 mihomo 规则片段（委托书 3.4 的配网痛点）。
func (s *Server) handleClientConfig(w http.ResponseWriter, r *http.Request) {
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	q := r.URL.Query()
	nasIP := strings.TrimSpace(q.Get("nas_ip"))
	if nasIP == "" {
		nasIP = "127.0.0.1"
	}
	var agh strings.Builder
	var rules strings.Builder
	var policy strings.Builder
	hosts := []string{}
	for _, site := range st.Sites {
		if !site.Enabled {
			continue
		}
		hosts = append(hosts, site.Host)
		fmt.Fprintf(&agh, "    - domain: %s\n      answer: %s\n      enabled: true\n", site.Host, nasIP)
		fmt.Fprintf(&rules, "  - \"DOMAIN,%s,DIRECT\"\n", site.Host)
		fmt.Fprintf(&policy, "    \"%s\": %s\n", site.Host, nasIP)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"hosts":            hosts,
		"adguard_rewrites": fmt.Sprintf("filtering:\n  rewrites:   # 注意：该键在 filtering 下只允许出现一次\n%s", agh.String()),
		"mihomo":           fmt.Sprintf("rules:\n%s\ndns:\n  nameserver-policy:\n%s", rules.String(), policy.String()),
		"note":             "两条都要配：只加 DIRECT 规则不够，代理内核仍会用公共 DNS 解析域名，内网域名会 NXDOMAIN。",
	})
}

// ---- 内部工具 ----

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// checkPortFree 检查端口是否可用。端口已被本应用其它站点占用时视为冲突，
// 被外部程序占用时给出占用者（Linux 下经 /proc 反查）。
func (s *Server) checkPortFree(st *model.State, port int, excludeSiteID string) error {
	if port <= 0 || port > 65535 {
		return fmt.Errorf("端口 %d 越界", port)
	}
	for _, site := range st.Sites {
		if site.ID == excludeSiteID {
			continue
		}
		if site.Enabled && (site.Port == port || site.HTTPPort == port) {
			return fmt.Errorf("端口 %d 已被站点 %s 使用", port, site.Host)
		}
	}
	ln, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		if owner := portOwner(port); owner != "" {
			return fmt.Errorf("端口 %d 被 %s 占用", port, owner)
		}
		return fmt.Errorf("端口 %d 无法监听（可能被系统或其它程序占用）：%v", port, err)
	}
	ln.Close()
	return nil
}

// portOwner 在 Linux 上用 /proc 反查监听该端口的进程名（拿不到就返回空）。
func portOwner(port int) string {
	if runtime.GOOS != "linux" {
		return ""
	}
	inode, err := socketInode(port)
	if err != nil || inode == "" {
		return ""
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid := e.Name()
		fdDir := filepath.Join("/proc", pid, "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			link, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil || !strings.HasPrefix(link, "socket:[") {
				continue
			}
			if strings.TrimSuffix(strings.TrimPrefix(link, "socket:["), "]") != inode {
				continue
			}
			name := strings.TrimSpace(readTrimmed(filepath.Join("/proc", pid, "comm")))
			if name == "" {
				name = pid
			}
			return fmt.Sprintf("%s (pid %s)", name, pid)
		}
	}
	return ""
}

func socketInode(port int) (string, error) {
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		lines := strings.Split(string(b), "\n")
		for _, line := range lines[1:] {
			fields := strings.Fields(line)
			if len(fields) < 10 {
				continue
			}
			// fields[1] = local_address(hex:port)，状态 0A = LISTEN
			parts := strings.Split(fields[1], ":")
			if len(parts) != 2 {
				continue
			}
			p, err := strconv.ParseInt(parts[1], 16, 32)
			if err != nil || int(p) != port {
				continue
			}
			if fields[3] != "0A" {
				continue
			}
			return fields[9], nil
		}
	}
	return "", errors.New("not found")
}

func readTrimmed(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// zipWriter 便于证书导出。
func writeCertZip(w http.ResponseWriter, certName string, files map[string][]byte) error {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.zip"`, safeFileName(certName)))
	w.Header().Set("Cache-Control", "no-store")
	zw := zip.NewWriter(w)
	for name, data := range files {
		fw, err := zw.Create(name)
		if err != nil {
			return err
		}
		if _, err := fw.Write(data); err != nil {
			return err
		}
	}
	return zw.Close()
}

func safeFileName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		case r > 0x2E80:
			// 中文等宽字符保留（浏览器对 UTF-8 文件名支持正常）
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := b.String()
	if out == "" {
		out = "certificate"
	}
	return out
}
