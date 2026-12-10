// Package caddycfg 把 fnSite 的 state 翻译成 Caddy 的 JSON 配置。
//
// 这一层是纯函数：输入 model.State，输出 []byte（Caddy config），不碰磁盘、不碰网络，
// 因此可以完整单测——Caddy 配置写错在生产上表现为“站点全挂”，必须靠单测兜住。
package caddycfg

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"fnsite/internal/model"
)

// EventHandlerName 是注册到 Caddy events 的证书事件处理器名，
// 与 engine 里的模块 ID 必须一致（events.handlers.<name>）。
const EventHandlerName = "fnsite_cert_events"

// Options 是生成配置时需要的运行时信息。
type Options struct {
	// AccessLog 是访问日志文件路径；为空则不记录访问日志。
	AccessLog string
	// CertFiles 给出某张证书落盘后的 fullchain/privkey 路径；ok=false 表示还没签发好。
	CertFiles func(certID string) (certFile, keyFile string, ok bool)
}

// Build 生成完整的 Caddy 配置。
//
// 设计要点：
//   - 每个监听端口一个 server，同一端口上按 host 分流；
//   - 自动 HTTPS 关闭：证书由 admin 侧申请，这里只加载现成文件；
//   - 只加载「被站点引用或匹配到」的证书，保证“手动指定证书”真的生效（见 pickCerts）。
func Build(st *model.State, opt Options) ([]byte, error) {
	servers := map[string]any{}

	sites := enabledSites(st)
	byPort := map[int][]model.Site{}
	for _, s := range sites {
		byPort[s.Port] = append(byPort[s.Port], s)
	}
	ports := make([]int, 0, len(byPort))
	for p := range byPort {
		ports = append(ports, p)
	}
	sort.Ints(ports)

	for _, port := range ports {
		list := byPort[port]
		// 同一端口按 host 长度倒序：长的先匹配，避免子域被父域规则吃掉。
		sort.SliceStable(list, func(i, j int) bool { return len(list[i].Host) > len(list[j].Host) })
		routes := make([]any, 0, len(list)+1)
		for _, s := range list {
			routes = append(routes, siteRoute(s))
		}
		// 兜底：SNI 命中泛域名证书、但 Host 没有对应站点时，明确回 403，
		// 而不是给一个空响应（不泄密，但让人摸不着头脑，也容易被扫描器当成服务指纹）。
		routes = append(routes, fallbackRoute())
		srv := map[string]any{
			"listen":          []string{":" + strconv.Itoa(port)},
			"routes":          routes,
			"automatic_https": map[string]any{"disable": true, "disable_redirects": true},
			"tls_connection_policies": []any{
				map[string]any{"protocol_min": "tls1.2"},
			},
		}
		if opt.AccessLog != "" {
			// Caddy v2.11：server 上的 logs 只负责“是否记录 + 域名到 logger 的映射”，
			// 输出目的地（文件/滚动/编码）必须放在顶层 logging app 里。
			srv["logs"] = map[string]any{}
		}
		servers["s"+strconv.Itoa(port)] = srv
	}

	// HTTP → HTTPS 跳转：站点单独占用一个明文端口时才有意义
	// （80 被 fnOS 门户占用，本应用不抢 80）。
	httpServers := map[string]map[string]any{}
	for _, s := range sites {
		if s.HTTPPort <= 0 {
			continue
		}
		name := "h" + strconv.Itoa(s.HTTPPort)
		srv, ok := httpServers[name]
		if !ok {
			srv = map[string]any{
				"listen":          []string{":" + strconv.Itoa(s.HTTPPort)},
				"routes":          []any{},
				"automatic_https": map[string]any{"disable": true, "disable_redirects": true},
			}
			httpServers[name] = srv
		}
		srv["routes"] = append(srv["routes"].([]any), redirectRoute(s))
	}
	for k, v := range httpServers {
		servers[k] = v
	}

	apps := map[string]any{
		"http": map[string]any{
			"grace_period": "5s",
			"servers":      servers,
		},
	}
	if files := certFiles(st, opt); len(files) > 0 {
		apps["tls"] = map[string]any{
			"certificates": map[string]any{"load_files": files},
		}
	}
	cfg := map[string]any{
		"admin": map[string]any{"disabled": true},
		"apps":  apps,
	}
	if opt.AccessLog != "" {
		cfg["logging"] = accessLog(opt.AccessLog)
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("序列化 Caddy 配置失败：%w", err)
	}
	return b, nil
}

func enabledSites(st *model.State) []model.Site {
	out := make([]model.Site, 0, len(st.Sites))
	for _, s := range st.Sites {
		if s.Enabled {
			out = append(out, s)
		}
	}
	return out
}

