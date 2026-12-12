package admin

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"fnsite/internal/acme"
	"fnsite/internal/caddycfg"
	"fnsite/internal/model"
	"fnsite/internal/netinfo"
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
	if strings.TrimSpace(st.Settings.ACMEEmail) == "" {
		for _, c := range st.Certificates {
			if c.Source == model.SourceACME {
				pending = append(pending, "未填写 ACME 邮箱：证书到期/吊销通知收不到（设置 → 基础设置）")
				break
			}
		}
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

// dryRun 表示本次请求只做校验与配置生成，不落盘、不重载。
func dryRun(r *http.Request) bool {
	v := strings.ToLower(r.URL.Query().Get("dry_run"))
	return v == "1" || v == "true" || v == "yes"
}

// previewConfig 在状态副本上执行变更，只返回生成的 Caddy 配置。
//
// 注意：这里验证的是「模型 + 配置生成」，不等价于 Caddy 实际加载成功
// （加载失败由 mutate 的自动回滚兜底）。返回值里已写明这一点。
func (s *Server) previewConfig(fn func(st *model.State) error) (string, error) {
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		return "", err
	}
	clone := &model.State{}
	raw, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(raw, clone); err != nil {
		return "", err
	}
	if err := fn(clone); err != nil {
		return "", err
	}
	clone.Normalize()
	if err := clone.Validate(); err != nil {
		return "", err
	}
	out, err := caddycfg.Build(clone, caddycfg.Options{
		AccessLog: filepath.Join(s.cfg.Store.LogsDir(), "access.jsonl"),
		CertFiles: s.cfg.Store.CertFiles,
	})
	if err != nil {
		return "", err
	}
	return string(out), nil
}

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

	apply := func(st *model.State) error {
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
	}
	if dryRun(r) {
		cfg, err := s.previewConfig(apply)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"dry_run": true, "config": cfg,
			"note": "只做模型校验与配置生成，未加载到 Caddy、未落盘"})
		return
	}
	if err := s.mutate(actor, "新建站点 "+site.Name, apply); err != nil {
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
	apply := func(st *model.State) error {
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
	}
	if dryRun(r) {
		cfg, err := s.previewConfig(apply)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"dry_run": true, "config": cfg,
			"note": "只做模型校验与配置生成，未加载到 Caddy、未落盘"})
		return
	}
	if err := s.mutate(actor, "修改站点 "+patch.Name, apply); err != nil {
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
	// 保存入口就校验必填字段：平铺 api_token 会让 fields 为空，这里直接拒绝
	if err := acme.ValidateCredential(body.Provider, body.Fields); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	actor := userOf(r.Context()).Name

	// 有测试域名才真的跑一次（能读不代表能写，必须写一条再删掉）；
	// 没填就只保存、把状态留成"未测试"，而不是记一条假的"失败"。
	now := time.Now().UTC()
	cred := model.Credential{ID: nextID(), Name: body.Name, Provider: body.Provider, CreatedAt: now, UpdatedAt: now}
	tested := strings.TrimSpace(body.Domain) != ""
	if tested {
		latency, testErr := s.testCredential(body)
		cred.LastTest = &model.TestResult{OK: testErr == nil, At: now, Latency: int(latency.Milliseconds())}
		if testErr != nil {
			cred.LastTest.Message = testErr.Error()
		}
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
	writeJSON(w, http.StatusOK, map[string]any{"id": cred.ID, "tested": tested, "test": cred.LastTest})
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
	provider := body.Provider
	if provider == "" {
		provider = cur.Provider
	}
	// 合并后仍缺必填字段就拒绝（例如把 api_token 平铺在顶层，fields 解出来是空的）
	if err := acme.ValidateCredential(provider, fields); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.cfg.Secrets.PutCredential(id, fields); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	now := time.Now().UTC()
	actor := userOf(r.Context()).Name
	// 只有显式给了测试域名才真的测；否则保留上一次的测试结果，
	// 避免"编辑保存"因为没填域名而把凭据标成失败（现场踩过）。
	var testRes *model.TestResult
	tested := strings.TrimSpace(body.Domain) != ""
	if tested {
		latency, testErr := s.testCredential(credBody{Name: cur.Name, Provider: provider, Fields: fields, Domain: body.Domain})
		testRes = &model.TestResult{OK: testErr == nil, At: now, Latency: int(latency.Milliseconds())}
		if testErr != nil {
			testRes.Message = testErr.Error()
		}
	}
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
		if testRes != nil {
			c.LastTest = testRes
		}
		return nil
	}); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.events.Add(Event{Actor: actor, Action: "credential.update", Target: cur.Name, Result: "ok"})
	resp := map[string]any{"ok": true, "tested": tested}
	if testRes != nil {
		resp["test_ok"] = testRes.OK
		resp["test_error"] = testRes.Message
		if !testRes.OK {
			resp["warning"] = "已保存，但 DNS 写测试失败；签名/权限问题会导致签发失败"
		}
	}
	writeJSON(w, http.StatusOK, resp)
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
	_ = s.mutateQuiet(userOf(r.Context()).Name, "测试 DNS 凭据 "+cred.Name, func(st *model.State) error {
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

// handleLogsClear 清空访问日志 / 事件日志。
//
// 请求体 {"kind":"access"|"events"|"all"}，默认 access。清完写一条审计事件——
// 否则「日志怎么突然没了」会成为下一个排查谜案。
func (s *Server) handleLogsClear(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind string `json:"kind"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.Kind == "" {
		in.Kind = "access"
	}
	if in.Kind != "access" && in.Kind != "events" && in.Kind != "all" {
		writeErr(w, http.StatusBadRequest, "kind 只能是 access / events / all")
		return
	}
	files, bytes := 0, int64(0)
	if in.Kind == "access" || in.Kind == "all" {
		n, err := ClearAccess(s.cfg.Store.LogsDir())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "清空访问日志失败："+err.Error())
			return
		}
		files += n
	}
	if in.Kind == "events" || in.Kind == "all" {
		n, err := s.events.Clear()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "清空事件日志失败："+err.Error())
			return
		}
		bytes += n
	}
	s.events.Add(Event{Actor: userOf(r.Context()).Name, Action: "logs.clear",
		Target: in.Kind, Detail: fmt.Sprintf("清理 %d 个访问日志文件，事件日志 %d 字节", files, bytes), Result: "ok"})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "kind": in.Kind, "files": files, "bytes": bytes})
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
	// 首次开启 agent 通道时顺手生成 token（明文只在本次响应里给一次）
	tokenOnce := ""
	if in.AgentAPI {
		if _, ok, _ := s.cfg.Secrets.GetBlob(agentTokenBlob); !ok {
			if tok, err := s.RotateAgentToken(); err == nil {
				tokenOnce = tok
			}
		}
	}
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
	s.AgentReconcile(r.Context())
	resp := map[string]any{"settings": saved, "agent": s.AgentState()}
	if tokenOnce != "" {
		resp["agent_token"] = tokenOnce
		resp["warning"] = "这串 token 只显示这一次，请立刻保存"
	}
	writeJSON(w, http.StatusOK, resp)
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
	heldBySite := false
	for _, site := range st.Sites {
		if site.ID == excludeSiteID || !site.Enabled {
			continue
		}
		// Caddy 按 Host 在同一监听端口上分流：不同 host 共用一个端口是正常配置，
		// 只有「同 host + 同端口」才是真冲突。原先把同端口一律当冲突，导致
		// localhost 站点（18000）与 dav 站点（18000）互斥——关掉 localhost 后
		// 再也开不回来（现场实测踩到）。
		sameHost := false
		if excludeSiteID != "" {
			if ex, _ := st.FindSite(excludeSiteID); ex != nil {
				sameHost = strings.EqualFold(site.Host, ex.Host)
			}
		}
		if sameHost && site.Port == port {
			return fmt.Errorf("端口 %d 已被站点 %s 使用（同域名不能重复监听）", port, site.Host)
		}
		if sameHost && site.HTTPPort == port {
			return fmt.Errorf("端口 %d 已被站点 %s 的跳转监听使用", port, site.Host)
		}
		if !sameHost && (site.Port == port || site.HTTPPort == port) {
			// 别的站点（不同 host）占着这个端口：Caddy 会按 Host 在同一监听器上分流，
			// 属正常配置。端口被"我们自己的 Caddy"监听是预期状态，不做 OS 级探测。
			heldBySite = true
		}
	}
	if !heldBySite {
		if err := netinfo.Probe(port); err != nil {
			if owner := netinfo.PortOwner(port); owner != "" {
				return fmt.Errorf("端口 %d 被 %s 占用", port, owner)
			}
			return fmt.Errorf("端口 %d 无法监听（可能被系统或其它程序占用）：%v", port, err)
		}
	}
	return nil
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

// handleSiteUpsertByHost 以域名为键做「有则改、无则建」。
//
// 这是给 agent 用的：脚本的典型行为是反复 apply 期望状态，而不是先查 id 再决定 PUT 还是 POST。
func (s *Server) handleSiteUpsertByHost(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(strings.TrimSpace(r.PathValue("host")))
	if host == "" {
		writeErr(w, http.StatusBadRequest, "路径里缺少域名")
		return
	}
	var patch model.Site
	if err := readJSON(r, &patch); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	patch.Host = host
	actor := userOf(r.Context()).Name
	now := time.Now().UTC()

	var saved model.Site
	created := false
	apply := func(st *model.State) error {
		idx := -1
		for i := range st.Sites {
			if strings.EqualFold(st.Sites[i].Host, host) {
				idx = i
				break
			}
		}
		if idx < 0 {
			patch.ID = nextID()
			patch.CreatedAt, patch.UpdatedAt = now, now
			if err := s.checkPortFree(st, patch.Port, ""); err != nil {
				return err
			}
			if patch.HTTPPort > 0 {
				if err := s.checkPortFree(st, patch.HTTPPort, ""); err != nil {
					return err
				}
			}
			st.Sites = append(st.Sites, patch)
			saved, created = patch, true
			return nil
		}
		cur := st.Sites[idx]
		oldPort := cur.Port
		patch.ID, patch.CreatedAt, patch.UpdatedAt = cur.ID, cur.CreatedAt, now
		if patch.Port != oldPort {
			if err := s.checkPortFree(st, patch.Port, cur.ID); err != nil {
				return err
			}
		}
		if patch.HTTPPort > 0 {
			if err := s.checkPortFree(st, patch.HTTPPort, cur.ID); err != nil {
				return err
			}
		}
		st.Sites[idx] = patch
		saved, created = patch, false
		return nil
	}

	if dryRun(r) {
		cfg, err := s.previewConfig(apply)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"dry_run": true, "host": host, "config": cfg,
			"note": "只做模型校验与配置生成，未加载到 Caddy、未落盘"})
		return
	}
	note := "更新站点 " + host
	if created {
		note = "新建站点 " + host
	}
	if err := s.mutate(actor, note, apply); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	action := "site.update"
	if created {
		action = "site.create"
	}
	s.events.Add(Event{Actor: actor, Action: action, Target: host, Detail: "by-host upsert", Result: "ok"})
	writeJSON(w, http.StatusOK, map[string]any{"site": saved, "created": created})
}
