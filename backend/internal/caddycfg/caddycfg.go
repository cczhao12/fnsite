// Package caddycfg 把 model.State 转成完整的 Caddy JSON 配置（内核）。
package caddycfg

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"time"

	"sitestation/internal/model"
	"sitestation/internal/providers"
)

const (
	letsEncryptProd    = "https://acme-v02.api.letsencrypt.org/directory"
	letsEncryptStaging = "https://acme-staging-v02.api.letsencrypt.org/directory"
	// SelfCA 是自签用的 Caddy 内置 CA 的 ID，也是它在存储里的 issuer key。
	SelfCA = "local"
)

const EventHandlerName = "sitestation"

type SecretFunc func(id string) (map[string]string, error)

// Build 生成 Caddy JSON。关闭 admin 和自动 HTTPS（它走 HTTP-01，是非目标），自签 CA 不装进系统信任库；
// 站点证书按 SNI 写连接策略、用序列号选中，签发/续期后序列号会变，调用方要重新生成。
func Build(st *model.State, secrets SecretFunc, storageDir string) ([]byte, error) {
	tlsApp, err := buildTLS(st, secrets)
	if err != nil {
		return nil, err
	}
	mt, err := buildMTLS(st, secrets)
	if err != nil {
		return nil, err
	}
	servers, err := buildServers(st, LoadIssued(st, secrets, storageDir), browseTemplatePath(storageDir), mt)
	if err != nil {
		return nil, err
	}
	noTrust := false
	cfg := map[string]any{
		"admin":   map[string]any{"disabled": true, "config": map[string]any{"persist": false}},
		"storage": map[string]any{"module": "file_system", "root": storageDir},
		"apps": map[string]any{
			"tls":  tlsApp,
			"http": map[string]any{"servers": servers},
			"pki": map[string]any{"certificate_authorities": map[string]any{
				SelfCA: map[string]any{"name": "Site Station Local CA", "install_trust": &noTrust},
			}},
			"events": map[string]any{"subscriptions": []any{map[string]any{
				"events":   []string{"cert_obtaining", "cert_obtained", "cert_failed"},
				"handlers": []any{map[string]any{"handler": EventHandlerName}},
			}}},
		},
	}
	return json.Marshal(cfg)
}

func buildTLS(st *model.State, secrets SecretFunc) (map[string]any, error) {
	var automate []string
	var policies, loadPEM []any
	creds := map[string]model.Credential{}
	for _, c := range st.Credentials {
		creds[c.ID] = c
	}
	resolvers := make([]string, 0, len(st.Settings.Resolvers))
	for _, r := range st.Settings.Resolvers {
		if _, _, err := net.SplitHostPort(r); err != nil {
			r = net.JoinHostPort(r, "53")
		}
		resolvers = append(resolvers, r)
	}
	for _, c := range st.Certificates {
		switch c.Source {
		case model.SourceACME:
			issuer, err := acmeIssuer(st, c, creds, secrets, resolvers)
			if err != nil {
				return nil, err
			}
			policies = append(policies, map[string]any{"subjects": c.Names, "issuers": []any{issuer}, "key_type": "p256"})
			automate = append(automate, c.Names...)
		case model.SourceSelf:
			policies = append(policies, map[string]any{
				"subjects": c.Names,
				"issuers":  []any{map[string]any{"module": "internal", "ca": SelfCA}},
				"key_type": "p256",
			})
			automate = append(automate, c.Names...)
		case model.SourceUpload:
			v, err := secrets(c.SecretKey())
			if err != nil {
				return nil, fmt.Errorf("读取上传的证书失败：%w", err)
			}
			loadPEM = append(loadPEM, map[string]any{"certificate": v["cert_pem"], "key": v["key_pem"], "tags": []string{c.ID}})
		default:
			return nil, fmt.Errorf("不支持的证书来源 %q", c.Source)
		}
	}
	app := map[string]any{}
	certs := map[string]any{}
	if len(automate) > 0 {
		certs["automate"] = automate
		app["automation"] = map[string]any{"policies": policies}
	}
	if len(loadPEM) > 0 {
		certs["load_pem"] = loadPEM
	}
	if len(certs) > 0 {
		app["certificates"] = certs
	}
	return app, nil
}

func acmeIssuer(st *model.State, c model.Certificate, creds map[string]model.Credential, secrets SecretFunc, resolvers []string) (map[string]any, error) {
	cred, ok := creds[c.CredentialID]
	if !ok {
		return nil, fmt.Errorf("证书 %s 引用的 DNS 凭据不存在", c.Names[0])
	}
	prov, ok := providers.Get(cred.Provider)
	if !ok {
		return nil, fmt.Errorf("DNS 凭据“%s”的服务商 %q 不受支持", cred.Name, cred.Provider)
	}
	vals, err := secrets(cred.ID)
	if err != nil {
		return nil, fmt.Errorf("读取 DNS 凭据“%s”失败：%w", cred.Name, err)
	}
	dnsProv, err := prov.CaddyConfig(vals)
	if err != nil {
		return nil, err
	}
	ca, err := CAURL(c, st.ACMEStaging)
	if err != nil {
		return nil, err
	}
	issuer := map[string]any{
		"module": "acme",
		"ca":     ca,
		"challenges": map[string]any{
			"http":     map[string]any{"disabled": true},
			"tls-alpn": map[string]any{"disabled": true},
			// 权威服务器上的生效检查由 dnscheck 做，certmagic 自己的检查只问递归 DNS，会被否定缓存卡住
			"dns": map[string]any{
				"provider":            map[string]any{"name": "sitestation_checked", "provider": dnsProv, "resolvers": resolvers},
				"resolvers":           resolvers,
				"propagation_timeout": -1,
			},
		},
	}
	if st.Settings.ACMEEmail != "" {
		issuer["email"] = st.Settings.ACMEEmail
	}
	return issuer, nil
}

