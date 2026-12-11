package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"fnsite/internal/acme"
	"fnsite/internal/model"
)

// ---- 列表 ----

func (s *Server) handleCertList(w http.ResponseWriter, r *http.Request) {
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(st.Certificates))
	for _, c := range st.Certificates {
		s.jobsMu.Lock()
		job := s.jobs[c.ID]
		s.jobsMu.Unlock()
		out = append(out, map[string]any{
			"id": c.ID, "name": c.Name, "source": c.Source, "status": c.Status,
			"names": c.Names, "san_actual": c.SANActual, "san_ok": c.SANOK,
			"not_before": c.NotBefore, "not_after": c.NotAfter,
			"credential_id": c.CredentialID, "ca": c.CA,
			"publish_share": c.PublishShare, "last_error": c.LastError, "job": job,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"certificates": out})
}

// ---- 申请（异步） ----

type issueBody struct {
	Name         string   `json:"name"`
	Names        []string `json:"names"`
	CredentialID string   `json:"credential_id"`
	PublishShare bool     `json:"publish_share"`
}

func (s *Server) handleCertIssue(w http.ResponseWriter, r *http.Request) {
	var body issueBody
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		writeErr(w, http.StatusBadRequest, "请填写证书名称")
		return
	}
	names := model.NormalizeNames(body.Names)
	if len(names) == 0 {
		writeErr(w, http.StatusBadRequest, "请至少填写一个域名（泛域名写作 *.example.com）")
		return
	}
	for _, n := range names {
		// ACME 只能签公网域名：单级主机名（localhost 等）签不出来，引导去自签
		if err := model.ValidateName(n); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error()+"。单级主机名（如 localhost）请改用「自签证书」")
			return
		}
	}
	if body.CredentialID == "" {
		writeErr(w, http.StatusBadRequest, "请选择 DNS 凭据")
		return
	}

	st, _, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, idx := st.FindCredential(body.CredentialID); idx < 0 {
		writeErr(w, http.StatusBadRequest, "DNS 凭据不存在")
		return
	}
	// agent 通道限流：LE 有周限额，别让脚本把配额刷光（界面操作不受限）
	if u := userOf(r.Context()); u.Agent && !s.allowIssueByAgent(st) {
		limit := st.Settings.AgentIssuePerHour
		if limit <= 0 {
			limit = 5
		}
		writeErr(w, http.StatusTooManyRequests,
			fmt.Sprintf("agent 每小时最多提交 %d 次证书申请，已用完；可在设置里调整或稍后再试", limit))
		return
	}
	ca := "letsencrypt"
	if st.Settings.ACMEStaging {
		ca = "staging"
	}
	now := time.Now().UTC()
	cert := model.Certificate{
		ID: nextID(), Name: body.Name, Source: model.SourceACME, Names: names,
		CredentialID: body.CredentialID, CA: ca, Status: model.CertPending,
		PublishShare: body.PublishShare, CreatedAt: now, UpdatedAt: now,
	}
	actor := userOf(r.Context()).Name
	if err := s.mutate(actor, "申请证书 "+cert.Name, func(st *model.State) error {
		st.Certificates = append(st.Certificates, cert)
		return nil
	}); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.events.Add(Event{Actor: actor, Action: "certificate.create", Target: cert.Name, Detail: strings.Join(names, ","), Result: "pending"})
	go s.runIssue(cert.ID, actor)
	writeJSON(w, http.StatusAccepted, map[string]any{"id": cert.ID, "status": model.CertPending})
}

