package caddycfg

import (
	"encoding/json"
	"testing"

	"fnsite/internal/model"
)

func baseState() *model.State {
	st := model.Default()
	st.Certificates = append(st.Certificates, model.Certificate{
		ID: "cert1", Name: "主域", Source: model.SourceACME,
		Names: []string{"example.com", "*.example.com"}, Status: model.CertValid,
	})
	st.Sites = append(st.Sites, model.Site{
		ID: "s1", Name: "vw", Enabled: true, Host: "vv.example.com", Port: 443,
		Upstreams:   []model.Upstream{{URL: "http://127.0.0.1:8000", Weight: 1}},
		BodyLimitMB: 525, ClientIPHeader: model.IPHeaderForwardedFor, WS: model.WSAuto,
		LB: model.LBDefault, HSTSMaxAge: 31536000,
	})
	return st
}

func build(t *testing.T, st *model.State, opt Options) map[string]any {
	t.Helper()
	b, err := Build(st, opt)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("生成的配置不是合法 JSON：%v", err)
	}
	return out
}

func dig(t *testing.T, v any, path ...string) any {
	t.Helper()
	cur := v
	for _, p := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			t.Fatalf("路径 %v 处不是对象: %#v", path, cur)
		}
		nxt, ok := m[p]
		if !ok {
			t.Fatalf("缺少字段 %v（到 %q 为止）", path, p)
		}
		cur = nxt
	}
	return cur
}

func TestBuildSingleSite(t *testing.T) {
	st := baseState()
	cfg := build(t, st, Options{
		AccessLog: "/data/logs/access.jsonl",
		CertFiles: func(string) (string, string, bool) {
			return "/data/certs/cert1/fullchain.pem", "/data/certs/cert1/privkey.pem", true
		},
	})

	if dig(t, cfg, "admin", "disabled") != true {
		t.Fatal("必须关闭 Caddy 自带 admin API")
	}
	srv, ok := dig(t, cfg, "apps", "http", "servers").(map[string]any)["s443"].(map[string]any)
	if !ok {
		t.Fatal("缺少 s443 server")
	}
	if got := srv["listen"].([]any)[0]; got != ":443" {
		t.Fatalf("监听地址应为 :443，实际 %v", got)
	}
	if dig(t, srv, "automatic_https", "disable") != true {
		t.Fatal("必须关闭自动 HTTPS（证书由我们自己管）")
	}
	if _, ok := srv["logs"]; !ok {
		t.Fatal("应配置访问日志")
	}
	files := dig(t, cfg, "apps", "tls", "certificates", "load_files").([]any)
	if len(files) != 1 {
		t.Fatalf("应加载 1 张证书，实际 %d", len(files))
	}
	if files[0].(map[string]any)["certificate"] != "/data/certs/cert1/fullchain.pem" {
		t.Fatal("证书路径不正确")
	}
}

func TestBuildProxyDetails(t *testing.T) {
	st := baseState()
	s := &st.Sites[0]
	s.HSTS = true
	s.HSTSSubdomains = true
	s.Health = &model.Health{Path: "/alive", Interval: "30s", Timeout: "5s", Expect: 200}
	s.ACL = &model.ACL{Mode: "allow", CIDRs: []string{"192.168.6.0/24"}}

	cfg := build(t, st, Options{})
	route := dig(t, cfg, "apps", "http", "servers").(map[string]any)["s443"].(map[string]any)["routes"].([]any)[0].(map[string]any)

	host := dig(t, route, "match").([]any)[0].(map[string]any)["host"].([]any)[0]
	if host != "vv.example.com" {
		t.Fatalf("host 匹配不正确：%v", host)
	}
	handle := route["handle"].([]any)
	// headers → request_body → subroute
	if dig(t, handle[0], "handler") != "headers" {
		t.Fatalf("首个 handler 应是 headers，实际 %v", dig(t, handle[0], "handler"))
	}
	hsts := dig(t, handle[0], "response", "set").(map[string]any)["Strict-Transport-Security"].([]any)[0]
	if hsts != "max-age=31536000; includeSubDomains" {
		t.Fatalf("HSTS 值不正确：%v", hsts)
	}
	if got := dig(t, handle[1], "max_size").(float64); int64(got) != 525*1024*1024 {
		t.Fatalf("请求体上限不正确：%v", got)
	}
	inner := dig(t, handle[2], "routes").([]any)
	// ws=auto 时不应有阻断路由，第一条应是 ACL 403
	acl := inner[0].(map[string]any)
	if dig(t, acl, "handle").([]any)[0].(map[string]any)["status_code"].(float64) != 403 {
		t.Fatal("ACL 应生成 403")
	}
	match := dig(t, acl, "match").([]any)[0].(map[string]any)
	if _, ok := match["not"]; !ok {
		t.Fatal("白名单模式应使用 not(remote_ip) 匹配")
	}
	proxy := inner[len(inner)-1].(map[string]any)["handle"].([]any)[0].(map[string]any)
	if dig(t, proxy, "handler") != "reverse_proxy" {
		t.Fatal("默认路由应是 reverse_proxy")
	}
	if dig(t, proxy, "upstreams").([]any)[0].(map[string]any)["dial"] != "127.0.0.1:8000" {
		t.Fatal("上游 dial 不正确")
	}
	if _, ok := proxy["health_checks"]; !ok {
		t.Fatal("应生成健康检查配置")
	}
	xff := dig(t, proxy, "headers", "request", "set").(map[string]any)["X-Forwarded-For"].([]any)[0]
	if xff != "{http.request.remote.host}" {
		t.Fatalf("X-Forwarded-For 应被覆盖为真实来源，实际 %v", xff)
	}
}