func CAURL(c model.Certificate, staging bool) (string, error) {
	switch c.CA {
	case "", model.CALetsEncrypt:
		if staging {
			return letsEncryptStaging, nil
		}
		return letsEncryptProd, nil
	default:
		return "", fmt.Errorf("不支持的签发机构 %q", c.CA)
	}
}

type serverKey struct {
	proto string
	port  int
}

// mtls 是开了 mTLS 的站点的校验材料：客户端 CA 和有效的客户端证书，每个站点按证书的可访问范围取自己的名单。
type mtls struct {
	ca     string // base64 DER
	leaves []leaf
}

type leaf struct {
	pem  string
	fp   string // SHA-256 指纹（小写十六进制，和 Caddy 占位符一致）
	cert model.ClientCert
}

// forSite 返回这个站点的握手校验配置和允许的证书指纹：证书由客户端 CA 签发，且在这个站点的名单里（名单为空时全部拒绝）。
func (m *mtls) forSite(siteID string) (map[string]any, []string) {
	var pems, fps []string
	for _, l := range m.leaves {
		if l.cert.Allows(siteID) {
			pems = append(pems, l.pem)
			fps = append(fps, l.fp)
		}
	}
	v := map[string]any{"verifier": "leaf"}
	if len(pems) > 0 {
		v["leaf_certs_loaders"] = []any{map[string]any{"loader": "pem", "certificates": pems}}
	}
	return map[string]any{
		"ca":        map[string]any{"provider": "inline", "trusted_ca_certs": []string{m.ca}},
		"mode":      "require_and_verify",
		"verifiers": []any{v},
	}, fps
}

// buildMTLS：TLS 握手要求证书由客户端 CA 签发且在允许名单里（名单为空时全部拒绝）。没有站点开 mTLS 时返回 nil。
func buildMTLS(st *model.State, secrets SecretFunc) (*mtls, error) {
	need := false
	for _, s := range st.Sites {
		need = need || (s.Enabled && s.HTTPS() && s.MTLS)
	}
	if !need {
		return nil, nil
	}
	v, err := secrets(model.ClientCASecret)
	if err != nil {
		return nil, fmt.Errorf("读取客户端 CA 失败：%w", err)
	}
	ca, err := pemDER(v["cert_pem"])
	if err != nil {
		return nil, fmt.Errorf("客户端 CA：%w", err)
	}
	m := &mtls{ca: base64.StdEncoding.EncodeToString(ca)}
	now := time.Now()
	for _, c := range st.ClientCerts {
		if !c.Valid(now) {
			continue
		}
		der, err := pemDER(c.CertPEM)
		if err != nil {
			return nil, fmt.Errorf("客户端证书“%s”：%w", c.Name, err)
		}
		m.leaves = append(m.leaves, leaf{pem: c.CertPEM, fp: fmt.Sprintf("%x", sha256.Sum256(der)), cert: c})
	}
	return m, nil
}

func pemDER(s string) ([]byte, error) {
	b, _ := pem.Decode([]byte(s))
	if b == nil || b.Type != "CERTIFICATE" {
		return nil, errors.New("证书格式不对")
	}
	return b.Bytes, nil
}