func (s *Server) handleCertRetry(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	actor := userOf(r.Context()).Name
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	cert, _ := st.FindCertificate(id)
	if cert == nil {
		writeErr(w, http.StatusNotFound, "证书不存在")
		return
	}
	if cert.Source != model.SourceACME {
		writeErr(w, http.StatusBadRequest, "只有 ACME 证书可以重试签发")
		return
	}
	if err := s.mutate(actor, "重试签发证书 "+cert.Name, func(st *model.State) error {
		c, _ := st.FindCertificate(id)
		c.Status = model.CertPending
		c.LastError = ""
		return nil
	}); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	go s.runIssue(id, actor)
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

// runIssue 在后台完成签发，并把结果写回状态。
func (s *Server) runIssue(certID, actor string) {
	s.certMu.Lock()
	defer s.certMu.Unlock()

	setJob := func(msg string) {
		s.jobsMu.Lock()
		s.jobs[certID] = msg
		s.jobsMu.Unlock()
	}
	setJob("准备中")
	defer setJob("")

	st, _, err := s.cfg.Store.Load()
	if err != nil {
		return
	}
	cert, _ := st.FindCertificate(certID)
	if cert == nil {
		return
	}
	fields, err := s.cfg.Secrets.GetCredential(cert.CredentialID)
	if err != nil {
		s.finishIssue(certID, nil, fmt.Errorf("读取 DNS 凭据失败：%w", err))
		return
	}
	m, err := s.cfg.NewACME(st.Settings.ACMEEmail, st.Settings.ACMEStaging)
	if err != nil {
		s.finishIssue(certID, nil, err)
		return
	}
	setJob("正在向 CA 申请（DNS 验证中）")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	res, err := m.Issue(ctx, acme.Request{
		CertID: cert.ID, Names: cert.Names, Provider: providerOf(st, cert.CredentialID), Fields: fields,
	})
	s.finishIssue(certID, res, err)
}

// finishIssue 把签发结果写回状态、重载转发进程、同步到共享目录并记账。
func (s *Server) finishIssue(certID string, res *acme.Result, issueErr error) {
	if err := s.mutate("system", "证书签发结果", func(st *model.State) error {
		c, _ := st.FindCertificate(certID)
		if c == nil {
			return errors.New("证书记录已被删除")
		}
		c.UpdatedAt = time.Now().UTC()
		if issueErr != nil {
			c.Status = model.CertError
			c.LastError = issueErr.Error()
			return nil
		}
		c.Status = model.CertValid
		c.LastError = ""
		c.NotBefore = res.NotBefore
		c.NotAfter = res.NotAfter
		c.SANActual = res.SANActual
		c.SANOK = len(res.SANMissing) == 0
		return nil
	}); err != nil {
		s.events.Add(Event{Actor: "system", Action: "certificate.save_failed", Target: certID, Detail: err.Error(), Result: "error"})
		return
	}
	st, _, _ := s.cfg.Store.Load()
	certName := certID
	if st != nil {
		if c, _ := st.FindCertificate(certID); c != nil {
			certName = c.Name + "（" + strings.Join(c.Names, ", ") + "）"
		}
	}
	if issueErr != nil {
		s.events.Add(Event{Actor: "system", Action: "certificate.issue", Target: certID, Detail: issueErr.Error(), Result: "error"})
		if st != nil && st.Settings.Notify.OnFail {
			s.notify("证书签发失败", certName+"\n"+issueErr.Error())
		}
	} else {
		s.events.Add(Event{Actor: "system", Action: "certificate.issue", Target: certID,
			Detail: strings.Join(res.SANActual, ","), Result: "ok"})
		if st != nil && st.Settings.Notify.OnRenew {
			s.notify("证书已签发", certName+"\n有效期至 "+res.NotAfter.Format("2006-01-02"))
		}
	}
	s.SyncShare()
}

func providerOf(st *model.State, credID string) string {
	if c, _ := st.FindCredential(credID); c != nil {
		return c.Provider
	}
	return ""
}

// ---- 导入 / 自签 ----

func (s *Server) handleCertImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  string   `json:"name"`
		Cert  string   `json:"cert_pem"`
		Key   string   `json:"key_pem"`
		Names []string `json:"names"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.Name) == "" || strings.TrimSpace(body.Cert) == "" || strings.TrimSpace(body.Key) == "" {
		writeErr(w, http.StatusBadRequest, "名称、证书、私钥都必须填写")
		return
	}
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	m, err := s.cfg.NewACME(st.Settings.ACMEEmail, st.Settings.ACMEStaging)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	id := nextID()
	res, err := m.Import(id, []byte(body.Cert), []byte(body.Key), body.Names)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	actor := userOf(r.Context()).Name
	now := time.Now().UTC()
	cert := model.Certificate{
		ID: id, Name: body.Name, Source: model.SourceUpload, Names: res.Names,
		Status: model.CertValid, NotBefore: res.NotBefore, NotAfter: res.NotAfter,
		SANActual: res.SANActual, SANOK: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.mutate(actor, "导入证书 "+cert.Name, func(st *model.State) error {
		st.Certificates = append(st.Certificates, cert)
		return nil
	}); err != nil {
		os.RemoveAll(filepath.Join(s.cfg.Store.CertsDir(), id))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.events.Add(Event{Actor: actor, Action: "certificate.import", Target: cert.Name, Result: "ok"})
	s.SyncShare()
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "names": res.Names, "not_after": res.NotAfter})
}

func (s *Server) handleCertSelfSigned(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  string   `json:"name"`
		Names []string `json:"names"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	names := model.NormalizeNames(body.Names)
	if strings.TrimSpace(body.Name) == "" || len(names) == 0 {
		writeErr(w, http.StatusBadRequest, "名称与域名都必须填写")
		return
	}
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	m, err := s.cfg.NewACME(st.Settings.ACMEEmail, st.Settings.ACMEStaging)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	id := nextID()
	res, err := m.IssueSelfSigned(id, names)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	actor := userOf(r.Context()).Name
	now := time.Now().UTC()
	cert := model.Certificate{
		ID: id, Name: body.Name, Source: model.SourceSelf, Names: res.Names,
		Status: model.CertValid, NotBefore: res.NotBefore, NotAfter: res.NotAfter,
		SANActual: res.SANActual, SANOK: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.mutate(actor, "创建自签证书 "+cert.Name, func(st *model.State) error {
		st.Certificates = append(st.Certificates, cert)
		return nil
	}); err != nil {
		os.RemoveAll(filepath.Join(s.cfg.Store.CertsDir(), id))
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.events.Add(Event{Actor: actor, Action: "certificate.selfsigned", Target: cert.Name, Result: "ok"})
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "not_after": res.NotAfter})
}

