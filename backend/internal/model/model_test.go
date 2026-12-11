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

// 单级主机名（localhost 等）：ValidateHostname 放行，ValidateName（ACME）拒绝。
// 场景：fnOS FN Connect 本地跳 SNI/Host 都是 localhost，网关必须能配 host=localhost 的站点。
func TestValidateHostnameAllowsSingleLabel(t *testing.T) {
	good := []string{"localhost", "nas", "my-nas", "nas-1", "localhost", "a", "x9"}
	for _, n := range good {
		if err := ValidateHostname(n); err != nil {
			t.Errorf("ValidateHostname(%q) 应通过，实际 %v", n, err)
		}
	}
	bad := []string{"", "a b", "a/b", "a:b", "-nas", "nas-", "n@s", "a..b", "*localhost"}
	for _, n := range bad {
		if err := ValidateHostname(n); err == nil {
			t.Errorf("ValidateHostname(%q) 应被拒绝", n)
		}
	}
	// ACME 路径保持严格：single-level 不能走 DNS-01
	if err := ValidateName("localhost"); err == nil {
		t.Fatal("ValidateName(localhost) 应被拒绝（ACME 签不出单级名）")
	}
}

// 自签证书可含单级主机名；ACME 证书不行。
func TestStateValidateHostnameBySource(t *testing.T) {
	self := Default()
	self.Certificates = []Certificate{{ID: "c1", Name: "local", Source: SourceSelf,
		Names: []string{"localhost", "dav.cczhao12.fnos.net"}}}
	if err := self.Validate(); err != nil {
		t.Fatalf("自签证书含 localhost 应通过：%v", err)
	}

	acme := Default()
	acme.Certificates = []Certificate{{ID: "c2", Name: "acme", Source: SourceACME,
		Names: []string{"localhost"}, CredentialID: "cr1"}}
	acme.Credentials = []Credential{{ID: "cr1", Name: "cf", Provider: "cloudflare"}}
	if err := acme.Validate(); err == nil {
		t.Fatal("ACME 证书含 localhost 应被拒绝")
	}
}

// 站点 host=localhost 应可创建并参与校验。
func TestSiteHostLocalhost(t *testing.T) {
	st := Default()
	st.Sites = []Site{{ID: "s1", Name: "local", Host: "localhost", Port: 18443, Enabled: true,
		Upstreams: []Upstream{{URL: "http://127.0.0.1:5006", Weight: 1}},
		TLS:       TLSBinding{Mode: "pinned", CertID: "c1"}}}
	st.Certificates = []Certificate{{ID: "c1", Name: "local", Source: SourceSelf, Names: []string{"localhost"}}}
	if err := st.Validate(); err != nil {
		t.Fatalf("host=localhost 的站点应通过校验：%v", err)
	}
	if !st.Certificates[0].CertCoversHost("localhost") {
		t.Fatal("证书应覆盖 localhost")
	}
}

func TestIsInternalHost(t *testing.T) {
	if !IsInternalHost("localhost") || !IsInternalHost("nas") || !IsInternalHost("my-nas") {
		t.Fatal("单级名应为内部主机名")
	}
	if IsInternalHost("vv.example.com") || IsInternalHost("*.example.com") || IsInternalHost("") {
		t.Fatal("多级名不应算作内部主机名")
	}
}