func buildServers(st *model.State, all []Issued, browseTpl string, mt *mtls) (map[string]any, error) {
	routes := map[serverKey][]any{}
	tlsPolicies := map[serverKey][]any{}
	samePort := map[int]bool{}
	for _, s := range st.Sites {
		if !s.Enabled {
			continue
		}
		main, err := siteHandler(s, browseTpl)
		if err != nil {
			return nil, err
		}
		hostMatch := []any{map[string]any{"host": []string{s.Host}}}
		k := serverKey{s.Proto, s.Port}
		handle := []any{main}
		if s.HTTPS() && s.HSTS {
			handle = []any{map[string]any{
				"handler":  "headers",
				"response": map[string]any{"set": map[string]any{"Strict-Transport-Security": []string{"max-age=31536000"}}},
			}, main}
		}
		var clientAuth map[string]any
		if s.HTTPS() && s.MTLS && mt != nil {
			var fps []string
			clientAuth, fps = mt.forSite(s.ID)
			// 握手时的校验按 SNI 生效；用别的域名握手、Host 写这个站点就能绕过，所以路由再按客户端证书指纹核对一次。
			// 用 IP 访问时没有 SNI，不能用 strict_sni_host（server 上显式关掉）。不匹配回 421，浏览器会重新建立连接（例如 HTTP/2 连接复用时）。
			if len(fps) > 0 {
				routes[k] = append(routes[k], map[string]any{
					"match":    []any{map[string]any{"host": []string{s.Host}, "vars": map[string]any{"{http.request.tls.client.fingerprint}": fps}}},
					"handle":   handle,
					"terminal": true,
				})
			}
			handle = []any{map[string]any{"handler": "static_response", "status_code": 421, "close": true}}
		}
		routes[k] = append(routes[k], map[string]any{"match": hostMatch, "handle": handle, "terminal": true})
		if s.SamePortRedirect() {
			samePort[s.Port] = true
		}
		if s.HTTPS() {
			if serials := serialsOf(Pick(s, all)); len(serials) > 0 {
				match := map[string]any{"sni": []string{s.Host}}
				if net.ParseIP(s.Host) != nil {
					// 用 IP 访问时客户端不发 SNI：按 sni:[""] + 本机地址匹配，certmagic 也按本机地址找证书再按序列号挑
					match = map[string]any{"sni": []string{""}, "local_ip": map[string]any{"ranges": []string{s.Host}}}
				}
				pol := map[string]any{
					"match":                 match,
					"certificate_selection": map[string]any{"serial_number": serials},
				}
				if clientAuth != nil {
					pol["client_authentication"] = clientAuth
				}
				tlsPolicies[k] = append(tlsPolicies[k], pol)
			}
			if from := s.RedirectFrom(); from > 0 {
				target := "https://" + hostForURL(s.Host)
				if s.Port != 443 {
					target += ":" + strconv.Itoa(s.Port)
				}
				rk := serverKey{model.ProtoHTTP, from}
				routes[rk] = append(routes[rk], map[string]any{
					"match": hostMatch,
					"handle": []any{map[string]any{
						"handler": "static_response", "status_code": 301,
						"headers": map[string]any{"Location": []string{target + "{http.request.uri}"}},
					}},
					"terminal": true,
				})
			}
		}
	}
	keys := make([]serverKey, 0, len(routes))
	for k := range routes {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].port < keys[j].port })

	servers := map[string]any{}
	for _, k := range keys {
		rs := append(routes[k], map[string]any{
			"handle": []any{map[string]any{"handler": "static_response", "status_code": 404}},
		})
		srv := map[string]any{
			"listen":          []string{":" + strconv.Itoa(k.port)},
			"routes":          rs,
			"automatic_https": map[string]any{"disable": true},
		}
		if k.proto == model.ProtoHTTPS {
			srv["tls_connection_policies"] = append(tlsPolicies[k], map[string]any{})
			// 有客户端认证时 Caddy 会自动打开它，用 IP 访问（没有 SNI）就会 421；防绕过由上面按指纹核对的路由负责。
			srv["strict_sni_host"] = false
			// 非 443 端口：在同一端口识别明文 http:// 并 308 跳到 https://，必须放在 tls 前面；按端口生效。
			if samePort[k.port] {
				srv["listener_wrappers"] = []any{map[string]any{"wrapper": "http_redirect"}, map[string]any{"wrapper": "tls"}}
			}
		}
		servers[k.proto+strconv.Itoa(k.port)] = srv
	}
	return servers, nil
}

func hostForURL(h string) string {
	if ip := net.ParseIP(h); ip != nil && ip.To4() == nil {
		return "[" + h + "]"
	}
	return h
}

func siteHandler(s model.Site, browseTpl string) (map[string]any, error) {
	switch s.Kind {
	case model.KindProxy:
		u, err := url.Parse(s.Upstream)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("站点 %s 的目标不合法", s.Host)
		}
		// 流式响应立即转发（SSE、长轮询等）
		h := map[string]any{"handler": "reverse_proxy", "upstreams": []any{map[string]any{"dial": u.Host}}, "flush_interval": -1}
		// 不把网关身份头转给后端：这些头只在统一网关上可信，转发出去以后端为信任边界就等于给了伪造入口
		h["headers"] = map[string]any{"request": map[string]any{"delete": []string{"X-Trim-Userid", "X-Trim-Username", "X-Trim-Isadmin"}}}
		if u.Scheme == "https" {
			// 内网服务大多是自签证书，不验证后端证书（和 nginx、群晖默认一致）
			h["transport"] = map[string]any{"protocol": "http", "tls": map[string]any{"insecure_skip_verify": true}}
		}
		return h, nil
	case model.KindDir:
		h := map[string]any{"handler": "file_server", "root": s.Dir}
		if s.Browse {
			h["browse"] = map[string]any{"template_file": browseTpl}
			// 所有站点共用一个模板，是否渲染 README 通过请求变量告诉模板
			if !s.NoReadme {
				return map[string]any{"handler": "subroute", "routes": []any{map[string]any{"handle": []any{
					map[string]any{"handler": "vars", readmeVar: "1"}, h,
				}}}}, nil
			}
		}
		return h, nil
	default:
		return nil, fmt.Errorf("站点 %s：不支持的类型 %q", s.Host, s.Kind)
	}
}
