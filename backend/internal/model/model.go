// Package model 定义 fnSite 的持久化状态结构。
//
// 设计原则：
//  1. 结构即真相：state.json 是唯一事实来源，转发层配置由它生成，不允许手改生成物；
//  2. 每个类型都自带 Validate，校验失败绝不落盘（避免“半坏配置”上线）；
//  3. 字段只增不改名，迁移靠 schema_version 升级（见 Migrate）。
package model

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"
)

// SchemaVersion 是当前 state.json 的结构版本。
const SchemaVersion = 1

// 证书来源。
const (
	SourceACME   = "acme"   // DNS-01 自动签发
	SourceUpload = "upload" // 用户导入 PEM
	SourceSelf   = "self"   // 内置 CA 自签
)

// 证书状态。
const (
	CertPending = "pending"
	CertValid   = "valid"
	CertError   = "error"
)

// 站点可选枚举。
const (
	IPHeaderForwardedFor = "x-forwarded-for"
	IPHeaderRealIP       = "x-real-ip"
	IPHeaderNone         = "none"

	WSAuto = "auto"
	WSOff  = "off"

	LBDefault = "round_robin"
)

// State 是应用的全部配置。
type State struct {
	SchemaVersion int           `json:"schema_version"`
	Settings      Settings      `json:"settings"`
	Credentials   []Credential  `json:"credentials"`
	Certificates  []Certificate `json:"certificates"`
	Sites         []Site        `json:"sites"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

// Settings 是全局设置。
type Settings struct {
	ACMEEmail    string `json:"acme_email"`
	ACMEStaging  bool   `json:"acme_staging"`
	RenewDays    int    `json:"renew_days"`    // 到期前多少天开始续期，7–60
	LogKeepDays  int    `json:"log_keep_days"` // 访问日志保留天数
	PublishShare bool   `json:"publish_share"` // 是否把证书同步到文件管理共享目录

	// AgentAPI 打开后额外监听 127.0.0.1:AgentPort，供本机 agent 用 Bearer token 调写接口。
	AgentAPI          bool `json:"agent_api"`
	AgentPort         int  `json:"agent_port"`
	AgentIssuePerHour int  `json:"agent_issue_per_hour"`

	Notify Notify `json:"notify"`
}

// Notify 是通知渠道配置。
type Notify struct {
	Webhook  string `json:"webhook"`
	Bark     string `json:"bark"`
	Telegram string `json:"telegram"`
	OnRenew  bool   `json:"on_renew"` // 续期成功也通知
	OnFail   bool   `json:"on_fail"`  // 失败通知（默认开）
}

// Credential 是一份 DNS 服务商凭据的元数据；密文单独存放在 secrets/。
type Credential struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	Provider  string      `json:"provider"` // cloudflare | aliyun | tencentcloud
	LastTest  *TestResult `json:"last_test,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}

// TestResult 是凭据连通性测试结果。
type TestResult struct {
	OK      bool      `json:"ok"`
	Message string    `json:"message"`
	Latency int       `json:"latency_ms"`
	At      time.Time `json:"at"`
}

// Certificate 是一条证书记录。
//
// 关键约束（修复上游 SAN 缺陷）：一条记录 = 一次签发 = 一张证书，
// Names 里的每个标识都必须出现在该证书的 SAN 里，不允许拆成多张。
type Certificate struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Source       string    `json:"source"`
	Names        []string  `json:"names"`
	CredentialID string    `json:"credential_id,omitempty"`
	CA           string    `json:"ca,omitempty"` // letsencrypt | zerossl | staging
	Status       string    `json:"status"`
	NotBefore    time.Time `json:"not_before,omitempty"`
	NotAfter     time.Time `json:"not_after,omitempty"`
	SANActual    []string  `json:"san_actual,omitempty"`
	SANOK        bool      `json:"san_ok"`
	PublishShare bool      `json:"publish_share"`
	LastError    string    `json:"last_error,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Site 是一个反向代理站点。
type Site struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	Enabled        bool       `json:"enabled"`
	Host           string     `json:"host"`
	Port           int        `json:"port"`      // HTTPS 监听端口，通常 443
	HTTPPort       int        `json:"http_port"` // 0 = 不开 HTTP 跳转；>0 = 在该端口收到请求时 308 到 HTTPS
	Upstreams      []Upstream `json:"upstreams"`
	LB             string     `json:"lb"`
	Health         *Health    `json:"health,omitempty"`
	TLS            TLSBinding `json:"tls"`
	HSTS           bool       `json:"hsts"`
	HSTSMaxAge     int        `json:"hsts_max_age"`
	HSTSSubdomains bool       `json:"hsts_subdomains"`
	BodyLimitMB    int        `json:"body_limit_mb"`
	ClientIPHeader string     `json:"client_ip_header"`
	WS             string     `json:"ws"`
	Routes         []Route    `json:"routes,omitempty"`
	ACL            *ACL       `json:"acl,omitempty"`
	RateLimit      *RateLimit `json:"rate_limit,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// Upstream 是一个上游地址。
type Upstream struct {
	URL    string `json:"url"` // http://127.0.0.1:8000 或 https://192.168.6.9:8443
	Weight int    `json:"weight"`
}

// Health 是主动健康检查。
type Health struct {
	Path     string `json:"path"`
	Interval string `json:"interval"` // 形如 30s
	Timeout  string `json:"timeout"`  // 形如 5s
	Expect   int    `json:"expect"`   // 期望状态码
}

// TLSBinding 决定该站点用哪张证书。
type TLSBinding struct {
	Mode   string `json:"mode"` // auto | pinned
	CertID string `json:"cert_id,omitempty"`
}

// Route 是路径前缀分流。
type Route struct {
	Path      string     `json:"path"` // 必须以 / 开头，支持 /a 与 /a/*
	Upstreams []Upstream `json:"upstreams"`
}

// ACL 是 IP 允许/拒绝表。
type ACL struct {
	Mode  string   `json:"mode"` // allow | deny
	CIDRs []string `json:"cidrs"`
}

// RateLimit 是限流（可选模块，默认关）。
type RateLimit struct {
	RPS   int `json:"rps"`
	Burst int `json:"burst"`
}

// Default 返回出厂状态。
func Default() *State {
	return &State{
		SchemaVersion: SchemaVersion,
		Settings: Settings{
			RenewDays:    30,
			LogKeepDays:  14,
			PublishShare: false,
			Notify:       Notify{OnFail: true},
		},
	}
}

// Normalize 补齐默认值并统一大小写，保证同一份输入总是得到同一份输出。
func (s *State) Normalize() {
	if s.SchemaVersion == 0 {
		s.SchemaVersion = SchemaVersion
	}
	if s.Settings.RenewDays < 7 || s.Settings.RenewDays > 60 {
		s.Settings.RenewDays = 30
	}
	if s.Settings.LogKeepDays < 1 || s.Settings.LogKeepDays > 365 {
		s.Settings.LogKeepDays = 14
	}
	if s.Settings.AgentPort < 1024 || s.Settings.AgentPort > 65535 {
		s.Settings.AgentPort = 18790
	}
	if s.Settings.AgentIssuePerHour == 0 {
		s.Settings.AgentIssuePerHour = 5
	}
	s.Settings.ACMEEmail = strings.TrimSpace(s.Settings.ACMEEmail)

	for i := range s.Credentials {
		c := &s.Credentials[i]
		c.Name = strings.TrimSpace(c.Name)
		c.Provider = strings.ToLower(strings.TrimSpace(c.Provider))
	}
	for i := range s.Certificates {
		c := &s.Certificates[i]
		c.Names = NormalizeNames(c.Names)
		c.Source = strings.ToLower(strings.TrimSpace(c.Source))
	}
	for i := range s.Sites {
		st := &s.Sites[i]
		st.Host = strings.ToLower(strings.TrimSpace(st.Host))
		st.ClientIPHeader = strings.ToLower(strings.TrimSpace(st.ClientIPHeader))
		st.WS = strings.ToLower(strings.TrimSpace(st.WS))
		st.LB = strings.ToLower(strings.TrimSpace(st.LB))
		if st.BodyLimitMB == 0 {
			st.BodyLimitMB = 525
		}
		if st.ClientIPHeader == "" {
			st.ClientIPHeader = IPHeaderForwardedFor
		}
		if st.WS == "" {
			st.WS = WSAuto
		}
		if st.LB == "" {
			st.LB = LBDefault
		}
		if st.HSTSMaxAge == 0 {
			st.HSTSMaxAge = 31536000
		}
		for j := range st.Upstreams {
			st.Upstreams[j].URL = strings.TrimSpace(st.Upstreams[j].URL)
			if st.Upstreams[j].Weight <= 0 {
				st.Upstreams[j].Weight = 1
			}
		}
		for j := range st.Routes {
			st.Routes[j].Path = strings.TrimSpace(st.Routes[j].Path)
		}
	}
}

// NormalizeNames 去重、小写、去空格，并保证裸域排在通配符前（展示顺序稳定）。
func NormalizeNames(names []string) []string {
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, n := range names {
		n = strings.ToLower(strings.TrimSpace(n))
		n = strings.TrimSuffix(n, ".")
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.HasPrefix(out[j], "*.") && !strings.HasPrefix(out[i], "*.")
	})
	return out
}