func TestBuildPathRoutesOrderAndTerminal(t *testing.T) {
	st := baseState()
	st.Sites[0].Routes = []model.Route{
		{Path: "/a/*", Upstreams: []model.Upstream{{URL: "http://127.0.0.1:9001", Weight: 1}}},
		{Path: "/aa/b/*", Upstreams: []model.Upstream{{URL: "http://127.0.0.1:9002", Weight: 1}}},
	}
	cfg := build(t, st, Options{})
	route := dig(t, cfg, "apps", "http", "servers").(map[string]any)["s443"].(map[string]any)["routes"].([]any)[0].(map[string]any)
	h := dig(t, route, "handle").([]any)
	inner := h[len(h)-1].(map[string]any)["routes"].([]any)
	first := inner[0].(map[string]any)
	if first["terminal"] != true {
		t.Fatal("路径分流必须 terminal，否则会继续落到默认上游")
	}
	path := dig(t, first, "match").([]any)[0].(map[string]any)["path"].([]any)[0]
	if path != "/aa/b/*" {
		t.Fatalf("更长的前缀应排在前面，实际第一条是 %v", path)
	}
}

func TestWSDisabledBlocksUpgrade(t *testing.T) {
	st := baseState()
	st.Sites[0].WS = model.WSOff
	cfg := build(t, st, Options{})
	route := dig(t, cfg, "apps", "http", "servers").(map[string]any)["s443"].(map[string]any)["routes"].([]any)[0].(map[string]any)
	inner := dig(t, route, "handle").([]any)[len(dig(t, route, "handle").([]any))-1].(map[string]any)["routes"].([]any)
	first := inner[0].(map[string]any)
	if dig(t, first, "handle").([]any)[0].(map[string]any)["status_code"].(float64) != 400 {
		t.Fatal("关闭 WebSocket 时应拒绝 Upgrade 请求")
	}
}

func TestHTTPRedirectServer(t *testing.T) {
	st := baseState()
	st.Sites[0].HTTPPort = 8080
	cfg := build(t, st, Options{})
	srv := dig(t, cfg, "apps", "http", "servers").(map[string]any)["h8080"].(map[string]any)
	if srv["listen"].([]any)[0] != ":8080" {
		t.Fatal("跳转 server 监听端口不正确")
	}
	loc := dig(t, srv, "routes").([]any)[0].(map[string]any)["handle"].([]any)[0].(map[string]any)["headers"].(map[string]any)["Location"].([]any)[0]
	if loc != "https://vv.example.com{http.request.uri}" {
		t.Fatalf("跳转目标不正确：%v", loc)
	}

	// 非 443 的 HTTPS 端口要在跳转里带上端口
	st.Sites[0].Port = 8443
	cfg = build(t, st, Options{})
	loc = dig(t, cfg, "apps", "http", "servers").(map[string]any)["h8080"].(map[string]any)["routes"].([]any)[0].(map[string]any)["handle"].([]any)[0].(map[string]any)["headers"].(map[string]any)["Location"].([]any)[0]
	if loc != "https://vv.example.com:8443{http.request.uri}" {
		t.Fatalf("非 443 跳转应带端口：%v", loc)
	}
}

func TestPinnedCertLimitsPool(t *testing.T) {
	st := baseState()
	// 再加一张也覆盖同一 host 的证书；站点绑定第一张
	st.Certificates = append(st.Certificates, model.Certificate{
		ID: "cert2", Name: "备用", Source: model.SourceUpload,
		Names: []string{"vv.example.com"}, Status: model.CertValid,
	})
	st.Sites[0].TLS = model.TLSBinding{Mode: "pinned", CertID: "cert1"}

	cfg := build(t, st, Options{
		CertFiles: func(id string) (string, string, bool) { return "/c/" + id + ".pem", "/c/" + id + ".key", true },
	})
	files := dig(t, cfg, "apps", "tls", "certificates", "load_files").([]any)
	if len(files) != 1 {
		t.Fatalf("绑定证书后池里只应有 1 张，实际 %d（会导致 Caddy 选错证书）", len(files))
	}
}