func (s *Server) handleSelfCA(w http.ResponseWriter, r *http.Request) {
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	m, err := s.cfg.NewACME(st.Settings.ACMEEmail, st.Settings.ACMEStaging)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	pemBytes, err := m.RootCA()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/x-pem-file")
	w.Header().Set("Content-Disposition", `attachment; filename="fnsite-root-ca.pem"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(pemBytes)
}

// ---- 删除 / 导出 ----

func (s *Server) handleCertDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	actor := userOf(r.Context()).Name
	var name string
	if err := s.mutate(actor, "删除证书", func(st *model.State) error {
		c, idx := st.FindCertificate(id)
		if c == nil {
			return errors.New("证书不存在")
		}
		if hosts := st.HostsUsingCert(id); len(hosts) > 0 {
			return fmt.Errorf("站点 %s 绑定了该证书，请先改绑定再删除", strings.Join(hosts, "、"))
		}
		name = c.Name
		st.Certificates = append(st.Certificates[:idx], st.Certificates[idx+1:]...)
		return nil
	}); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	os.RemoveAll(filepath.Join(s.cfg.Store.CertsDir(), id))
	s.events.Add(Event{Actor: actor, Action: "certificate.delete", Target: name, Result: "ok"})
	s.SyncShare()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleCertExport 导出证书与私钥。要求 confirm 参数等于证书名——这是二次确认，
// 避免误点；每次导出都写审计。
func (s *Server) handleCertExport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	cert, _ := st.FindCertificate(id)
	if cert == nil {
		writeErr(w, http.StatusNotFound, "证书不存在")
		return
	}
	if r.URL.Query().Get("confirm") != cert.Name {
		writeErr(w, http.StatusBadRequest, "请填写证书名称以确认导出（导出包含私钥，请谨慎）")
		return
	}
	certFile, keyFile, ok := s.cfg.Store.CertFiles(id)
	if !ok {
		writeErr(w, http.StatusBadRequest, "证书文件还没就绪")
		return
	}
	certPEM, err := os.ReadFile(certFile)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	keyPEM, err := os.ReadFile(keyFile)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	readme := fmt.Sprintf("证书：%s\n域名：%s\n有效期至：%s\n由 fnSite 导出\n",
		cert.Name, strings.Join(cert.Names, ", "), cert.NotAfter.Format(time.RFC3339))
	s.events.Add(Event{Actor: userOf(r.Context()).Name, Action: "certificate.export", Target: cert.Name, Result: "ok"})
	if err := writeCertZip(w, cert.Name, map[string][]byte{
		"fullchain.pem": certPEM,
		"privkey.pem":   keyPEM,
		"README.txt":    []byte(readme),
	}); err != nil {
		s.events.Add(Event{Actor: "system", Action: "certificate.export", Target: cert.Name, Detail: err.Error(), Result: "error"})
	}
}
