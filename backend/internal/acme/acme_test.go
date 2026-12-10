package acme

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"fnsite/internal/secret"
)

func newManager(t *testing.T) *Manager {
	t.Helper()
	dir := t.TempDir()
	sec, err := secret.New(filepath.Join(dir, "secrets"))
	if err != nil {
		t.Fatalf("secret.New: %v", err)
	}
	m, err := New(Options{CertRoot: filepath.Join(dir, "certs"), Secrets: sec, Email: "t@example.com"})
	if err != nil {
		t.Fatalf("acme.New: %v", err)
	}
	return m
}

// genCert 造一张自签证书，用于测试“SAN 不完整”“过期”“私钥不匹配”这些分支。
func genCert(t *testing.T, names []string, notAfter time.Time) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("gen key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          bigOne(),
		Subject:               pkix.Name{CommonName: names[0]},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              names,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM, err = encodeKey(key)
	if err != nil {
		t.Fatalf("encode key: %v", err)
	}
	return certPEM, keyPEM
}

func bigOne() *big.Int { return new(big.Int).SetInt64(time.Now().UnixNano()) }

func TestNormalizeNames(t *testing.T) {
	got := normalizeNames([]string{" *.Example.com ", "example.com", "example.com", ""})
	if len(got) != 2 || got[0] != "*.example.com" || got[1] != "example.com" {
		t.Fatalf("去重/小写/排序不正确: %#v", got)
	}
}

func TestMissingNamesDetectsApexGap(t *testing.T) {
	// 这正是委托书 3.5-5 的场景：证书只有通配符，裸域没进去
	expected := []string{"*.example.com", "example.com"}
	actual := []string{"*.example.com"}
	missing := missingNames(expected, actual)
	if len(missing) != 1 || missing[0] != "example.com" {
		t.Fatalf("应检测出裸域缺失，实际 %#v", missing)
	}
}

// save 在 SAN 不完整时必须报错，而不是把残缺证书落盘。
func TestSaveRejectsIncompleteSAN(t *testing.T) {
	m := newManager(t)
	certPEM, keyPEM := genCert(t, []string{"*.example.com"}, time.Now().AddDate(0, 2, 0))
	_, err := m.save("cid", certPEM, keyPEM, []string{"example.com", "*.example.com"})
	if err == nil {
		t.Fatal("SAN 缺裸域时应拒绝落盘")
	}
	if !strings.Contains(err.Error(), "example.com") {
		t.Fatalf("错误信息应指出缺失的标识，实际：%v", err)
	}
	if _, statErr := os.Stat(filepath.Join(m.opts.CertRoot, "cid", "fullchain.pem")); !os.IsNotExist(statErr) {
		t.Fatal("失败时不应留下证书文件")
	}
}

func TestImportRoundTrip(t *testing.T) {
	m := newManager(t)
	certPEM, keyPEM := genCert(t, []string{"example.com", "*.example.com"}, time.Now().AddDate(0, 3, 0))
	res, err := m.Import("imp1", certPEM, keyPEM, []string{"example.com", "*.example.com"})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if !res.NotAfter.After(time.Now()) {
		t.Fatal("到期时间不正确")
	}
	ki, err := os.Stat(res.KeyFile)
	if err != nil {
		t.Fatalf("私钥未落盘: %v", err)
	}
	// Windows 不支持 POSIX 权限位（chmod 后仍报 0666），只在类 Unix 上断言
	if runtime.GOOS != "windows" && ki.Mode().Perm() != 0o600 {
		t.Fatalf("私钥权限应为 0600，实际 %o", ki.Mode().Perm())
	}
}

func TestImportRejectsMismatchedKey(t *testing.T) {
	m := newManager(t)
	certPEM, _ := genCert(t, []string{"example.com"}, time.Now().AddDate(0, 3, 0))
	_, otherKey := genCert(t, []string{"other.com"}, time.Now().AddDate(0, 3, 0))
	if _, err := m.Import("bad", certPEM, otherKey, nil); err == nil {
		t.Fatal("证书与私钥不匹配时应拒绝")
	}
}

func TestImportRejectsExpired(t *testing.T) {
	m := newManager(t)
	certPEM, keyPEM := genCert(t, []string{"example.com"}, time.Now().AddDate(0, 0, -1))
	if _, err := m.Import("old", certPEM, keyPEM, nil); err == nil {
		t.Fatal("过期证书应拒绝")
	}
}

func TestImportRejectsNonCoveringDomain(t *testing.T) {
	m := newManager(t)
	certPEM, keyPEM := genCert(t, []string{"example.com"}, time.Now().AddDate(0, 3, 0))
	if _, err := m.Import("x", certPEM, keyPEM, []string{"other.com"}); err == nil {
		t.Fatal("证书不含该域名时应拒绝")
	}
}

func TestSelfSignedContainsAllNames(t *testing.T) {
	m := newManager(t)
	names := []string{"example.com", "*.example.com", "vv.example.com"}
	res, err := m.IssueSelfSigned("self1", names)
	if err != nil {
		t.Fatalf("IssueSelfSigned: %v", err)
	}
	if len(res.SANMissing) != 0 {
		t.Fatalf("自签证书 SAN 不完整：%#v", res.SANMissing)
	}
	chain, err := os.ReadFile(res.CertFile)
	if err != nil {
		t.Fatalf("读证书失败: %v", err)
	}
	leaf, err := ParseLeaf(chain)
	if err != nil {
		t.Fatalf("ParseLeaf: %v", err)
	}
	if len(leaf.DNSNames) != len(names) {
		t.Fatalf("SAN 数量应为 %d，实际 %v", len(names), leaf.DNSNames)
	}
	if leaf.Issuer.CommonName != "fnSite 内置 CA" {
		t.Fatalf("签发者应为内置 CA，实际 %q", leaf.Issuer.CommonName)
	}
	rootPEM, err := m.RootCA()
	if err != nil || len(rootPEM) == 0 {
		t.Fatalf("根证书不可下载: %v", err)
	}
	root, err := ParseLeaf(rootPEM)
	if err != nil || !root.IsCA {
		t.Fatalf("根证书不是 CA: %v", err)
	}
}

func TestProviderSpecsAndValidation(t *testing.T) {
	for _, p := range Providers() {
		if p.Name == "" || len(p.Fields) == 0 {
			t.Fatalf("服务商描述不完整: %#v", p)
		}
		if _, err := newDNSProvider(p.Name, map[string]string{}); err == nil {
			t.Fatalf("%s 缺凭据时应报错", p.Name)
		}
		full := map[string]string{"api_token": "x", "access_key_id": "x", "access_key_secret": "x", "secret_id": "x", "secret_key": "x"}
		if _, err := newDNSProvider(p.Name, full); err != nil {
			t.Fatalf("%s 凭据齐全时应通过: %v", p.Name, err)
		}
	}
	if _, err := newDNSProvider("dnspod-v1", map[string]string{}); err == nil {
		t.Fatal("未知服务商应报错")
	}
}

func TestSlugStable(t *testing.T) {
	a := slug(LEProduction)
	if a != slug(LEProduction) || len(a) > 40 {
		t.Fatalf("slug 不稳定或过长: %q", a)
	}
	if slug(LEProduction) == slug(LEStaging) {
		t.Fatal("不同 CA 的 slug 不应相同")
	}
}
