package server

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"sitestation/internal/caddycfg"
	"sitestation/internal/model"
	"sitestation/internal/providers"
)

func (s *Server) routes(mux *http.ServeMux, api string) {
	h := func(pattern string, fn func(w http.ResponseWriter, r *http.Request) error) {
		method, path, _ := strings.Cut(pattern, " ")
		mux.HandleFunc(method+" "+api+path, func(w http.ResponseWriter, r *http.Request) {
			if err := fn(w, r); err != nil {
				writeErr(w, err)
			}
		})
	}
	h("GET /version", s.getVersion)
	h("GET /status", s.getStatus)

	h("GET /sites", s.listSites)
	h("POST /sites", s.saveSite)
	h("PUT /sites/{id}", s.saveSite)
	h("PUT /sites/{id}/enabled", s.setSiteEnabled)
	h("DELETE /sites/{id}", s.deleteSite)

	h("GET /certs", s.listCerts)
	h("POST /certs", s.createCert)
	h("POST /certs/{id}/renew", s.renewCert)
	h("DELETE /certs/{id}", s.deleteCert)
	h("POST /certs/{id}/export", s.exportCert)
	h("PUT /certs/{id}/share", s.setCertShare)
	h("GET /root-ca.crt", s.rootCA)

	h("GET /clients", s.listClients)
	h("POST /clients", s.issueClient)
	h("PUT /clients/{id}/revoke", s.revokeClient)
	h("PUT /clients/{id}/sites", s.setClientSites)
	h("DELETE /clients/{id}", s.deleteClient)

	h("GET /providers", s.listProviders)
	h("GET /credentials", s.listCreds)
	h("POST /credentials", s.saveCred)
	h("PUT /credentials/{id}", s.saveCred)
	h("POST /credentials/test", s.testCred)
	h("DELETE /credentials/{id}", s.deleteCred)

	h("GET /settings", s.getSettings)
	h("PUT /settings", s.putSettings)

	h("GET /logs", s.getLogs)
	h("DELETE /logs", s.clearLogs)
}

// current 返回当前配置（只读用）。
func (s *Server) current() *model.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *Server) getVersion(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, map[string]string{"version": s.version, "built": s.built, "arch": runtime.GOARCH})
	return nil
}

func (s *Server) getStatus(w http.ResponseWriter, r *http.Request) error {
	out := map[string]any{"running": true, "ports": ports(s.current()), "started_at": s.started}
	applied, err, port := s.loadStatus()
	out["running"] = applied
	if err != nil {
		out["error"] = "配置没有生效：" + err.Error()
		if port > 0 {
			out["error"] = fmt.Sprintf("端口 %d 被别的程序占用了，配置没有生效", port)
		}
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) clearLogs(w http.ResponseWriter, r *http.Request) error {
	s.logs.clear()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) getLogs(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, s.logs.list(200))
	return nil
}

