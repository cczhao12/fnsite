// Package acme 负责证书的获取、续期、导入与自签。
//
// 为什么不用 certmagic：certmagic 的 obtainCert(ctx, name) 是“一个名字一张证书”，
// 委托书 3.5-5 里“裸域不进 SAN”的根因就在这里；Caddy 系产品都受此限制。
// 本包直接用 acmez（ACME 协议的高层实现，certmagic 的底层）：
//
//	ObtainCertificateForSANs(ctx, account, key, names) —— 一次订单、一张证书、全部标识进 SAN。
//
// DNS 服务商走 libdns（cloudflare / alidns / tencentcloud），依赖比 lego 轻得多。
package acme

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mholt/acmez/v3"
	"github.com/mholt/acmez/v3/acme"

	"fnsite/internal/secret"
)

// 生产与测试环境目录。
const (
	LEProduction = "https://acme-v02.api.letsencrypt.org/directory"
	LEStaging    = "https://acme-staging-v02.api.letsencrypt.org/directory"
)

// Options 是 Manager 的构造参数。
type Options struct {
	CertRoot  string          // 证书落盘根目录，通常 @appdata/fnsite/certs
	Email     string          // ACME 联系邮箱
	Staging   bool            // 是否用 Let's Encrypt 测试环境
	UserAgent string          // 出现在 ACME 请求里，便于 CA 排障
	Resolvers []string        // 校验传播用的公网 DNS，空则用内置默认
	Secrets   *secret.Manager // 存放 ACME 账户密钥（加密）
}

// Manager 是证书签发器。
type Manager struct {
	opts Options
}

// New 构造 Manager。
func New(opts Options) (*Manager, error) {
	if opts.CertRoot == "" {
		return nil, errors.New("缺少证书目录")
	}
	if opts.Secrets == nil {
		return nil, errors.New("缺少密钥库（ACME 账户密钥需要加密保存）")
	}
	if err := os.MkdirAll(opts.CertRoot, 0o700); err != nil {
		return nil, fmt.Errorf("创建证书目录失败：%w", err)
	}
	if opts.UserAgent == "" {
		opts.UserAgent = "fnsite"
	}
	return &Manager{opts: opts}, nil
}

// Request 是一次签发请求。
type Request struct {
	CertID   string            // 证书实体 ID，决定落盘子目录
	Names    []string          // 期望的 SAN 集合（裸域 + 泛域名可同时给）
	Provider string            // cloudflare | aliyun | tencentcloud
	Fields   map[string]string // DNS 凭据明文（调用方从加密库取出后传入）
}

// Result 是签发结果。
type Result struct {
	Names      []string // 规范化后的期望标识
	SANActual  []string // 证书里实际的 DNS SAN
	SANMissing []string // 期望但缺失的标识（为空才算成功）
	NotBefore  time.Time
	NotAfter   time.Time
	CertFile   string
	KeyFile    string
	Issuer     string
}

// DirectoryURL 返回当前应使用的 ACME 目录。
func (m *Manager) DirectoryURL() string {
	if m.opts.Staging {
		return LEStaging
	}
	return LEProduction
}

// Issue 申请一张包含全部 names 的证书并落盘。
//
// 关键不变量：一次调用只产生一张证书；names 里每个标识都必须出现在 SAN 里，
// 缺任何一个都视为失败（不静默降级），这是对委托书验收 3 的直接回应。
func (m *Manager) Issue(ctx context.Context, req Request) (*Result, error) {
	names := normalizeNames(req.Names)
	if len(names) == 0 {
		return nil, errors.New("至少需要一个域名")
	}
	provider, err := newDNSProvider(req.Provider, req.Fields)
	if err != nil {
		return nil, err
	}
	account, err := m.account(ctx)
	if err != nil {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("生成证书私钥失败：%w", err)
	}
	solver := &dnsSolver{provider: provider, resolvers: m.opts.Resolvers, timeout: 5 * time.Minute}
	client := &acmez.Client{
		Client: &acme.Client{
			Directory:   m.DirectoryURL(),
			UserAgent:   m.opts.UserAgent,
			PollTimeout: 5 * time.Minute,
		},
		ChallengeSolvers: map[string]acmez.Solver{"dns-01": solver},
	}
	chains, err := client.ObtainCertificateForSANs(ctx, account, key, names)
	if err != nil {
		return nil, fmt.Errorf("向 CA 申请失败：%w", err)
	}
	if len(chains) == 0 || len(chains[0].ChainPEM) == 0 {
		return nil, errors.New("CA 返回了空证书链")
	}
	keyPEM, err := encodeKey(key)
	if err != nil {
		return nil, err
	}
	res, err := m.save(req.CertID, chains[0].ChainPEM, keyPEM, names)
	if err != nil {
		return nil, err
	}
	return res, nil
}

