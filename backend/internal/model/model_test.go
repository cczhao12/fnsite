package model

import "testing"

func TestValidateName(t *testing.T) {
	good := []string{"cczhao12.cc.cd", "*.cczhao12.cc.cd", "vv.example.com", "a-b.example.co"}
	for _, n := range good {
		if err := ValidateName(n); err != nil {
			t.Errorf("ValidateName(%q) 应通过，实际 %v", n, err)
		}
	}
	bad := []string{"", "localhost", "a..b.com", "*.", "*.*.com", "a.*.com", "bad_host.com", "http://x.com", "a b.com", "-.com"}
	for _, n := range bad {
		if err := ValidateName(n); err == nil {
			t.Errorf("ValidateName(%q) 应被拒绝", n)
		}
	}
}

func TestCovers(t *testing.T) {
	if Covers("vv.cczhao12.cc.cd", "vv.cczhao12.cc.cd") != 0 {
		t.Fatal("完全匹配应为 0")
	}
	if Covers("*.cczhao12.cc.cd", "vv.cczhao12.cc.cd") != 1 {
		t.Fatal("通配符应覆盖一级")
	}
	if Covers("*.cczhao12.cc.cd", "a.b.cczhao12.cc.cd") >= 0 {
		t.Fatal("通配符不应覆盖两级")
	}
	if Covers("*.cczhao12.cc.cd", "cczhao12.cc.cd") >= 0 {
		t.Fatal("通配符不应覆盖裸域")
	}
	if Covers("vv.example.com", "other.example.com") >= 0 {
		t.Fatal("不同主机不应匹配")
	}
}

func TestNormalizeNamesOrdering(t *testing.T) {
	got := NormalizeNames([]string{"*.a.com", "A.com", "a.com", " *.a.com "})
	want := []string{"a.com", "*.a.com"}
	if len(got) != len(want) {
		t.Fatalf("去重失败: %#v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("顺序或大小写不对: %#v", got)
		}
	}
}

func TestValidateRejectsDuplicateHostPort(t *testing.T) {
	st := Default()
	st.Sites = []Site{
		{ID: "1", Name: "a", Host: "vv.example.com", Port: 443, Upstreams: []Upstream{{URL: "http://127.0.0.1:8000"}}},
		{ID: "2", Name: "b", Host: "VV.example.com", Port: 443, Upstreams: []Upstream{{URL: "http://127.0.0.1:8001"}}},
	}
	if err := st.Validate(); err == nil {
		t.Fatal("大小写不同但实际同主机的 host:port 冲突应被拒绝")
	}
}

func TestValidateSiteBasics(t *testing.T) {
	base := Site{ID: "1", Name: "a", Host: "vv.example.com", Port: 443,
		Upstreams: []Upstream{{URL: "http://127.0.0.1:8000"}}}
	if err := base.Validate(); err != nil {
		t.Fatalf("最小合法站点应通过: %v", err)
	}
	dup := base
	dup.HTTPPort = 443
	if err := dup.Validate(); err == nil {
		t.Fatal("HTTP 跳转端口与 HTTPS 端口相同应被拒绝")
	}
	badUp := base
	badUp.Upstreams = []Upstream{{URL: "127.0.0.1:8000"}}
	if err := badUp.Validate(); err == nil {
		t.Fatal("缺少 scheme 的上游应被拒绝")
	}
	badACL := base
	badACL.ACL = &ACL{Mode: "deny", CIDRs: []string{"192.168.6.0/33"}}
	if err := badACL.Validate(); err == nil {
		t.Fatal("非法 CIDR 应被拒绝")
	}
	goodACL := base
	goodACL.ACL = &ACL{Mode: "allow", CIDRs: []string{"192.168.6.0/24", "10.0.0.1"}}
	if err := goodACL.Validate(); err != nil {
		t.Fatalf("合法 CIDR 应通过: %v", err)
	}
}

func TestValidateCertificateCredentialRef(t *testing.T) {
	st := Default()
	st.Certificates = []Certificate{{ID: "c1", Name: "主域", Source: SourceACME,
		Names: []string{"example.com", "*.example.com"}, CredentialID: "missing"}}
	if err := st.Validate(); err == nil {
		t.Fatal("引用不存在的凭据应被拒绝")
	}
	st.Credentials = []Credential{{ID: "missing", Name: "cf", Provider: "cloudflare"}}
	if err := st.Validate(); err != nil {
		t.Fatalf("补齐凭据后应通过: %v", err)
	}
}

func TestPinnedCertMustExist(t *testing.T) {
	st := Default()
	st.Sites = []Site{{ID: "1", Name: "a", Host: "vv.example.com", Port: 443,
		Upstreams: []Upstream{{URL: "http://127.0.0.1:8000"}},
		TLS:       TLSBinding{Mode: "pinned", CertID: "nope"}}}
	if err := st.Validate(); err == nil {
		t.Fatal("绑定不存在的证书应被拒绝")
	}
}

func TestDefaultNormalize(t *testing.T) {
	st := Default()
	st.Sites = []Site{{ID: "1", Name: "a", Host: "VV.Example.com", Port: 443,
		Upstreams: []Upstream{{URL: "http://127.0.0.1:8000"}}}}
	st.Normalize()
	s := st.Sites[0]
	if s.Host != "vv.example.com" || s.BodyLimitMB != 525 || s.WS != WSAuto || s.LB != LBDefault || s.ClientIPHeader != IPHeaderForwardedFor {
		t.Fatalf("默认值/大小写归一化不正确: %#v", s)
	}
	if st.Settings.RenewDays != 30 || st.Settings.LogKeepDays != 14 {
		t.Fatalf("全局默认值不正确: %#v", st.Settings)
	}
}
