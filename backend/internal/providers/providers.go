// Package providers 是 DNS 服务商清单。新增一家服务商只需要在 All 里加一项，
// 再在 engine 里导入对应的 caddy-dns 插件。
package providers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Field struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Secret   bool   `json:"secret"` // 界面上默认显示成圆点
	Required bool   `json:"required"`
}

type Provider struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Fields []Field `json:"fields"`
	// caddy 把字段值转成 Caddy 的 dns provider 配置（"name" 由调用方补上）。
	caddy func(v map[string]string) map[string]any
	// probe 只读探测：确认凭据能用，返回能管理的域名（只用来判断是否为空）。
	probe func(ctx context.Context, v map[string]string) ([]string, error)
}

var All = []Provider{
	{
		ID:   "alidns",
		Name: "阿里云",
		Fields: []Field{
			{Key: "access_key_id", Label: "AccessKey ID", Required: true},
			{Key: "access_key_secret", Label: "AccessKey Secret", Secret: true, Required: true},
		},
		caddy: func(v map[string]string) map[string]any {
			return map[string]any{"access_key_id": v["access_key_id"], "access_key_secret": v["access_key_secret"]}
		},
		probe: probeAlidns,
	},
	{
		ID:   "tencentcloud",
		Name: "腾讯云 / DNSPod",
		Fields: []Field{
			{Key: "secret_id", Label: "SecretId", Required: true},
			{Key: "secret_key", Label: "SecretKey", Secret: true, Required: true},
		},
		// libdns/tencentcloud 的字段没有 json tag，键名就是 Go 字段名
		caddy: func(v map[string]string) map[string]any {
			return map[string]any{"SecretId": v["secret_id"], "SecretKey": v["secret_key"]}
		},
		probe: probeTencent,
	},
	{
		ID:   "cloudflare",
		Name: "Cloudflare",
		Fields: []Field{
			{Key: "api_token", Label: "API Token", Secret: true, Required: true},
		},
		caddy: func(v map[string]string) map[string]any {
			return map[string]any{"api_token": v["api_token"]}
		},
		probe: probeCloudflare,
	},
}

func Get(id string) (Provider, bool) {
	for _, p := range All {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

func (p Provider) Check(values map[string]string) error {
	for _, f := range p.Fields {
		if f.Required && strings.TrimSpace(values[f.Key]) == "" {
			return fmt.Errorf("%s 缺少 %s", p.Name, f.Label)
		}
	}
	return nil
}

// Clean 只保留清单里的字段，并去掉首尾空白。
func (p Provider) Clean(values map[string]string) map[string]string {
	out := map[string]string{}
	for _, f := range p.Fields {
		out[f.Key] = strings.TrimSpace(values[f.Key])
	}
	return out
}

func (p Provider) CaddyConfig(values map[string]string) (map[string]any, error) {
	if err := p.Check(values); err != nil {
		return nil, err
	}
	cfg := p.caddy(values)
	cfg["name"] = p.ID
	return cfg, nil
}

// Probe 能调通接口且至少能管理一个域名才算通过。
func (p Provider) Probe(ctx context.Context, values map[string]string) error {
	if err := p.Check(values); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	zones, err := p.probe(ctx, values)
	if err != nil {
		return err
	}
	if len(zones) == 0 {
		return errors.New("没有可管理的域名")
	}
	return nil
}