func TestAutoPickPrefersExactMatch(t *testing.T) {
	st := baseState()
	st.Certificates = append(st.Certificates, model.Certificate{
		ID: "exact", Name: "精确", Source: model.SourceUpload,
		Names: []string{"vv.example.com"}, Status: model.CertValid,
	})
	cfg := build(t, st, Options{
		CertFiles: func(id string) (string, string, bool) { return "/c/" + id + ".pem", "/c/" + id + ".key", true },
	})
	files := dig(t, cfg, "apps", "tls", "certificates", "load_files").([]any)
	if len(files) != 1 || files[0].(map[string]any)["certificate"] != "/c/exact.pem" {
		t.Fatalf("自动匹配应选完全匹配的证书，实际 %#v", files)
	}
}

func TestDisabledSiteAndPendingCertExcluded(t *testing.T) {
	st := baseState()
	st.Sites[0].Enabled = false
	st.Certificates[0].Status = model.CertPending
	cfg := build(t, st, Options{
		CertFiles: func(id string) (string, string, bool) { return "/c/" + id + ".pem", "/c/" + id + ".key", true },
	})
	servers := dig(t, cfg, "apps", "http", "servers").(map[string]any)
	if len(servers) != 0 {
		t.Fatalf("停用的站点不应生成 server，实际 %d 个", len(servers))
	}
	if _, ok := cfg["apps"].(map[string]any)["tls"]; ok {
		t.Fatal("未签发的证书不应被加载")
	}
}

func TestMultiplePortsProduceSeparateServers(t *testing.T) {
	st := baseState()
	st.Sites = append(st.Sites, model.Site{
		ID: "s2", Name: "other", Enabled: true, Host: "nas.example.com", Port: 8443,
		Upstreams:   []model.Upstream{{URL: "https://192.168.6.9:5001", Weight: 1}},
		BodyLimitMB: 10, ClientIPHeader: model.IPHeaderNone, WS: model.WSAuto, LB: model.LBDefault,
	})
	cfg := build(t, st, Options{})
	servers := dig(t, cfg, "apps", "http", "servers").(map[string]any)
	if _, ok := servers["s443"]; !ok {
		t.Fatal("缺少 s443")
	}
	srv8443, ok := servers["s8443"].(map[string]any)
	if !ok {
		t.Fatal("缺少 s8443")
	}
	route := srv8443["routes"].([]any)[0].(map[string]any)
	proxy := dig(t, route, "handle").([]any)[len(dig(t, route, "handle").([]any))-1].(map[string]any)["routes"].([]any)[0].(map[string]any)["handle"].([]any)[0].(map[string]any)
	up := dig(t, proxy, "upstreams").([]any)[0].(map[string]any)
	if up["dial"] != "192.168.6.9:5001" {
		t.Fatalf("https 上游 dial 不正确：%v", up["dial"])
	}
	if _, ok := up["transport"]; !ok {
		t.Fatal("https 上游必须带 TLS transport")
	}
	if _, ok := proxy["headers"]; ok {
		t.Fatal("ClientIPHeader=none 时不应注入转发头")
	}
}

// 每个端口最后应有一条"未匹配就 403"的兜底路由：
// 防止 SNI 命中泛域名证书但 Host 没有站点时返回空响应。
func TestFallbackRouteIsLast(t *testing.T) {
	st := baseState()
	st.Sites = append(st.Sites, model.Site{
		ID: "s2", Name: "other", Enabled: true, Host: "other.example.com", Port: 443,
		Upstreams: []model.Upstream{{URL: "http://127.0.0.1:9001", Weight: 1}},
		TLS:       model.TLSBinding{Mode: "auto"}, ClientIPHeader: model.IPHeaderNone,
		WS: model.WSAuto, LB: model.LBDefault, BodyLimitMB: 10,
	})
	cfg := build(t, st, Options{})
	routes := dig(t, cfg, "apps", "http", "servers").(map[string]any)["s443"].(map[string]any)["routes"].([]any)
	last := routes[len(routes)-1].(map[string]any)
	if _, hasMatch := last["match"]; hasMatch {
		t.Fatal("兜底路由不应带 match（要能匹配任何未命中 Host）")
	}
	code := dig(t, last, "handle").([]any)[0].(map[string]any)["status_code"]
	if code.(float64) != 403 {
		t.Fatalf("兜底应返回 403，实际 %v", code)
	}
	if last["terminal"] != true {
		t.Fatal("兜底路由必须 terminal")
	}
}