// Validate 校验全局状态；返回的错误会直接显示给用户，所以要写人话。
func (s *State) Validate() error {
	if s.SchemaVersion != SchemaVersion {
		return fmt.Errorf("state.json 的 schema_version=%d，本版本只支持 %d", s.SchemaVersion, SchemaVersion)
	}
	if e := strings.TrimSpace(s.Settings.ACMEEmail); e != "" && !strings.Contains(e, "@") {
		return errors.New("ACME 邮箱格式不正确")
	}
	if s.Settings.AgentAPI && (s.Settings.AgentPort < 1024 || s.Settings.AgentPort > 65535) {
		return fmt.Errorf("agent 接口端口 %d 越界（1024–65535）", s.Settings.AgentPort)
	}
	if s.Settings.AgentIssuePerHour > 100 {
		return errors.New("agent 每小时签发上限不应超过 100")
	}
	credIDs := make(map[string]bool, len(s.Credentials))
	for _, c := range s.Credentials {
		if c.ID == "" {
			return errors.New("存在 ID 为空的 DNS 凭据")
		}
		if credIDs[c.ID] {
			return fmt.Errorf("DNS 凭据 ID 重复：%s", c.ID)
		}
		credIDs[c.ID] = true
		if c.Name == "" {
			return fmt.Errorf("DNS 凭据 %s 缺少名称", c.ID)
		}
		switch c.Provider {
		case "cloudflare", "aliyun", "tencentcloud":
		default:
			return fmt.Errorf("DNS 凭据 %s 的服务商不支持：%s", c.Name, c.Provider)
		}
	}
	certIDs := make(map[string]bool, len(s.Certificates))
	for _, c := range s.Certificates {
		if c.ID == "" || certIDs[c.ID] {
			return fmt.Errorf("证书 ID 为空或重复：%q", c.ID)
		}
		certIDs[c.ID] = true
		if len(c.Names) == 0 {
			return fmt.Errorf("证书 %s 至少需要一个域名", c.Name)
		}
		for _, n := range c.Names {
			// ACME 证书必须能走 DNS-01（要求公网域名）；自签/导入允许单级主机名
			v := ValidateName
			if c.Source != SourceACME {
				v = ValidateHostname
			}
			if err := v(n); err != nil {
				return fmt.Errorf("证书 %s：%w", c.Name, err)
			}
		}
		if c.Source == SourceACME {
			if c.CredentialID == "" {
				return fmt.Errorf("证书 %s 是 ACME 签发，必须指定 DNS 凭据", c.Name)
			}
			if !credIDs[c.CredentialID] {
				return fmt.Errorf("证书 %s 引用了不存在的凭据 %s", c.Name, c.CredentialID)
			}
		}
	}
	// 站点：host:port 唯一，是“手动指定证书”能生效的前提。
	// 这里按小写比较，避免调用方忘记 Normalize 就漏掉大小写变体的冲突。
	seenHostPort := make(map[string]string, len(s.Sites))
	for _, st := range s.Sites {
		if err := st.Validate(); err != nil {
			return fmt.Errorf("站点 %s：%w", displayName(st.Name, st.Host), err)
		}
		key := fmt.Sprintf("%s:%d", strings.ToLower(st.Host), st.Port)
		if other, ok := seenHostPort[key]; ok {
			return fmt.Errorf("站点 %s 与站点 %s 的 %s 冲突", displayName(st.Name, st.Host), other, key)
		}
		seenHostPort[key] = displayName(st.Name, st.Host)
		if st.TLS.Mode == "pinned" && st.TLS.CertID != "" && !certIDs[st.TLS.CertID] {
			return fmt.Errorf("站点 %s 绑定了不存在的证书 %s", displayName(st.Name, st.Host), st.TLS.CertID)
		}
	}
	return nil
}

