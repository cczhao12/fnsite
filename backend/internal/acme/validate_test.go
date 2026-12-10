package acme

import (
	"strings"
	"testing"
)

func TestValidateCredentialMissingFields(t *testing.T) {
	// 复现现场问题：api_token 平铺在顶层，fields 解出来是空 map
	err := ValidateCredential("cloudflare", map[string]string{})
	if err == nil {
		t.Fatal("空 fields 应被拒绝")
	}
	msg := err.Error()
	if !strings.Contains(msg, "api_token") {
		t.Fatalf("错误信息应指出缺 api_token，实际：%s", msg)
	}
	if !strings.Contains(msg, "fields") {
		t.Fatalf("错误信息应提示字段要放在 fields 里，实际：%s", msg)
	}
}

func TestValidateCredentialOK(t *testing.T) {
	cases := []struct {
		provider string
		fields   map[string]string
	}{
		{"cloudflare", map[string]string{"api_token": "cfat_x"}},
		{"aliyun", map[string]string{"access_key_id": "id", "access_key_secret": "sec"}},
		{"tencentcloud", map[string]string{"secret_id": "id", "secret_key": "key"}},
	}
	for _, c := range cases {
		if err := ValidateCredential(c.provider, c.fields); err != nil {
			t.Errorf("%s 字段齐全应通过：%v", c.provider, err)
		}
	}
	if err := ValidateCredential("aliyun", map[string]string{"access_key_id": "id"}); err == nil {
		t.Error("阿里云只给 ID 不给 Secret 应被拒绝")
	}
	if err := ValidateCredential("unknown", map[string]string{"x": "y"}); err == nil {
		t.Error("未知服务商应被拒绝")
	}
}

func TestSanitizeDomain(t *testing.T) {
	cases := map[string]string{
		"cczhao12.cc.cd":                                "cczhao12.cc.cd",
		"*.cczhao12.cc.cd":                              "cczhao12.cc.cd",
		"_acme-challenge.cczhao12.cc.cd":                "cczhao12.cc.cd",
		"_fnsite-selftest.cczhao12.cc.cd":               "cczhao12.cc.cd",
		"_fnsite-selftest._fnsite-selftest.example.com": "example.com",
		"Example.COM.":                                  "example.com",
		"  *.Example.com  ":                             "example.com",
	}
	for in, want := range cases {
		if got := sanitizeDomain(in); got != want {
			t.Errorf("sanitizeDomain(%q)=%q want %q", in, got, want)
		}
	}
}
