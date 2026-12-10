package acme

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/libdns/libdns"
	"github.com/mholt/acmez/v3/acme"
	"github.com/miekg/dns"

	"fnsite/internal/dnscheck"
)

// defaultResolvers 是兜底用的公共 DNS。
// 找区域时会先问系统 /etc/resolv.conf 里的 DNS（见 Resolvers），
// 因为 NAS 常把 53 端口劫持到本地 AdGuard、或封掉到公共 DNS 的出站；
// 但传播检查（dnscheck）仍然只问权威服务器，不受内网 DNS 缓存影响。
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

func (s *dnsSolver) resolverList() []string { return Resolvers(s.resolvers) }

// Resolvers 返回「配置的 + 系统 /etc/resolv.conf + 内置公共 DNS」的去重列表。
//
// 为什么要把系统 DNS 也算进来：NAS 上常把 53 端口劫持到本地 AdGuard，或者直接封掉到公共 DNS 的出站，
// 这时只问 223.5.5.5 会全部超时，表现为“找不到 DNS 区域”，而真实签发却在别的时机碰巧成功。
// 找区域只是“这个域托管在哪”，用本机能解析的 DNS 才最接近现场事实。
func Resolvers(configured []string) []string {
	out := make([]string, 0, len(configured)+5)
	seen := map[string]bool{}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		if _, ok := splitHostPort(v); !ok {
			v = net.JoinHostPort(v, "53")
		}
		if seen[v] {
			return
		}
		seen[v] = true
		out = append(out, v)
	}
	for _, v := range configured {
		add(v)
	}
	for _, v := range systemResolvers() {
		add(v)
	}
	for _, v := range defaultResolvers {
		add(v)
	}
	return out
}

// systemResolvers 读 /etc/resolv.conf；其它平台返回空。
func systemResolvers() []string {
	if runtime.GOOS != "linux" {
		return nil
	}
	b, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") || fields[0] != "nameserver" {
			continue
		}
		out = append(out, fields[1])
	}
	return out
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
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	labels := strings.Split(host, ".")
	var tried []string
	for i := 0; i < len(labels)-1; i++ {
		cand := strings.Join(labels[i:], ".")
		ok, errs := hasSOAWithDetail(ctx, cand, resolvers)
		if ok {
			return cand, nil
		}
		if len(errs) > 0 {
			tried = append(tried, cand+"："+errs[0])
		} else {
			tried = append(tried, cand+"：无 SOA 应答")
		}
	}
	msg := fmt.Sprintf("找不到 %s 所属的 DNS 区域", host)
	if len(tried) > 0 {
		msg += "\n已尝试：" + strings.Join(tried, "；")
	}
	msg += "\n排查：确认该域已托管在所选服务商；若设备封锁了到公共 DNS 的 53 端口，请让 /etc/resolv.conf 指向可用的 DNS"
	return "", errors.New(msg)
}

func hasSOA(ctx context.Context, name string, resolvers []string) bool {
	ok, _ := hasSOAWithDetail(ctx, name, resolvers)
	return ok
}

// hasSOAWithDetail 返回是否命中 SOA，以及每个解析器的失败原因（用于把“为什么找不到区域”讲清楚）。
func hasSOAWithDetail(ctx context.Context, name string, resolvers []string) (bool, []string) {
	q := new(dns.Msg)
	q.SetQuestion(dns.Fqdn(name), dns.TypeSOA)
	q.RecursionDesired = true
	q.SetEdns0(4096, false)
	want := strings.TrimSuffix(strings.ToLower(name), ".")
	var errs []string
	for _, srv := range resolvers {
		if _, ok := splitHostPort(srv); !ok {
			srv = net.JoinHostPort(srv, "53")
		}
		c := &dns.Client{Net: "udp", Timeout: 3 * time.Second}
		r, _, err := c.ExchangeContext(ctx, q, srv)
		if err != nil {
			if len(errs) < 3 {
				errs = append(errs, srv+" 超时/不可达")
			}
			continue
		}
		if r == nil || r.Rcode != dns.RcodeSuccess {
			if len(errs) < 3 {
				errs = append(errs, fmt.Sprintf("%s 返回 rcode=%d", srv, rcode(r)))
			}
			continue
		}
		// 只看 Answer，且 SOA 的 owner 必须等于被问的名字。
		// 若看 Authority：NXDOMAIN/NODATA 响应会把“所在区域”的 SOA 放在权威区段，
		// 于是 _acme-challenge.example.com 会被误判成区域本身（真实踩过，方向错到写错 zone）。
		for _, rr := range r.Answer {
			if _, ok := rr.(*dns.SOA); ok {
				if strings.TrimSuffix(strings.ToLower(rr.Header().Name), ".") == want {
					return true, nil
				}
			}
		}
		if len(errs) < 3 {
			errs = append(errs, srv+" 无 SOA 应答")
		}
	}
	return false, errs
}

func rcode(r *dns.Msg) int {
	if r == nil {
		return -1
	}
	return r.Rcode
}

func splitHostPort(s string) (string, bool) {
	host, _, err := net.SplitHostPort(s)
	if err != nil {
		return "", false
	}
	return host, host != ""
}