// Validate 校验单个站点。
func (s *Site) Validate() error {
	if s.Name == "" {
		return errors.New("缺少名称")
	}
	if err := ValidateHostname(s.Host); err != nil {
		return err
	}
	if strings.HasPrefix(s.Host, "*.") {
		return errors.New("站点域名不能是通配符（通配符只用于证书）")
	}
	if s.Port < 1 || s.Port > 65535 {
		return fmt.Errorf("端口 %d 越界", s.Port)
	}
	if s.HTTPPort < 0 || s.HTTPPort > 65535 {
		return fmt.Errorf("HTTP 跳转端口 %d 越界", s.HTTPPort)
	}
	if s.HTTPPort != 0 && s.HTTPPort == s.Port {
		return errors.New("HTTP 跳转端口不能与 HTTPS 端口相同")
	}
	if len(s.Upstreams) == 0 {
		return errors.New("至少需要一个上游地址")
	}
	for _, u := range s.Upstreams {
		if err := validateUpstream(u.URL); err != nil {
			return err
		}
	}
	if s.BodyLimitMB < 0 || s.BodyLimitMB > 10240 {
		return fmt.Errorf("请求体上限 %dMB 越界（0–10240）", s.BodyLimitMB)
	}
	// 空串表示“用默认值”，由 Normalize 补齐；校验不强制归一化顺序。
	switch s.ClientIPHeader {
	case "", IPHeaderForwardedFor, IPHeaderRealIP, IPHeaderNone:
	default:
		return fmt.Errorf("客户端 IP 头取值非法：%q", s.ClientIPHeader)
	}
	switch s.WS {
	case "", WSAuto, WSOff:
	default:
		return fmt.Errorf("WebSocket 取值非法：%q", s.WS)
	}
	switch s.LB {
	case "", "round_robin", "weighted_round_robin", "least_conn", "ip_hash", "first":
	default:
		return fmt.Errorf("负载均衡策略非法：%q", s.LB)
	}
	if s.HSTS && (s.HSTSMaxAge < 0) {
		return errors.New("HSTS max-age 不能为负")
	}
	if s.Health != nil {
		if !strings.HasPrefix(s.Health.Path, "/") {
			return errors.New("健康检查路径必须以 / 开头")
		}
		if _, err := ParseDuration(s.Health.Interval, 30*time.Second); err != nil {
			return fmt.Errorf("健康检查间隔：%w", err)
		}
		if _, err := ParseDuration(s.Health.Timeout, 5*time.Second); err != nil {
			return fmt.Errorf("健康检查超时：%w", err)
		}
	}
	for _, r := range s.Routes {
		if !strings.HasPrefix(r.Path, "/") {
			return fmt.Errorf("路径分流 %q 必须以 / 开头", r.Path)
		}
		if len(r.Upstreams) == 0 {
			return fmt.Errorf("路径分流 %q 缺少上游", r.Path)
		}
		for _, u := range r.Upstreams {
			if err := validateUpstream(u.URL); err != nil {
				return fmt.Errorf("路径分流 %q：%w", r.Path, err)
			}
		}
	}
	if s.ACL != nil && len(s.ACL.CIDRs) > 0 {
		switch s.ACL.Mode {
		case "allow", "deny":
		default:
			return fmt.Errorf("IP 白/黑名单模式非法：%q", s.ACL.Mode)
		}
		for _, c := range s.ACL.CIDRs {
			if _, _, err := net.ParseCIDR(strings.TrimSpace(c)); err != nil {
				if net.ParseIP(strings.TrimSpace(c)) == nil {
					return fmt.Errorf("非法的 CIDR 或 IP：%q", c)
				}
			}
		}
	}
	return nil
}

