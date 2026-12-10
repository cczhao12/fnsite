package acme

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/libdns/alidns"
	"github.com/libdns/cloudflare"
	"github.com/libdns/libdns"
	"github.com/libdns/tencentcloud"
)

// dnsProvider 是 libdns 的追加/删除两个能力，ACM E 的 DNS-01 只需要这两个。
type dnsProvider interface {
	libdns.RecordAppender
	libdns.RecordDeleter
}

// FieldSpec 描述一家服务商需要的凭据字段，供 UI 渲染表单与校验。
type FieldSpec struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Secret   bool   `json:"secret"`
	Required bool   `json:"required"`
	Hint     string `json:"hint"`
}

// ProviderSpec 是一家服务商的完整描述。
type ProviderSpec struct {
	Name    string      `json:"name"`
	Label   string      `json:"label"`
	Fields  []FieldSpec `json:"fields"`
	DocHint string      `json:"doc_hint"`
}

// Providers 返回支持的服务商清单（顺序即 UI 顺序）。
func Providers() []ProviderSpec {
	return []ProviderSpec{
		{
			Name: "cloudflare", Label: "Cloudflare",
			DocHint: "建议用 scoped API Token（cfat_ 开头），权限 Zone → DNS → Edit，区域限定到目标域。",
			Fields: []FieldSpec{
				{Key: "api_token", Label: "API Token", Secret: true, Required: true, Hint: "Zone → DNS → Edit"},
			},
		},
		{
			Name: "aliyun", Label: "阿里云",
			DocHint: "RAM 子账号即可，权限 AliyunDNSFullAccess（或只授目标域解析记录读写）。",
			Fields: []FieldSpec{
				{Key: "access_key_id", Label: "AccessKey ID", Secret: false, Required: true},
				{Key: "access_key_secret", Label: "AccessKey Secret", Secret: true, Required: true},
			},
		},
		{
			Name: "tencentcloud", Label: "腾讯云 DNSPod",
			DocHint: "使用 DNSPod 的 SecretId / SecretKey，建议只授目标域名解析权限。",
			Fields: []FieldSpec{
				{Key: "secret_id", Label: "SecretId", Secret: false, Required: true},
				{Key: "secret_key", Label: "SecretKey", Secret: true, Required: true},
			},
		},
	}
}

// newDNSProvider 用明文凭据构造 libdns provider；缺字段直接报人话错误。
func newDNSProvider(name string, fields map[string]string) (dnsProvider, error) {
	get := func(k string) string { return strings.TrimSpace(fields[k]) }
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "cloudflare":
		token := get("api_token")
		if token == "" {
			return nil, errors.New("Cloudflare 需要 API Token")
		}
		return &cloudflare.Provider{APIToken: token, ZoneToken: get("zone_token")}, nil
	case "aliyun":
		id, secret := get("access_key_id"), get("access_key_secret")
		if id == "" || secret == "" {
			return nil, errors.New("阿里云需要 AccessKey ID 与 AccessKey Secret")
		}
		return &alidns.Provider{CredentialInfo: alidns.CredentialInfo{
			AccessKeyID: id, AccessKeySecret: secret, RegionID: get("region_id"),
		}}, nil
	case "tencentcloud":
		id, key := get("secret_id"), get("secret_key")
		if id == "" || key == "" {
			return nil, errors.New("腾讯云需要 SecretId 与 SecretKey")
		}
		return &tencentcloud.Provider{SecretId: id, SecretKey: key, Region: get("region")}, nil
	case "":
		return nil, errors.New("没有选择 DNS 服务商")
	default:
		return nil, fmt.Errorf("不支持的 DNS 服务商：%s", name)
	}
}

// TestCredential 做一次真实但无副作用的连通性测试：
// 在目标域下写一条 _fnsite-selftest TXT，再立刻删掉。
//
// 之所以不只看“能不能列出域名”，是因为签发只需要写记录的权限，
// 读权限通过不代表写得进去（本方案实测过这种「能读不能写」的 token）。
func (m *Manager) TestCredential(ctx context.Context, providerName string, fields map[string]string, domain string) (time.Duration, error) {
	provider, err := newDNSProvider(providerName, fields)
	if err != nil {
		return 0, err
	}
	fqdn := "_fnsite-selftest." + strings.TrimSuffix(strings.TrimPrefix(domain, "*."), ".")
	zone, err := findZone(ctx, fqdn, m.opts.Resolvers)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	rec := libdns.TXT{Name: libdns.RelativeName(fqdn, zone), Text: "fnsite-selftest", TTL: 60 * time.Second}
	added, err := provider.AppendRecords(ctx, zone, []libdns.Record{rec})
	if err != nil {
		return 0, fmt.Errorf("写入测试记录失败（通常是没有 DNS 写权限）：%w", err)
	}
	latency := time.Since(start)
	dctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, derr := provider.DeleteRecords(dctx, zone, added); derr != nil {
		return latency, fmt.Errorf("测试记录已写入但删除失败，请到 %s 手动删除一条 TXT：%w", fqdn, derr)
	}
	return latency, nil
}