// save 解析证书链、校验 SAN、原子写盘。
func (m *Manager) save(certID string, chainPEM, keyPEM []byte, names []string) (*Result, error) {
	leaf, err := ParseLeaf(chainPEM)
	if err != nil {
		return nil, err
	}
	actual := sanOf(leaf)
	missing := missingNames(names, actual)
	if len(missing) > 0 {
		return nil, fmt.Errorf("CA 签出的证书缺少标识 %s（实际 SAN：%s）", strings.Join(missing, ", "), strings.Join(actual, ", "))
	}
	dir := filepath.Join(m.opts.CertRoot, certID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("创建证书目录失败：%w", err)
	}
	certFile := filepath.Join(dir, "fullchain.pem")
	keyFile := filepath.Join(dir, "privkey.pem")
	if err := writeFileAtomic(certFile, chainPEM, 0o644); err != nil {
		return nil, err
	}
	if err := writeFileAtomic(keyFile, keyPEM, 0o600); err != nil {
		return nil, err
	}
	return &Result{
		Names: names, SANActual: actual, SANMissing: missing,
		NotBefore: leaf.NotBefore, NotAfter: leaf.NotAfter,
		CertFile: certFile, KeyFile: keyFile, Issuer: leaf.Issuer.CommonName,
	}, nil
}

// account 取回或注册 ACME 账户，密钥加密存放在密钥库里（每个 CA 一把）。
func (m *Manager) account(ctx context.Context) (acme.Account, error) {
	dir := m.DirectoryURL()
	blob := "acme-account-" + slug(dir)
	raw, ok, err := m.opts.Secrets.GetBlob(blob)
	if err != nil {
		return acme.Account{}, fmt.Errorf("读取 ACME 账户密钥失败：%w", err)
	}
	var signer crypto.Signer
	if ok {
		signer, err = parseKey(raw)
		if err != nil {
			return acme.Account{}, fmt.Errorf("ACME 账户密钥损坏：%w", err)
		}
	} else {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return acme.Account{}, fmt.Errorf("生成 ACME 账户密钥失败：%w", err)
		}
		pemBytes, err := encodeKey(k)
		if err != nil {
			return acme.Account{}, err
		}
		if err := m.opts.Secrets.PutBlob(blob, pemBytes); err != nil {
			return acme.Account{}, fmt.Errorf("保存 ACME 账户密钥失败：%w", err)
		}
		signer = k
	}

	client := &acme.Client{Directory: dir, UserAgent: m.opts.UserAgent, PollTimeout: 5 * time.Minute}
	acct := acme.Account{PrivateKey: signer, TermsOfServiceAgreed: true}
	if m.opts.Email != "" {
		acct.Contact = []string{"mailto:" + m.opts.Email}
	}
	// 先按“只查不建”问一次；不存在再注册。
	got, err := client.GetAccount(ctx, acct)
	if err == nil && got.Status == acme.StatusValid {
		return got, nil
	}
	created, err := client.NewAccount(ctx, acct)
	if err != nil {
		return acme.Account{}, fmt.Errorf("注册 ACME 账户失败：%w", err)
	}
	return created, nil
}

// IssueSelfSigned 用内置 CA 签一张自签证书（不需要联网）。
func (m *Manager) IssueSelfSigned(certID string, names []string) (*Result, error) {
	names = normalizeNames(names)
	if len(names) == 0 {
		return nil, errors.New("至少需要一个域名")
	}
	caCert, caKey, err := m.selfCA()
	if err != nil {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("生成私钥失败：%w", err)
	}
	tmpl, err := leafTemplate(names)
	if err != nil {
		return nil, err
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
	if err != nil {
		return nil, fmt.Errorf("签发自签证书失败：%w", err)
	}
	keyPEM, err := encodeKey(key)
	if err != nil {
		return nil, err
	}
	chain := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caCert.Raw})...)
	return m.save(certID, chain, keyPEM, names)
}