// IsInternalHost 判断是否为"内部主机名"：单级名（localhost、nas、my-nas）。
//
// 这类站点往往承载系统流量（fnOS FN Connect 本地跳的 SNI/Host 就是 localhost），
// 删除后果是整条外部链路下线，且存在原因对普通用户不可见——删除防护要基于此判定。
func IsInternalHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(host, ".")))
	if h == "" {
		return false
	}
	return !strings.Contains(h, ".")
}

// ValidateName 校验公网域名（ACME 签发用）。
//
// 严格要求至少两级：Let's Encrypt 这类 CA 无法为单级名（如 localhost）签发证书，
// DNS-01 也要求域托管在公网 DNS 上。单级主机名请用 ValidateHostname。
func ValidateName(name string) error {
	return validateName(name, true)
}

// ValidateHostname 校验主机名：允许单级名（localhost、nas、my-nas）。
//
// TLS 的 SNI / HTTP 的 Host 匹配是纯字符串比对，与"是不是公网域名"无关。
// fnOS 的 FN Connect 本地跳 TLS ClientHello 里 SNI 就是 localhost，
// 任何在这条流量上做 TLS 终结的网关都必须能配 host=localhost 的站点与证书。
func ValidateHostname(name string) error {
	return validateName(name, false)
}

func validateName(name string, requireDot bool) error {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return errors.New("主机名不能为空")
	}
	if strings.Contains(n, "/") || strings.Contains(n, " ") || strings.Contains(n, ":") {
		return fmt.Errorf("非法主机名：%q", name)
	}
	trimmed := strings.TrimPrefix(n, "*.")
	if requireDot && !strings.Contains(trimmed, ".") {
		return fmt.Errorf("%q 不是有效域名（需要至少两级；单级主机名如 localhost 请改用自签/导入证书）", name)
	}
	if strings.Contains(trimmed, "*") {
		return fmt.Errorf("通配符只能出现在最前面：%q", name)
	}
	for _, label := range strings.Split(trimmed, ".") {
		if label == "" || len(label) > 63 {
			return fmt.Errorf("非法主机名标签：%q", name)
		}
		if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return fmt.Errorf("主机名标签不能以 - 开头或结尾：%q", name)
		}
		for _, r := range label {
			if !(r == '-' || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
				return fmt.Errorf("主机名含非法字符：%q", name)
			}
		}
	}
	return nil
}

