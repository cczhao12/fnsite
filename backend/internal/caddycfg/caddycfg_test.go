package caddycfg

import (
	"strconv"
	"testing"

	"sitestation/internal/model"
)

// 开了 mTLS 时 Caddy 会自动打开 strict_sni_host，用 IP 访问（没有 SNI）会被 421，所以 HTTPS server 要显式关掉。
func TestHTTPSServerDisablesStrictSNIHost(t *testing.T) {
	st := &model.State{Sites: []model.Site{{
		ID: "a", Host: "a.example.com", Proto: model.ProtoHTTPS, Port: 443,
		Kind: model.KindProxy, Upstream: "http://127.0.0.1:8080", Enabled: true,
	}}}
	servers, err := buildServers(st, nil, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	srv, ok := servers[model.ProtoHTTPS+strconv.Itoa(443)].(map[string]any)
	if !ok {
		t.Fatalf("没有 HTTPS server: %v", servers)
	}
	if v, ok := srv["strict_sni_host"].(bool); !ok || v {
		t.Fatalf("strict_sni_host = %v, 期望 false", srv["strict_sni_host"])
	}
}
