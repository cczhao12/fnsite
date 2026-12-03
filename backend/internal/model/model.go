// Package model 定义 state.json 的数据结构（内核，不依赖任何平台）。
package model

import "time"

const SchemaVersion = 1

// State 不含密钥，密钥单独存放在 secrets/。
type State struct {
	SchemaVersion int           `json:"schema_version"`
	ACMEStaging   bool          `json:"acme_staging,omitempty"` // 隐藏字段：使用 Let's Encrypt 测试环境
	Settings      Settings      `json:"settings"`
	Credentials   []Credential  `json:"credentials"`
	Certificates  []Certificate `json:"certificates"`
	Sites         []Site        `json:"sites"`
}

type Settings struct {
	DefaultHTTPPort  int      `json:"default_http_port"`
	DefaultHTTPSPort int      `json:"default_https_port"`
	Resolvers        []string `json:"resolvers"` // 检查 DNS 验证记录用的公网 DNS
	ACMEEmail        string   `json:"acme_email"`
}

type TestResult struct {
	OK      bool      `json:"ok"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

// Credential 的字段值（包括密钥）存在 secrets/<ID>.json。
type Credential struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Provider string      `json:"provider"` // providers 清单里的 ID，例如 alidns
	LastTest *TestResult `json:"last_test,omitempty"`
}

const (
	SourceACME   = "acme"
	SourceUpload = "upload"
	SourceSelf   = "self"
)

// 只支持实测过的 Let's Encrypt。
const CALetsEncrypt = "letsencrypt"

// Certificate：ACME 用 Names、CredentialID、CA；上传的证书链和私钥存在 secrets/cert-<ID>.json，Names 从证书解析；
// 自签由 Caddy 内置 CA 签发。
type Certificate struct {
	ID           string   `json:"id"`
	Source       string   `json:"source"`
	Names        []string `json:"names"`
	CredentialID string   `json:"credential_id,omitempty"`
	CA           string   `json:"ca,omitempty"`
	Share        bool     `json:"share,omitempty"` // 写到平台的共享目录，供其他程序读取
}

// SecretKey 是证书在 secrets/ 里的文件名（不带 .json）。
func (c Certificate) SecretKey() string { return "cert-" + c.ID }

const (
	ProtoHTTP  = "http"
	ProtoHTTPS = "https"
)

const (
	KindProxy = "proxy"
	KindDir   = "dir"
)

type Site struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Host  string `json:"host"`
	Proto string `json:"proto"`
	Port  int    `json:"port"`
	// HTTPS 站点的 HTTP 跳转：443 的站点从 80 跳；其他端口从同一端口的 http:// 跳
	Redirect bool   `json:"redirect"`
	Kind     string `json:"kind"`
	Upstream string `json:"upstream"` // 反向代理：http(s)://host:port
	Dir      string `json:"dir"`      // 静态目录：绝对路径
	Browse   bool   `json:"browse"`
	NoReadme bool   `json:"no_readme,omitempty"` // 反着存，旧数据没有这个字段时默认渲染 README
	HSTS     bool   `json:"hsts"`
	CertID   string `json:"cert_id"` // 空表示自动选择
	Enabled  bool   `json:"enabled"`
}

func (s Site) HTTPS() bool { return s.Proto == ProtoHTTPS }

type Entry struct {
	Proto string
	Port  int
}

// RedirectFrom：443 的站点另占 80；其他端口返回 0，在同一端口识别 http:// 并跳转。
func (s Site) RedirectFrom() int {
	if s.HTTPS() && s.Redirect && s.Port == 443 {
		return 80
	}
	return 0
}

func (s Site) SamePortRedirect() bool {
	return s.HTTPS() && s.Redirect && s.Port != 443
}

func (s Site) Entries() []Entry {
	out := []Entry{{s.Proto, s.Port}}
	if p := s.RedirectFrom(); p > 0 {
		out = append(out, Entry{ProtoHTTP, p})
	}
	return out
}

func Default() *State {
	return &State{
		SchemaVersion: SchemaVersion,
		Settings: Settings{
			DefaultHTTPPort:  80,
			DefaultHTTPSPort: 443,
			Resolvers:        []string{"223.5.5.5", "119.29.29.29", "1.1.1.1", "8.8.8.8"},
		},
		Credentials:  []Credential{},
		Certificates: []Certificate{},
		Sites:        []Site{},
	}
}

// Clone 深拷贝：修改都在副本上做，成功后才替换。
func (s *State) Clone() *State {
	c := *s
	c.Settings.Resolvers = append([]string(nil), s.Settings.Resolvers...)
	c.Credentials = append([]Credential{}, s.Credentials...)
	for i := range c.Credentials {
		if s.Credentials[i].LastTest != nil {
			t := *s.Credentials[i].LastTest
			c.Credentials[i].LastTest = &t
		}
	}
	c.Certificates = append([]Certificate{}, s.Certificates...)
	for i := range c.Certificates {
		c.Certificates[i].Names = append([]string(nil), s.Certificates[i].Names...)
	}
	c.Sites = append([]Site{}, s.Sites...)
	return &c
}