// siteRoute 生成一个站点的路由：响应头/请求体限制 → 访问控制 → 路径分流 / 默认上游。
func siteRoute(s model.Site) map[string]any {
	inner := []any{}
	if s.WS == model.WSOff {
		inner = append(inner, blockUpgradeRoute())
	}
	if acl := aclRoute(s); acl != nil {
		inner = append(inner, acl)
	}
	routes := append([]model.Route{}, s.Routes...)
	sort.SliceStable(routes, func(i, j int) bool { return len(routes[i].Path) > len(routes[j].Path) })
	for _, r := range routes {
		inner = append(inner, map[string]any{
			"match":    []any{map[string]any{"path": []string{r.Path}}},
			"handle":   []any{proxyHandler(s, r.Upstreams)},
			"terminal": true,
		})
	}
	inner = append(inner, map[string]any{
		"handle":   []any{proxyHandler(s, s.Upstreams)},
		"terminal": true,
	})

	handle := []any{}
	if hdr := responseHeaders(s); len(hdr) > 0 {
		handle = append(handle, map[string]any{
			"handler":  "headers",
			"response": map[string]any{"set": hdr},
		})
	}
	if s.BodyLimitMB > 0 {
		handle = append(handle, map[string]any{
			"handler":  "request_body",
			"max_size": int64(s.BodyLimitMB) * 1024 * 1024,
		})
	}
	handle = append(handle, map[string]any{"handler": "subroute", "routes": inner})

	return map[string]any{
		"match":    []any{map[string]any{"host": []string{s.Host}}},
		"handle":   handle,
		"terminal": true,
	}
}

// fallbackRoute 是每个监听端口的最后一条路由：没有站点匹配就 403。
func fallbackRoute() map[string]any {
	return map[string]any{
		"handle": []any{map[string]any{
			"handler":     "static_response",
			"status_code": 403,
			"body":        "403 该域名未在 fnSite 中配置\n",
			"headers":     map[string][]string{"Content-Type": {"text/plain; charset=utf-8"}},
		}},
		"terminal": true,
	}
}

func responseHeaders(s model.Site) map[string][]string {
	if !s.HSTS {
		return nil
	}
	v := "max-age=" + strconv.Itoa(s.HSTSMaxAge)
	if s.HSTSSubdomains {
		v += "; includeSubDomains"
	}
	return map[string][]string{"Strict-Transport-Security": {v}}
}

func blockUpgradeRoute() map[string]any {
	return map[string]any{
		"match": []any{map[string]any{"header": map[string][]string{"Upgrade": {"*"}}}},
		"handle": []any{map[string]any{
			"handler":     "static_response",
			"status_code": 400,
			"body":        "此站点已关闭 WebSocket 透传\n",
		}},
		"terminal": true,
	}
}

func aclRoute(s model.Site) map[string]any {
	if s.ACL == nil || len(s.ACL.CIDRs) == 0 {
		return nil
	}
	ranges := make([]string, 0, len(s.ACL.CIDRs))
	for _, c := range s.ACL.CIDRs {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if !strings.Contains(c, "/") {
			c += "/32"
		}
		ranges = append(ranges, c)
	}
	if len(ranges) == 0 {
		return nil
	}
	remote := map[string]any{"remote_ip": map[string]any{"ranges": ranges}}
	var match map[string]any
	if s.ACL.Mode == "allow" {
		match = map[string]any{"not": []any{remote}}
	} else {
		match = remote
	}
	return map[string]any{
		"match": []any{match},
		"handle": []any{map[string]any{
			"handler":     "static_response",
			"status_code": 403,
			"body":        "403 拒绝访问（fnSite IP 白/黑名单）\n",
		}},
		"terminal": true,
	}
}

func redirectRoute(s model.Site) map[string]any {
	target := "https://" + s.Host
	if s.Port != 443 {
		target += ":" + strconv.Itoa(s.Port)
	}
	target += "{http.request.uri}"
	return map[string]any{
		"match": []any{map[string]any{"host": []string{s.Host}}},
		"handle": []any{map[string]any{
			"handler":     "static_response",
			"status_code": 308,
			"headers":     map[string][]string{"Location": {target}},
		}},
		"terminal": true,
	}
}

// proxyHandler 生成 reverse_proxy；支持多上游（负载均衡 + 主动健康检查）。
func proxyHandler(s model.Site, ups []model.Upstream) map[string]any {
	list := make([]any, 0, len(ups))
	weights := make([]int, 0, len(ups))
	for _, u := range ups {
		dial, tlsUp, err := dialOf(u.URL)
		if err != nil {
			continue // 校验阶段已拦；这里再兜一层，不生成半坏配置
		}
		item := map[string]any{"dial": dial}
		if tlsUp {
			item["transport"] = map[string]any{"protocol": "http", "tls": map[string]any{}}
		}
		list = append(list, item)
		weights = append(weights, u.Weight)
	}
	h := map[string]any{
		"handler":   "reverse_proxy",
		"upstreams": list,
	}
	if len(list) > 1 {
		h["lb_policy"] = lbPolicy(s.LB, weights)
		h["load_balancing"] = map[string]any{"try_duration": "5s", "try_interval": "250ms"}
	}
	if s.Health != nil && s.Health.Path != "" {
		interval, timeout := s.Health.Interval, s.Health.Timeout
		if interval == "" {
			interval = "30s"
		}
		if timeout == "" {
			timeout = "5s"
		}
		expect := s.Health.Expect
		if expect == 0 {
			expect = 200
		}
		h["health_checks"] = map[string]any{
			"active": map[string]any{
				"uri":           s.Health.Path,
				"interval":      interval,
				"timeout":       timeout,
				"expect_status": expect,
			},
			"passive": map[string]any{"fail_duration": "30s"},
		}
	}
	// 客户端真实 IP：用 set（覆盖）而不是 add，防止客户端伪造头被后端信任。
	if set := forwardedHeaders(s.ClientIPHeader); len(set) > 0 {
		h["headers"] = map[string]any{"request": map[string]any{"set": set}}
	}
	return h
}

