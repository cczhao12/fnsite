package server

import (
	"fmt"
	"net"
	"net/mail"
	"path"
	"regexp"
	"strconv"
	"strings"

	"sitestation/internal/model"
)

// 校验只限制技术上做不到的（设计文档 7.4），和前端 lib/validate.ts 保持一致。

var label = regexp.MustCompile(`^(?i)[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func isDomain(s string) bool {
	if len(s) > 253 || !strings.Contains(s, ".") {
		return false
	}
	for _, p := range strings.Split(s, ".") {
		if !label.MatchString(p) {
			return false
		}
	}
	return true
}

func isIP(s string) bool { return net.ParseIP(s) != nil }

// certNameErr：证书名可以是域名、泛域名（*.x.y）；allowIP 时也可以是 IP。
func certNameErr(n string, allowIP bool) error {
	if rest, ok := strings.CutPrefix(n, "*."); ok {
		if isDomain(rest) {
			return nil
		}
	} else if isDomain(n) || (allowIP && isIP(n)) {
		return nil
	}
	if !allowIP && isIP(n) {
		return fmt.Errorf("%s 是 IP，ACME 只做 DNS 验证，申请不了 IP 证书；可以创建自签证书或导入证书", n)
	}
	return fmt.Errorf("“%s”不是合法的域名或 IP", n)
}

func normNames(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range in {
		n = strings.ToLower(strings.TrimSpace(n))
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// validateCertNames：名字合法，并且不能和其他自动管理的证书重名（Caddy 的自动化策略不允许同一个名字出现两次）。
func validateCertNames(st *model.State, selfID, source string, names []string) error {
	if len(names) == 0 {
		return fmt.Errorf("至少填写一个域名")
	}
	// 导入的证书名字取自证书本身，原样接受（例如 mkcert 证书里的 localhost）；
	// 也不参与“一个名字只能由一张自动签发的证书管理”的检查
	if source == model.SourceUpload {
		return nil
	}
	for _, n := range names {
		if err := certNameErr(n, source != model.SourceACME); err != nil {
			return err
		}
	}
	for _, c := range st.Certificates {
		if c.ID == selfID || c.Source == model.SourceUpload {
			continue
		}
		for _, a := range c.Names {
			for _, b := range names {
				if a == b {
					return fmt.Errorf("域名 %s 已经在另一张证书里了，同一个域名只能由一张自动签发的证书管理", b)
				}
			}
		}
	}
	return nil
}

var upstreamRe = regexp.MustCompile(`^(https?)://(\[[^\]]+\]|[^/?#:]+):(\d+)/?$`)

var forbiddenDirs = []string{"/", "/usr", "/etc", "/proc", "/sys", "/dev", "/boot"}

func validateSite(st *model.State, s *model.Site) error {
	s.Name = strings.TrimSpace(s.Name)
	s.Host = strings.ToLower(strings.TrimSpace(s.Host))
	switch {
	case s.Host == "":
		return fmt.Errorf("请填写域名")
	case strings.HasPrefix(s.Host, "*"):
		return fmt.Errorf("站点不能用泛域名，请填写具体的域名")
	case !isDomain(s.Host) && !isIP(s.Host):
		return fmt.Errorf("请填写完整的域名（例如 git.example.com）或 IP 地址")
	}
	if s.Proto != model.ProtoHTTP && s.Proto != model.ProtoHTTPS {
		return fmt.Errorf("协议只能是 HTTP 或 HTTPS")
	}
	if s.Port < 1 || s.Port > 65535 {
		return fmt.Errorf("端口范围 1–65535")
	}
	if !s.HTTPS() {
		s.Redirect, s.HSTS, s.MTLS, s.CertID = false, false, false, ""
	}
	for _, o := range st.Sites {
		if o.ID == s.ID {
			continue
		}
		for _, mine := range s.Entries() {
			for _, theirs := range o.Entries() {
				if mine.Port != theirs.Port {
					continue
				}
				if mine.Proto != theirs.Proto {
					return fmt.Errorf("端口 %d 已被站点 %s 用作 %s，一个端口只能做 HTTP 或只能做 HTTPS", mine.Port, o.Host, strings.ToUpper(theirs.Proto))
				}
				if o.Host == s.Host {
					return fmt.Errorf("端口 %d 上已经有站点 %s", mine.Port, s.Host)
				}
			}
		}
	}
	switch s.Kind {
	case model.KindProxy:
		s.Upstream = strings.TrimSpace(s.Upstream)
		m := upstreamRe.FindStringSubmatch(s.Upstream)
		if m == nil {
			return fmt.Errorf("后端格式是 协议://主机:端口，例如 http://127.0.0.1:3000")
		}
		if h := strings.Trim(m[2], "[]"); !isIP(h) && !isDomain(h) && !label.MatchString(h) {
			return fmt.Errorf("后端主机格式不对")
		}
		if p, _ := strconv.Atoi(m[3]); p < 1 || p > 65535 {
			return fmt.Errorf("后端端口范围 1–65535")
		}
		s.Dir, s.Browse, s.NoReadme = "", false, false
	case model.KindDir:
		d := strings.TrimSpace(s.Dir)
		if d == "" {
			return fmt.Errorf("请填写目录")
		}
		if !strings.HasPrefix(d, "/") {
			return fmt.Errorf("目录必须是绝对路径，以 / 开头")
		}
		d = path.Clean(d)
		for _, f := range forbiddenDirs {
			if d == f || (f != "/" && strings.HasPrefix(d, f+"/")) {
				return fmt.Errorf("不能使用系统目录")
			}
		}
		s.Dir, s.Upstream = d, ""
	default:
		return fmt.Errorf("站点类型只能是反向代理或静态目录")
	}
	if s.CertID != "" && findCert(st, s.CertID) == nil {
		return fmt.Errorf("指定的证书不存在")
	}
	return nil
}

func validateSettings(s *model.Settings) error {
	if s.DefaultHTTPPort < 1 || s.DefaultHTTPPort > 65535 || s.DefaultHTTPSPort < 1 || s.DefaultHTTPSPort > 65535 {
		return fmt.Errorf("端口范围 1–65535")
	}
	var rs []string
	for _, r := range s.Resolvers {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		h := r
		if hh, _, err := net.SplitHostPort(r); err == nil {
			h = hh
		}
		if !isIP(h) {
			return fmt.Errorf("DNS 服务器 %s 不是 IP 地址", r)
		}
		rs = append(rs, r)
	}
	if len(rs) == 0 {
		return fmt.Errorf("至少填写一个 DNS 服务器")
	}
	s.Resolvers = rs
	s.ACMEEmail = strings.TrimSpace(s.ACMEEmail)
	if s.ACMEEmail != "" {
		if _, err := mail.ParseAddress(s.ACMEEmail); err != nil {
			return fmt.Errorf("邮箱格式不对")
		}
	}
	return nil
}

func findCert(st *model.State, id string) *model.Certificate {
	for i := range st.Certificates {
		if st.Certificates[i].ID == id {
			return &st.Certificates[i]
		}
	}
	return nil
}

func findSite(st *model.State, id string) *model.Site {
	for i := range st.Sites {
		if st.Sites[i].ID == id {
			return &st.Sites[i]
		}
	}
	return nil
}

func findCred(st *model.State, id string) *model.Credential {
	for i := range st.Credentials {
		if st.Credentials[i].ID == id {
			return &st.Credentials[i]
		}
	}
	return nil
}
