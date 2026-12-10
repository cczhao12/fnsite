package acme

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/libdns/libdns"
	"github.com/mholt/acmez/v3/acme"
	"github.com/miekg/dns"

	"fnsite/internal/dnscheck"
)

// defaultResolvers 用于“找区域权威服务器”和传播检查。
// 选国内公共 DNS，避免落到运营商劫持（NAS 内网 DNS 指向 AdGuard，更不能用它）。
var defaultResolvers = []string{"223.5.5.5:53", "119.29.29.29:53", "1.1.1.1:53"}

// waitFunc 可注入，便于单测跳过真实 DNS 传播等待。
type waitFunc func(ctx context.Context, zone, fqdn, value string, resolvers []string, timeout time.Duration) error

// pending 是一条已写入、等待清理的验证记录。
type pending struct {
	zone string
	recs []libdns.Record
}

// dnsSolver 把 libdns 的 provider 适配成 acmez 的 DNS-01 solver。
//
// 清理必须以 **challenge token** 为键，不能用域名：*.example.com 与 example.com 的
// 验证记录同名（都是 _acme-challenge.example.com），用域名做键时后一个挑战会覆盖前一个的
// 记账，导致先写入的记录永远删不掉（真实签发时踩过，用户域名下留下残留 TXT）。
type dnsSolver struct {
	provider  dnsProvider
	resolvers []string
	timeout   time.Duration
	wait      waitFunc

	mu      sync.Mutex
	zones   map[string]string // fqdn -> zone，避免为同一主机重复查 SOA
	pending map[string]pending
}

func (s *dnsSolver) resolverList() []string {
	if len(s.resolvers) > 0 {
		return s.resolvers
	}
	return defaultResolvers
}

func (s *dnsSolver) waitFn() waitFunc {
	if s.wait != nil {
		return s.wait
	}
	return dnscheck.WaitForTXT
}

func (s *dnsSolver) Present(ctx context.Context, ch acme.Challenge) error {
	fqdn := strings.TrimSuffix(ch.DNS01TXTRecordName(), ".")
	value := ch.DNS01KeyAuthorization()
	zone, err := s.zoneFor(ctx, fqdn)
	if err != nil {
		return err
	}
	rec := libdns.TXT{Name: libdns.RelativeName(fqdn, zone), Text: value, TTL: 60 * time.Second}
	added, err := s.provider.AppendRecords(ctx, zone, []libdns.Record{rec})
	if err != nil {
		return fmt.Errorf("写入 DNS 验证记录失败（%s）：%w", zone, err)
	}
	s.mu.Lock()
	if s.pending == nil {
		s.pending = make(map[string]pending)
	}
	s.pending[ch.Token] = pending{zone: zone, recs: added}
	s.mu.Unlock()

	timeout := s.timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	// 等权威服务器可见：绕开递归 DNS 的“记录不存在”否定缓存（继承自上游的关键实践）。
	if err := s.waitFn()(ctx, zone, fqdn, value, s.resolverList(), timeout); err != nil {
		if cerr := s.CleanUp(context.WithoutCancel(ctx), ch); cerr != nil {
			return fmt.Errorf("%w；且清理验证记录失败：%v", err, cerr)
		}
		return err
	}
	return nil
}

func (s *dnsSolver) CleanUp(ctx context.Context, ch acme.Challenge) error {
	s.mu.Lock()
	p, ok := s.pending[ch.Token]
	delete(s.pending, ch.Token)
	s.mu.Unlock()
	if !ok || p.zone == "" || len(p.recs) == 0 {
		return nil
	}
	// 独立超时上下文：acmez 传入的 ctx 可能已随订单结束被取消，
	// 那样清理会静默失败，把验证记录留在用户域名下。
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if _, err := s.provider.DeleteRecords(dctx, p.zone, p.recs); err != nil {
		return fmt.Errorf("清理 DNS 验证记录失败（zone=%s，请手动删除残留 TXT）：%w", p.zone, err)
	}
	return nil
}

func (s *dnsSolver) zoneFor(ctx context.Context, fqdn string) (string, error) {
	s.mu.Lock()
	if z, ok := s.zones[fqdn]; ok {
		s.mu.Unlock()
		return z, nil
	}
	s.mu.Unlock()

	zone, err := findZone(ctx, fqdn, s.resolverList())
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	if s.zones == nil {
		s.zones = make(map[string]string)
	}
	s.zones[fqdn] = zone
	s.mu.Unlock()
	return zone, nil
}

// findZone 从最长的候选开始逐级问 SOA，第一个有 SOA 应答的就是区域。
//
// 不用“凭据里的 zone_id”反查区域名，是因为三家服务商给的标识形态不同，
// SOA 探测对所有服务商都成立。
func findZone(ctx context.Context, host string, resolvers []string) (string, error) {
	labels := strings.Split(strings.TrimSuffix(host, "."), ".")
	for i := 0; i < len(labels)-1; i++ {
		cand := strings.Join(labels[i:], ".")
		if hasSOA(ctx, cand, resolvers) {
			return cand, nil
		}
	}
	return "", fmt.Errorf("找不到 %s 所属的 DNS 区域（检查该域是否已托管在所选服务商）", host)
}

func hasSOA(ctx context.Context, name string, resolvers []string) bool {
	q := new(dns.Msg)
	q.SetQuestion(dns.Fqdn(name), dns.TypeSOA)
	q.RecursionDesired = true
	q.SetEdns0(4096, false)
	want := strings.TrimSuffix(strings.ToLower(name), ".")
	for _, srv := range resolvers {
		if _, ok := splitHostPort(srv); !ok {
			srv = net.JoinHostPort(srv, "53")
		}
		c := &dns.Client{Net: "udp", Timeout: 5 * time.Second}
		r, _, err := c.ExchangeContext(ctx, q, srv)
		if err != nil || r == nil || r.Rcode != dns.RcodeSuccess {
			continue
		}
		// 只看 Answer，且 SOA 的 owner 必须等于被问的名字。
		// 若看 Authority：NXDOMAIN/NODATA 响应会把“所在区域”的 SOA 放在权威区段，
		// 于是 _acme-challenge.example.com 会被误判成区域本身（真实踩过，方向错到写错 zone）。
		for _, rr := range r.Answer {
			if _, ok := rr.(*dns.SOA); ok {
				if strings.TrimSuffix(strings.ToLower(rr.Header().Name), ".") == want {
					return true
				}
			}
		}
	}
	return false
}

func splitHostPort(s string) (string, bool) {
	host, _, err := net.SplitHostPort(s)
	if err != nil {
		return "", false
	}
	return host, host != ""
}