func forwardedHeaders(mode string) map[string][]string {
	const (
		ip    = "{http.request.remote.host}"
		proto = "{http.request.scheme}"
		host  = "{http.request.host}"
	)
	base := map[string][]string{
		"X-Forwarded-For":   {ip},
		"X-Forwarded-Proto": {proto},
		"X-Forwarded-Host":  {host},
	}
	switch mode {
	case model.IPHeaderNone:
		return nil
	case model.IPHeaderRealIP:
		base["X-Real-IP"] = []string{ip}
	}
	return base
}

func lbPolicy(name string, weights []int) map[string]any {
	switch name {
	case "weighted_round_robin":
		return map[string]any{"weighted_round_robin": map[string]any{"weights": weights}}
	case "least_conn", "ip_hash", "first", "round_robin":
		return map[string]any{name: map[string]any{}}
	default:
		return map[string]any{"round_robin": map[string]any{}}
	}
}

// dialOf 把 http://127.0.0.1:8000 变成 127.0.0.1:8000，并告知是否 https 上游。
func dialOf(raw string) (string, bool, error) {
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return "", false, fmt.Errorf("上游地址缺少协议：%s", raw)
	}
	rest = strings.TrimSuffix(rest, "/")
	if strings.Contains(rest, "/") {
		return "", false, fmt.Errorf("上游地址不应带路径：%s", raw)
	}
	switch strings.ToLower(scheme) {
	case "http":
		return rest, false, nil
	case "https":
		return rest, true, nil
	default:
		return "", false, fmt.Errorf("不支持的上游协议：%s", scheme)
	}
}

// pickCerts 决定往 Caddy 里加载哪些证书。
//
// 规则：每个站点的 host 只对应一张证书——
//   - 站点指定了证书（pinned）就用它；
//   - 否则用覆盖该 host 的“最具体”证书（完全匹配优先于通配符，同级取到期最晚）。
//
// 只加载这组证书（而不是全部）是为了让“手动指定证书”真的生效：Caddy 的证书池是全局的，
// 池里若同时存在另一张也覆盖该 host 的证书，就无法保证它选中的是用户指定的那张。
func pickCerts(st *model.State, opt Options) []model.Certificate {
	byID := map[string]model.Certificate{}
	for _, c := range st.Certificates {
		byID[c.ID] = c
	}
	chosen := map[string]model.Certificate{}
	for _, s := range enabledSites(st) {
		if s.TLS.Mode == "pinned" && s.TLS.CertID != "" {
			if c, ok := byID[s.TLS.CertID]; ok {
				chosen[c.ID] = c
			}
			continue
		}
		var best *model.Certificate
		bestLevel := 2
		for i := range st.Certificates {
			c := &st.Certificates[i]
			if c.Status != model.CertValid {
				continue
			}
			lv := 99
			for _, n := range c.Names {
				if l := model.Covers(n, s.Host); l >= 0 && l < lv {
					lv = l
				}
			}
			if lv == 99 {
				continue
			}
			if lv < bestLevel || (lv == bestLevel && best != nil && c.NotAfter.After(best.NotAfter)) {
				best, bestLevel = c, lv
			}
		}
		if best != nil {
			chosen[best.ID] = *best
		}
	}
	out := make([]model.Certificate, 0, len(chosen))
	for _, c := range chosen {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func certFiles(st *model.State, opt Options) []any {
	if opt.CertFiles == nil {
		return nil
	}
	var out []any
	for _, c := range pickCerts(st, opt) {
		certFile, keyFile, ok := opt.CertFiles(c.ID)
		if !ok {
			continue
		}
		out = append(out, map[string]any{"certificate": certFile, "key": keyFile})
	}
	return out
}

// accessLog 生成顶层 logging app：Caddy 的访问日志输出配置在这里。
func accessLog(path string) map[string]any {
	return map[string]any{
		"logs": map[string]any{
			"default": map[string]any{
				"level": "INFO",
				"writer": map[string]any{
					"output":          "file",
					"filename":        path,
					"roll_size_mb":    20,
					"roll_keep":       8,
					"roll_keep_days":  7,
					"roll_local_time": true,
				},
				"encoder": map[string]any{"format": "json"},
				"include": []string{"http.log.access"},
			},
		},
	}
}
