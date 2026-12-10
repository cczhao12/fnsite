// Package dnscheck 包一层 DNS 服务商插件：添加验证记录后，直接问域名的权威服务器，等记录生效再返回。
//
// certmagic 在指定了检查用的 DNS 时只问这些递归 DNS，它们会缓存“记录不存在”（否定缓存，常见 30 分钟），
// 记录刚加上就去查的话，之后半小时都查不到。所以把 certmagic 自己的检查关掉（propagation_timeout = -1），
// 由这里检查：用配置的公网 DNS 找出权威服务器（不受内网 DNS 劫持影响），再直接用 TCP 问权威服务器
// （发往 53 端口的 UDP 查询可能命中路由器等设备的 DNS 缓存）。
//
// Changed for fnSite: 新增导出函数 WaitForTXT，让 internal/acme 直接复用同一套
// 权威服务器检查逻辑（不再依赖 Caddy 模块装配），其余逻辑保持原样。
package dnscheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/certmagic"
	"github.com/libdns/libdns"
	"github.com/miekg/dns"
	"go.uber.org/zap"
)

func init() {
	caddy.RegisterModule(Checked{})
}

const (
	defaultTimeout = 5 * time.Minute
	interval       = 3 * time.Second
	queryTimeout   = 5 * time.Second
)

type Checked struct {
	ProviderRaw json.RawMessage `json:"provider,omitempty" caddy:"namespace=dns.providers inline_key=name"`
	Resolvers   []string        `json:"resolvers,omitempty"`
	Timeout     caddy.Duration  `json:"timeout,omitempty"`

	inner  certmagic.DNSProvider
	logger *zap.Logger
}

func (Checked) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "dns.providers.sitestation_checked",
		New: func() caddy.Module { return new(Checked) },
	}
}

func (c *Checked) Provision(ctx caddy.Context) error {
	c.logger = ctx.Logger()
	val, err := ctx.LoadModule(c, "ProviderRaw")
	if err != nil {
		return fmt.Errorf("加载 DNS 服务商插件：%w", err)
	}
	p, ok := val.(certmagic.DNSProvider)
	if !ok {
		return fmt.Errorf("DNS 服务商插件 %T 不支持添加和删除记录", val)
	}
	c.inner = p
	if len(c.Resolvers) == 0 {
		return errors.New("没有配置检查用的公网 DNS")
	}
	return nil
}

func (c *Checked) AppendRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	added, err := c.inner.AppendRecords(ctx, zone, recs)
	if err != nil {
		return added, err
	}
	for _, r := range added {
		rr := r.RR()
		if rr.Type != "TXT" {
			continue
		}
		if err := c.wait(ctx, zone, libdns.AbsoluteName(rr.Name, zone), rr.Data); err != nil {
			// 返回错误后 certmagic 不会记下这条记录，也就不会清理，这里自己删掉
			dctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			c.inner.DeleteRecords(dctx, zone, added)
			return nil, err
		}
	}
	return added, nil
}

func (c *Checked) DeleteRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	return c.inner.DeleteRecords(ctx, zone, recs)
}

// wait 每隔几秒问一遍权威服务器，所有有回应的权威服务器都查到这条 TXT 记录才算生效。
func (c *Checked) wait(ctx context.Context, zone, fqdn, value string) error {
	timeout := time.Duration(c.Timeout)
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	resolvers := withPort(c.Resolvers)
	var servers []string
	var last error
	for {
		select {
		case <-ctx.Done():
			if last == nil {
				last = errors.New("权威服务器上还查不到这条记录")
			}
			return fmt.Errorf("验证记录 %s 在 %s 内没有生效：%w", fqdn, timeout, last)
		case <-time.After(interval):
		}
		if servers == nil {
			s, err := authoritative(ctx, zone, resolvers)
			if err != nil {
				last = err
				continue
			}
			servers = s
		}
		ok, err := present(ctx, servers, fqdn, value)
		if ok {
			c.logger.Info("验证记录已在权威服务器生效", zap.String("fqdn", fqdn))
			return nil
		}
		last = err
	}
}