// RootCA 返回内置 CA 的证书（供用户下载安装到客户端）。
func (m *Manager) RootCA() ([]byte, error) {
	caCert, _, err := m.selfCA()
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caCert.Raw}), nil
}

func (m *Manager) selfCA() (*x509.Certificate, *ecdsa.PrivateKey, error) {
	certPEM, okCert, err := m.opts.Secrets.GetBlob("selfca-cert")
	if err != nil {
		return nil, nil, err
	}
	keyPEM, okKey, err := m.opts.Secrets.GetBlob("selfca-key")
	if err != nil {
		return nil, nil, err
	}
	if okCert && okKey {
		cert, err := ParseLeaf(certPEM)
		if err != nil {
			return nil, nil, fmt.Errorf("内置 CA 证书损坏：%w", err)
		}
		signer, err := parseKey(keyPEM)
		if err != nil {
			return nil, nil, fmt.Errorf("内置 CA 私钥损坏：%w", err)
		}
		ec, ok := signer.(*ecdsa.PrivateKey)
		if !ok {
			return nil, nil, errors.New("内置 CA 私钥类型异常")
		}
		return cert, ec, nil
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("生成内置 CA 私钥失败：%w", err)
	}
	serial, err := randSerial()
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkixName("fnSite 内置 CA"),
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, fmt.Errorf("生成内置 CA 失败：%w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	keyPEMBytes, err := encodeKey(key)
	if err != nil {
		return nil, nil, err
	}
	certPEMBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := m.opts.Secrets.PutBlob("selfca-cert", certPEMBytes); err != nil {
		return nil, nil, err
	}
	if err := m.opts.Secrets.PutBlob("selfca-key", keyPEMBytes); err != nil {
		return nil, nil, err
	}
	return cert, key, nil
}

// Import 校验并保存一份导入的证书（必须证书与私钥配对、含至少一个 names、未过期）。
func (m *Manager) Import(certID string, chainPEM, keyPEM []byte, names []string) (*Result, error) {
	leaf, err := ParseLeaf(chainPEM)
	if err != nil {
		return nil, fmt.Errorf("证书解析失败：%w", err)
	}
	signer, err := parseKey(keyPEM)
	if err != nil {
		return nil, fmt.Errorf("私钥解析失败：%w", err)
	}
	if !publicKeysEqual(leaf.PublicKey, signer.Public()) {
		return nil, errors.New("证书与私钥不匹配（不是同一对）")
	}
	if time.Now().After(leaf.NotAfter) {
		return nil, fmt.Errorf("证书已于 %s 过期", leaf.NotAfter.Format("2006-01-02"))
	}
	actual := sanOf(leaf)
	if len(names) > 0 {
		names = normalizeNames(names)
		if len(missingNames(names, actual)) > 0 {
			return nil, fmt.Errorf("证书不含域名 %s（实际 SAN：%s）", strings.Join(missingNames(names, actual), ", "), strings.Join(actual, ", "))
		}
	} else {
		names = actual
	}
	return m.save(certID, chainPEM, keyPEM, names)
}

// ParseLeaf 从 PEM 链里取第一张证书。
func ParseLeaf(chainPEM []byte) (*x509.Certificate, error) {
	rest := chainPEM
	for {
		var blk *pem.Block
		blk, rest = pem.Decode(rest)
		if blk == nil {
			return nil, errors.New("没有找到 PEM 格式的证书")
		}
		if blk.Type == "CERTIFICATE" {
			return x509.ParseCertificate(blk.Bytes)
		}
	}
}

// sanOf 返回证书里的 DNS SAN（不含 IP），已排序。
func sanOf(cert *x509.Certificate) []string {
	out := append([]string(nil), cert.DNSNames...)
	sort.Strings(out)
	return out
}

// missingNames 返回期望但不在 actual 里的标识（大小写不敏感）。
func missingNames(expected, actual []string) []string {
	have := make(map[string]bool, len(actual))
	for _, a := range actual {
		have[strings.ToLower(a)] = true
	}
	var missing []string
	for _, e := range expected {
		if !have[strings.ToLower(e)] {
			missing = append(missing, e)
		}
	}
	return missing
}

func normalizeNames(names []string) []string {
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, n := range names {
		n = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(n, ".")))
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