func validateUpstream(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("上游地址无法解析：%q", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("上游地址必须以 http:// 或 https:// 开头：%q", raw)
	}
	if u.Host == "" {
		return fmt.Errorf("上游地址缺少主机：%q", raw)
	}
	if u.Path != "" && u.Path != "/" {
		return fmt.Errorf("上游地址不应带路径：%q", raw)
	}
	return nil
}

// ParseDuration 解析 "30s"/"5s" 这类短格式，空串返回默认值。
func ParseDuration(s string, def time.Duration) (time.Duration, error) {
	if strings.TrimSpace(s) == "" {
		return def, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("时长格式不正确（示例 30s、5s、1m）：%q", s)
	}
	if d <= 0 {
		return 0, fmt.Errorf("时长必须为正：%q", s)
	}
	return d, nil
}

func displayName(name, host string) string {
	if name != "" {
		return name
	}
	return host
}

// Covers 判断证书标识 name 是否覆盖主机 host（用于站点与证书匹配、UI 提示）。
// 返回 0 = 完全匹配，1 = 通配符覆盖，-1 = 不覆盖。
func Covers(name, host string) int {
	name, host = strings.ToLower(name), strings.ToLower(host)
	if name == host {
		return 0
	}
	if net.ParseIP(host) != nil {
		return -1
	}
	if rest, ok := strings.CutPrefix(name, "*."); ok {
		// 通配符只覆盖一级
		if _, parent, ok := strings.Cut(host, "."); ok && parent == rest {
			return 1
		}
	}
	return -1
}

// CertCoversHost 判断一张证书是否覆盖某主机。
func (c Certificate) CertCoversHost(host string) bool {
	for _, n := range append(append([]string{}, c.Names...), c.SANActual...) {
		if Covers(n, host) >= 0 {
			return true
		}
	}
	return false
}

// FindSite 按 ID 找站点。
func (s *State) FindSite(id string) (*Site, int) {
	for i := range s.Sites {
		if s.Sites[i].ID == id {
			return &s.Sites[i], i
		}
	}
	return nil, -1
}

// FindCertificate 按 ID 找证书。
func (s *State) FindCertificate(id string) (*Certificate, int) {
	for i := range s.Certificates {
		if s.Certificates[i].ID == id {
			return &s.Certificates[i], i
		}
	}
	return nil, -1
}

// FindCredential 按 ID 找凭据。
func (s *State) FindCredential(id string) (*Credential, int) {
	for i := range s.Credentials {
		if s.Credentials[i].ID == id {
			return &s.Credentials[i], i
		}
	}
	return nil, -1
}

// HostsUsingCert 返回绑定了该证书（pinned）的站点 host 列表，用于阻止“删证书删坏站点”。
func (s *State) HostsUsingCert(certID string) []string {
	var out []string
	for _, st := range s.Sites {
		if st.TLS.Mode == "pinned" && st.TLS.CertID == certID {
			out = append(out, st.Host)
		}
	}
	return out
}

// EnabledPorts 返回启用站点占用的监听端口（去重升序），供状态展示与端口冲突检测。
func (s *State) EnabledPorts() []int {
	seen := map[int]bool{}
	var out []int
	for _, site := range s.Sites {
		if !site.Enabled {
			continue
		}
		for _, p := range []int{site.Port, site.HTTPPort} {
			if p > 0 && !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	sort.Ints(out)
	return out
}
