package acme

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fnsite/internal/secret"
)

// TestLiveIssue 是联网集成测试，默认跳过。
//
// 用法（真实签一次，验证“泛域名 + 裸域进同一张证书”）：
//
//	FNSITE_CF_TOKEN=... FNSITE_LIVE_NAMES="example.com,*.example.com" \
//	FNSITE_LIVE_STAGING=1 go test ./internal/acme -run TestLiveIssue -v
//
// 会向 DNS 写入临时 TXT 记录并自动删除；证书落在临时目录，不影响任何现有服务。
func TestLiveIssue(t *testing.T) {
	token := os.Getenv("FNSITE_CF_TOKEN")
	namesEnv := os.Getenv("FNSITE_LIVE_NAMES")
	if token == "" || namesEnv == "" {
		t.Skip("需要 FNSITE_CF_TOKEN 与 FNSITE_LIVE_NAMES 才会真的联网签发")
	}
	staging := os.Getenv("FNSITE_LIVE_STAGING") == "1"

	dir := t.TempDir()
	sec, err := secret.New(filepath.Join(dir, "secrets"))
	if err != nil {
		t.Fatalf("secret.New: %v", err)
	}
	m, err := New(Options{
		CertRoot:  filepath.Join(dir, "certs"),
		Secrets:   sec,
		Email:     os.Getenv("FNSITE_ACME_EMAIL"),
		Staging:   staging,
		UserAgent: "fnsite-livetest",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	names := strings.Split(namesEnv, ",")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	start := time.Now()
	res, err := m.Issue(ctx, Request{
		CertID:   "live",
		Names:    names,
		Provider: "cloudflare",
		Fields:   map[string]string{"api_token": token},
	})
	if err != nil {
		t.Fatalf("Issue 失败（耗时 %s）：%v", time.Since(start).Round(time.Second), err)
	}

	t.Logf("签发成功，耗时 %s", time.Since(start).Round(time.Second))
	t.Logf("申请标识：%s", strings.Join(res.Names, ", "))
	t.Logf("实际 SAN：%s", strings.Join(res.SANActual, ", "))
	t.Logf("签发者：%s  有效期至：%s", res.Issuer, res.NotAfter.Format(time.RFC3339))

	if len(res.SANMissing) != 0 {
		t.Fatalf("SAN 不完整：缺 %s", strings.Join(res.SANMissing, ", "))
	}
	for _, want := range names {
		found := false
		for _, got := range res.SANActual {
			if strings.EqualFold(strings.TrimSpace(got), strings.TrimSpace(want)) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("证书 SAN 里没有 %s", want)
		}
	}
	if time.Until(res.NotAfter) < 60*24*time.Hour {
		t.Fatalf("有效期异常：%s", res.NotAfter)
	}
	if _, err := os.Stat(res.KeyFile); err != nil {
		t.Fatalf("私钥未落盘：%v", err)
	}
}