// authoritative 用公网递归 DNS 查出区域的权威服务器地址（ip:53）。
func authoritative(ctx context.Context, zone string, resolvers []string) ([]string, error) {
	zone = dns.Fqdn(zone)
	r, err := query(ctx, zone, dns.TypeNS, resolvers, true)
	if err != nil {
		return nil, fmt.Errorf("查 %s 的权威服务器：%w", zone, err)
	}
	var addrs []string
	for _, rr := range r.Answer {
		ns, ok := rr.(*dns.NS)
		if !ok {
			continue
		}
		for _, t := range []uint16{dns.TypeA, dns.TypeAAAA} {
			a, err := query(ctx, ns.Ns, t, resolvers, true)
			if err != nil {
				continue
			}
			for _, rr := range a.Answer {
				switch v := rr.(type) {
				case *dns.A:
					addrs = append(addrs, net.JoinHostPort(v.A.String(), "53"))
				case *dns.AAAA:
					addrs = append(addrs, net.JoinHostPort(v.AAAA.String(), "53"))
				}
			}
		}
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("没有查到 %s 的权威服务器", zone)
	}
	return addrs, nil
}

func present(ctx context.Context, servers []string, fqdn, value string) (bool, error) {
	answered := 0
	var last error
	for _, s := range servers {
		r, err := query(ctx, fqdn, dns.TypeTXT, []string{s}, false)
		if err != nil {
			last = err // 连不上的权威服务器不算数，比如本机没有 IPv6
			continue
		}
		answered++
		if !hasTXT(r, value) {
			return false, fmt.Errorf("权威服务器 %s 上还查不到这条记录", s)
		}
	}
	if answered == 0 {
		return false, fmt.Errorf("连不上权威服务器：%w", last)
	}
	return true, nil
}

func hasTXT(r *dns.Msg, value string) bool {
	for _, rr := range r.Answer {
		if t, ok := rr.(*dns.TXT); ok && strings.Join(t.Txt, "") == value {
			return true
		}
	}
	return false
}

// WaitForTXT 等待一条 TXT 记录在所有权威服务器上可见；直接问权威服务器，
// 从而绕开递归 DNS 的否定缓存。resolvers 为空时用内置公网 DNS。
//
// Changed for fnSite: 从 Checked.wait 抽出，供 non-Caddy 调用方（internal/acme）复用。
func WaitForTXT(ctx context.Context, zone, fqdn, value string, resolvers []string, timeout time.Duration) error {
	if len(resolvers) == 0 {
		resolvers = []string{"223.5.5.5:53", "119.29.29.29:53", "1.1.1.1:53"}
	}
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	resolvers = withPort(resolvers)
	var servers []string
	var last error
	for {
		select {
		case <-ctx.Done():
			if last == nil {
				last = errors.New("权威服务器上还查不到这条记录")
			}
			return fmt.Errorf("验证记录 %s 在 %s 内没有生效：%w", fqdn, timeout, last)
		case <-time.After(interval):
		}
		if servers == nil {
			s, err := authoritative(ctx, zone, resolvers)
			if err != nil {
				last = err
				continue
			}
			servers = s
		}
		ok, err := present(ctx, servers, fqdn, value)
		if ok {
			return nil
		}
		last = err
	}
}

func query(ctx context.Context, name string, qtype uint16, servers []string, recursive bool) (*dns.Msg, error) {
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), qtype)
	m.RecursionDesired = recursive
	m.SetEdns0(4096, false)
	// 问递归 DNS 先用 UDP，回答被截断再用 TCP。问权威服务器先用 TCP：局域网发往 53 端口的 UDP 查询可能命中路由器等设备的
	// DNS 缓存（回答没有权威标记 aa），记录刚加上时会缓存成“不存在”；TCP 查询一般不经过这类缓存（已实测）。
	// TCP 连不上（有的网络封了 TCP 53）才退回 UDP。
	protos := []string{"udp", "tcp"}
	if !recursive {
		protos = []string{"tcp", "udp"}
	}
	var last error
	for _, s := range servers {
		for i, proto := range protos {
			cl := &dns.Client{Net: proto, Timeout: queryTimeout}
			r, _, err := cl.ExchangeContext(ctx, m, s)
			if err != nil {
				last = err
				if !recursive && i == 0 {
					continue
				}
				break
			}
			if r.Truncated && proto == "udp" {
				continue
			}
			if r.Rcode != dns.RcodeSuccess && r.Rcode != dns.RcodeNameError {
				last = fmt.Errorf("%s 返回 %s", s, dns.RcodeToString[r.Rcode])
				break
			}
			return r, nil
		}
	}
	return nil, last
}

func withPort(servers []string) []string {
	out := make([]string, 0, len(servers))
	for _, s := range servers {
		if _, _, err := net.SplitHostPort(s); err != nil {
			s = net.JoinHostPort(s, "53")
		}
		out = append(out, s)
	}
	return out
}

var (
	_ caddy.Provisioner     = (*Checked)(nil)
	_ certmagic.DNSProvider = (*Checked)(nil)
)
