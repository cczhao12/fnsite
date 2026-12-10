package acme

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/libdns/libdns"
	"github.com/mholt/acmez/v3/acme"
)

// stubProvider 记录写入/删除，用来验证清理记账的正确性（不联网）。
type stubProvider struct {
	mu       sync.Mutex
	appended []libdns.Record
	deleted  []libdns.Record
}

func (p *stubProvider) AppendRecords(_ context.Context, _ string, recs []libdns.Record) ([]libdns.Record, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.appended = append(p.appended, recs...)
	return recs, nil
}

func (p *stubProvider) DeleteRecords(_ context.Context, _ string, recs []libdns.Record) ([]libdns.Record, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.deleted = append(p.deleted, recs...)
	return recs, nil
}

func newTestSolver(p dnsProvider) *dnsSolver {
	return &dnsSolver{
		provider: p,
		wait:     func(context.Context, string, string, string, []string, time.Duration) error { return nil },
		zones:    map[string]string{"_acme-challenge.example.com": "example.com"},
	}
}

// 注意：ACME 对泛域名的 authz 标识值同样是裸域（通配性由 authz 的 wildcard 标记表示），
// 因此裸域与泛域名的 DNS-01 记录名完全一样，这正是要测的冲突场景。
func challenge(token, authz string) acme.Challenge {
	return acme.Challenge{
		Type:             "dns-01",
		Token:            token,
		KeyAuthorization: authz,
		Identifier:       acme.Identifier{Type: "dns", Value: "example.com"},
	}
}

// 裸域与泛域名的验证记录同名，清理必须按 token 记账，
// 否则第二条挑战会覆盖第一条的记账，留下一条永远删不掉的 TXT（真实踩过）。
func TestCleanupHandlesSameNameChallenges(t *testing.T) {
	p := &stubProvider{}
	s := newTestSolver(p)
	ctx := context.Background()

	apex := challenge("tok-apex", "authz-apex")
	wild := challenge("tok-wild", "authz-wild")

	if err := s.Present(ctx, apex); err != nil {
		t.Fatalf("Present(apex): %v", err)
	}
	if err := s.Present(ctx, wild); err != nil {
		t.Fatalf("Present(wildcard): %v", err)
	}
	if err := s.CleanUp(ctx, apex); err != nil {
		t.Fatalf("CleanUp(apex): %v", err)
	}
	if err := s.CleanUp(ctx, wild); err != nil {
		t.Fatalf("CleanUp(wildcard): %v", err)
	}

	if got := len(p.appended); got != 2 {
		t.Fatalf("应写入 2 条记录，实际 %d", got)
	}
	if got := len(p.deleted); got != 2 {
		t.Fatalf("应删除 2 条记录（同名不同值），实际 %d —— 记账被覆盖了", got)
	}
	texts := map[string]bool{}
	for _, r := range p.deleted {
		texts[r.RR().Data] = true
	}
	// 记录里存的是 KeyAuthorization 的 SHA-256（base64url），不是原始 keyAuth
	if !texts[apex.DNS01KeyAuthorization()] || !texts[wild.DNS01KeyAuthorization()] {
		t.Fatalf("被删除的记录内容不完整：%#v", texts)
	}
}

// 上级 ctx 已取消时，清理仍必须执行（acmez 结束订单后可能传入已取消的 ctx）。
func TestCleanupIgnoresCancelledContext(t *testing.T) {
	p := &stubProvider{}
	s := newTestSolver(p)
	ctx := context.Background()
	ch := challenge("tok", "authz")
	if err := s.Present(ctx, ch); err != nil {
		t.Fatalf("Present: %v", err)
	}
	dead, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.CleanUp(dead, ch); err != nil {
		t.Fatalf("CleanUp 在已取消的 ctx 下失败：%v", err)
	}
	if len(p.deleted) != 1 {
		t.Fatalf("记录应被删除，实际删除 %d 条", len(p.deleted))
	}
}

// 重复清理同一挑战不应报错，也不应重复删除。
func TestCleanupIdempotent(t *testing.T) {
	p := &stubProvider{}
	s := newTestSolver(p)
	ch := challenge("tok", "authz")
	if err := s.Present(context.Background(), ch); err != nil {
		t.Fatalf("Present: %v", err)
	}
	if err := s.CleanUp(context.Background(), ch); err != nil {
		t.Fatalf("第一次清理: %v", err)
	}
	if err := s.CleanUp(context.Background(), ch); err != nil {
		t.Fatalf("第二次清理应幂等: %v", err)
	}
	if len(p.deleted) != 1 {
		t.Fatalf("重复清理导致重复删除，实际 %d 条", len(p.deleted))
	}
}