func (s *Server) listSites(w http.ResponseWriter, r *http.Request) error {
	st := s.current()
	sn := s.snapshot(st)
	out := make([]siteView, 0, len(st.Sites))
	for _, site := range st.Sites {
		out = append(out, sn.siteView(st, site))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) siteResult(w http.ResponseWriter, id string) error {
	st := s.current()
	site := findSite(st, id)
	if site == nil {
		return notFound("站点")
	}
	writeJSON(w, http.StatusOK, s.snapshot(st).siteView(st, *site))
	return nil
}

func (s *Server) saveSite(w http.ResponseWriter, r *http.Request) error {
	var in model.Site
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	id := r.PathValue("id")
	isNew := id == ""
	if isNew {
		id = newID()
	}
	in.ID = id
	err := s.mutate(func(c *change) error {
		if err := validateSite(c.st, &in); err != nil {
			return badRequest("%s", err.Error())
		}
		if in.Kind == model.KindDir {
			if err := s.p.CheckDir(in.Dir); err != nil {
				return badRequest("%s", err.Error())
			}
		}
		if in.MTLS {
			if _, err := s.clientCA(c); err != nil {
				return err
			}
		}
		if isNew {
			c.st.Sites = append(c.st.Sites, in)
			c.logMsg = fmt.Sprintf("%s 新增站点 %s", userOf(r).Name, in.Host)
		} else {
			p := findSite(c.st, id)
			if p == nil {
				return notFound("站点")
			}
			*p = in
			c.logMsg = fmt.Sprintf("%s 修改站点 %s", userOf(r).Name, in.Host)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.siteResult(w, id)
}

func (s *Server) setSiteEnabled(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	id := r.PathValue("id")
	err := s.mutate(func(c *change) error {
		p := findSite(c.st, id)
		if p == nil {
			return notFound("站点")
		}
		p.Enabled = in.Enabled
		verb := "停用"
		if in.Enabled {
			verb = "启用"
		}
		c.logMsg = fmt.Sprintf("%s %s站点 %s", userOf(r).Name, verb, p.Host)
		return nil
	})
	if err != nil {
		return err
	}
	return s.siteResult(w, id)
}

func (s *Server) deleteSite(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	err := s.mutate(func(c *change) error {
		for i, site := range c.st.Sites {
			if site.ID == id {
				c.st.Sites = append(c.st.Sites[:i], c.st.Sites[i+1:]...)
				c.logMsg = fmt.Sprintf("%s 删除站点 %s", userOf(r).Name, site.Host)
				return nil
			}
		}
		return notFound("站点")
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) listCerts(w http.ResponseWriter, r *http.Request) error {
	st := s.current()
	writeJSON(w, http.StatusOK, s.snapshot(st).certList(st))
	return nil
}

func (s *Server) certResult(w http.ResponseWriter, id string) error {
	st := s.current()
	v := s.snapshot(st).certs[id]
	if v == nil {
		return notFound("证书")
	}
	writeJSON(w, http.StatusOK, v)
	return nil
}

type certInput struct {
	Source       string   `json:"source"`
	Names        []string `json:"names"`
	CredentialID string   `json:"credential_id"`
	CA           string   `json:"ca"`
	CertPEM      string   `json:"cert_pem"`
	KeyPEM       string   `json:"key_pem"`
}

func (s *Server) createCert(w http.ResponseWriter, r *http.Request) error {
	var in certInput
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	c := model.Certificate{ID: newID(), Source: in.Source}
	var secret map[string]string
	switch in.Source {
	case model.SourceACME:
		c.Names = normNames(in.Names)
		c.CredentialID = in.CredentialID
		if in.CA != "" && in.CA != model.CALetsEncrypt {
			return badRequest("不支持的签发机构")
		}
		c.CA = model.CALetsEncrypt
	case model.SourceSelf:
		c.Names = normNames(in.Names)
	case model.SourceUpload:
		names, err := checkUpload(in.CertPEM, in.KeyPEM)
		if err != nil {
			return badRequest("%s", err.Error())
		}
		c.Names = names
		secret = map[string]string{"cert_pem": strings.TrimSpace(in.CertPEM) + "\n", "key_pem": strings.TrimSpace(in.KeyPEM) + "\n"}
	default:
		return badRequest("不支持的证书来源")
	}
	err := s.mutate(func(ch *change) error {
		if err := validateCertNames(ch.st, c.ID, c.Source, c.Names); err != nil {
			return badRequest("%s", err.Error())
		}
		if c.Source == model.SourceACME && findCred(ch.st, c.CredentialID) == nil {
			return badRequest("请选择 DNS 凭据")
		}
		ch.st.Certificates = append(ch.st.Certificates, c)
		if secret != nil {
			ch.put[c.SecretKey()] = secret
		}
		verb := map[string]string{model.SourceACME: "申请证书", model.SourceSelf: "创建自签证书", model.SourceUpload: "导入证书"}[c.Source]
		ch.logMsg = fmt.Sprintf("%s %s %s", userOf(r).Name, verb, strings.Join(c.Names, ", "))
		ch.logCat = catCert
		return nil
	})
	if err != nil {
		return err
	}
	return s.certResult(w, c.ID)
}

// checkUpload 校验上传的证书链和私钥：格式、是否匹配、是否在有效期内，返回覆盖的名字。
func checkUpload(certPEM, keyPEM string) ([]string, error) {
	if strings.TrimSpace(certPEM) == "" {
		return nil, errors.New("请粘贴证书")
	}
	if strings.TrimSpace(keyPEM) == "" {
		return nil, errors.New("请粘贴私钥")
	}
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		if strings.Contains(err.Error(), "does not match") {
			return nil, errors.New("私钥和证书不匹配")
		}
		return nil, fmt.Errorf("证书或私钥格式不对：%v", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("证书解析失败：%v", err)
	}
	now := time.Now()
	if now.Before(leaf.NotBefore) {
		return nil, errors.New("证书还没到生效时间")
	}
	if now.After(leaf.NotAfter) {
		return nil, errors.New("证书已经过期")
	}
	names := normNames(caddycfg.LeafNames(leaf))
	if len(names) == 0 {
		return nil, errors.New("证书里没有域名或 IP")
	}
	return names, nil
}

func (s *Server) renewCert(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	c := findCert(s.current(), id)
	if c == nil {
		return notFound("证书")
	}
	if c.Source == model.SourceUpload {
		return badRequest("导入的证书不能续期，请导入新证书")
	}
	// 强制重新加载：Caddy 会重新开始申请还没拿到的证书
	if err := s.reload(true); err != nil {
		return badRequest("%s", err.Error())
	}
	s.logs.add(lvInfo, catCert, fmt.Sprintf("%s 手动重试证书 %s", userOf(r).Name, strings.Join(c.Names, ", ")))
	return s.certResult(w, id)
}

func (s *Server) deleteCert(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	err := s.mutate(func(c *change) error {
		for i, cert := range c.st.Certificates {
			if cert.ID != id {
				continue
			}
			c.st.Certificates = append(c.st.Certificates[:i], c.st.Certificates[i+1:]...)
			for j := range c.st.Sites {
				if c.st.Sites[j].CertID == id {
					c.st.Sites[j].CertID = ""
				}
			}
			c.del = append(c.del, cert.SecretKey())
			c.logMsg = fmt.Sprintf("%s 删除证书 %s", userOf(r).Name, strings.Join(cert.Names, ", "))
			c.logCat = catCert
			return nil
		}
		return notFound("证书")
	})
	if err != nil {
		return err
	}
	s.pruneCerts()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// exportCert 把证书链和私钥打包成 ZIP。唯一允许返回私钥的地方，每次都记日志。
func (s *Server) exportCert(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	st := s.current()
	c := findCert(st, id)
	if c == nil {
		return notFound("证书")
	}
	files, err := s.certFiles(st, c)
	if errors.Is(err, errNotIssued) {
		return badRequest("这张证书还没有签发，没有可导出的文件")
	}
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		prefix := ""
		if len(files) > 1 {
			prefix = f.dir + "/"
		}
		for name, body := range map[string][]byte{shareChain: f.chain, shareKey: f.key} {
			fw, err := zw.Create(prefix + name)
			if err != nil {
				return err
			}
			fw.Write(body)
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	s.logs.add(lvWarn, catExport, fmt.Sprintf("%s 导出了证书 %s（含私钥）", userOf(r).Name, strings.Join(c.Names, ", ")))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="certificate.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(buf.Bytes())
	return nil
}

func (s *Server) setCertShare(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	var in struct {
		Share bool `json:"share"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if s.p.ShareDir() == "" {
		return badRequest("这个平台没有提供共享目录")
	}
	err := s.mutate(func(c *change) error {
		cert := findCert(c.st, id)
		if cert == nil {
			return notFound("证书")
		}
		cert.Share = in.Share
		c.logCat = catCert
		if in.Share {
			c.logMsg = fmt.Sprintf("%s 在应用文件里提供证书 %s（含私钥）", userOf(r).Name, shareLogName(cert))
		} else {
			c.logMsg = fmt.Sprintf("%s 不再在应用文件里提供证书 %s", userOf(r).Name, shareLogName(cert))
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.certResult(w, id)
}

// rootCA 下载自签根证书（公开信息，不含私钥）。
func (s *Server) rootCA(w http.ResponseWriter, r *http.Request) error {
	b, err := os.ReadFile(filepath.Join(s.store.CaddyDir(), "pki", "authorities", caddycfg.SelfCA, "root.crt"))
	if err != nil {
		return &apiError{code: http.StatusNotFound, msg: "还没有根证书：创建第一张自签证书后自动生成"}
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="sitestation-root-ca.crt"`)
	w.Write(b)
	return nil
}

func (s *Server) listProviders(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, providers.All)
	return nil
}

type credView struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Provider string            `json:"provider"`
	Values   map[string]string `json:"values"`
	LastTest *model.TestResult `json:"last_test,omitempty"`
	UsedBy   []string          `json:"used_by"`
}

func (s *Server) credView(st *model.State, c model.Credential) credView {
	v := credView{ID: c.ID, Name: c.Name, Provider: c.Provider, LastTest: c.LastTest, UsedBy: []string{}}
	v.Values, _ = s.store.LoadSecret(c.ID)
	if v.Values == nil {
		v.Values = map[string]string{}
	}
	for _, cert := range st.Certificates {
		if cert.CredentialID == c.ID {
			v.UsedBy = append(v.UsedBy, cert.ID)
		}
	}
	return v
}

func (s *Server) listCreds(w http.ResponseWriter, r *http.Request) error {
	st := s.current()
	out := make([]credView, 0, len(st.Credentials))
	for _, c := range st.Credentials {
		out = append(out, s.credView(st, c))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

type credInput struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Provider string            `json:"provider"`
	Values   map[string]string `json:"values"`
}

func (s *Server) saveCred(w http.ResponseWriter, r *http.Request) error {
	var in credInput
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	prov, ok := providers.Get(in.Provider)
	if !ok {
		return badRequest("不支持的服务商")
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return badRequest("请填写名称")
	}
	vals := prov.Clean(in.Values)
	if err := prov.Check(vals); err != nil {
		return badRequest("%s", err.Error())
	}
	id := r.PathValue("id")
	isNew := id == ""
	if isNew {
		id = newID()
	}
	err := s.mutate(func(c *change) error {
		if isNew {
			c.st.Credentials = append(c.st.Credentials, model.Credential{ID: id, Name: in.Name, Provider: in.Provider})
		} else {
			p := findCred(c.st, id)
			if p == nil {
				return notFound("DNS 凭据")
			}
			p.Name, p.Provider, p.LastTest = in.Name, in.Provider, nil
		}
		c.put[id] = vals
		c.logMsg = fmt.Sprintf("%s 保存 DNS 凭据“%s”", userOf(r).Name, in.Name)
		return nil
	})
	if err != nil {
		return err
	}
	// 保存后自动测试一次连接，“最近测试”总是反映当前保存的密钥
	s.recordTest(r.Context(), id, prov, vals)
	st := s.current()
	cred := findCred(st, id)
	if cred == nil { // 测试期间被别人删了
		return notFound("DNS 凭据")
	}
	writeJSON(w, http.StatusOK, s.credView(st, *cred))
	return nil
}

// recordTest 只在测的正是凭据当前保存的服务商和密钥时才记结果，让“最近测试”总对应已保存的密钥。
func (s *Server) recordTest(ctx context.Context, id string, prov providers.Provider, vals map[string]string) model.TestResult {
	err := prov.Probe(ctx, vals)
	res := model.TestResult{OK: err == nil, At: time.Now()}
	if err != nil {
		res.Message = err.Error()
	}
	if id == "" {
		return res
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := findCred(s.state, id)
	if p == nil || p.Provider != prov.ID {
		return res
	}
	if saved, err := s.store.LoadSecret(id); err != nil || !maps.Equal(saved, vals) {
		return res
	}
	st := s.state.Clone()
	findCred(st, id).LastTest = &res
	if err := s.store.SaveState(st); err == nil {
		s.state = st
	}
	return res
}

func (s *Server) testCred(w http.ResponseWriter, r *http.Request) error {
	var in credInput
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	prov, ok := providers.Get(in.Provider)
	if !ok {
		return badRequest("不支持的服务商")
	}
	res := s.recordTest(r.Context(), in.ID, prov, prov.Clean(in.Values))
	writeJSON(w, http.StatusOK, map[string]any{"ok": res.OK, "message": res.Message})
	return nil
}

func (s *Server) deleteCred(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	err := s.mutate(func(c *change) error {
		for _, cert := range c.st.Certificates {
			if cert.CredentialID == id {
				return conflict("这份凭据正在被证书 %s 使用，不能删除", cert.Names[0])
			}
		}
		for i, cred := range c.st.Credentials {
			if cred.ID == id {
				c.st.Credentials = append(c.st.Credentials[:i], c.st.Credentials[i+1:]...)
				c.del = append(c.del, id)
				c.logMsg = fmt.Sprintf("%s 删除 DNS 凭据“%s”", userOf(r).Name, cred.Name)
				return nil
			}
		}
		return notFound("DNS 凭据")
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, s.current().Settings)
	return nil
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) error {
	var in model.Settings
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := validateSettings(&in); err != nil {
		return badRequest("%s", err.Error())
	}
	err := s.mutate(func(c *change) error {
		c.st.Settings = in
		c.logMsg = userOf(r).Name + " 修改了设置"
		return nil
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, s.current().Settings)
	return nil
}
