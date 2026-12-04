// Package clientca 生成客户端 CA、签发客户端证书（mTLS，内核，不依赖任何平台）。
//
// 只有一个客户端 CA，和自签站点用的 Caddy 内置 CA 分开；站点除了要求证书由它签发，还只接受允许名单里的证书，
// 所以 CA 私钥即使泄露，别人新签的证书也进不来。客户端私钥只在签发时打包进 .p12 返回一次，不保存。
package clientca

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"software.sslmate.com/src/go-pkcs12"
)

// Forever 是“永不过期”的写法（RFC 5280 4.1.2.5）。
var Forever = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)

type CA struct {
	Cert *x509.Certificate
	Key  *ecdsa.PrivateKey
}

// New 生成客户端 CA：ECDSA P-256，永久有效。名字带随机编号、不含设备名（TLS 1.2 下“可接受的 CA”是明文发给客户端的）。
func New() (certPEM, keyPEM string, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	tag := make([]byte, 4)
	rand.Read(tag)
	tmpl := &x509.Certificate{
		SerialNumber:          randSerial(),
		Subject:               pkix.Name{CommonName: "Site Station Client CA " + hex.EncodeToString(tag), Organization: []string{"Site Station"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              Forever,
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return "", "", err
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})), nil
}

func Load(certPEM, keyPEM string) (*CA, error) {
	cert, err := ParseCert(certPEM)
	if err != nil {
		return nil, fmt.Errorf("客户端 CA 证书：%w", err)
	}
	b, _ := pem.Decode([]byte(keyPEM))
	if b == nil {
		return nil, errors.New("客户端 CA 私钥格式不对")
	}
	key, err := x509.ParseECPrivateKey(b.Bytes)
	if err != nil {
		return nil, fmt.Errorf("客户端 CA 私钥：%w", err)
	}
	return &CA{Cert: cert, Key: key}, nil
}

func ParseCert(certPEM string) (*x509.Certificate, error) {
	b, _ := pem.Decode([]byte(certPEM))
	if b == nil || b.Type != "CERTIFICATE" {
		return nil, errors.New("证书格式不对")
	}
	return x509.ParseCertificate(b.Bytes)
}

type Issued struct {
	CertPEM  string
	NotAfter time.Time
	P12      []byte
	Password string
}

// Issue 签发一张客户端证书，连同私钥打包成带密码的 .p12。私钥只存在于返回的 .p12 里。
// .p12 用 LegacyDES（3DES + SHA-1）：iOS、Android、Windows、macOS 都能导入；加密强度靠随机密码弥补。
func (ca *CA) Issue(name string, notAfter time.Time) (*Issued, error) {
	if notAfter.After(ca.Cert.NotAfter) {
		notAfter = ca.Cert.NotAfter
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          randSerial(),
		Subject:               pkix.Name{CommonName: name, Organization: []string{"Site Station"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              notAfter,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.Cert, &key.PublicKey, ca.Key)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	pw := password()
	p12, err := pkcs12.LegacyDES.Encode(key, leaf, nil, pw)
	if err != nil {
		return nil, err
	}
	return &Issued{
		CertPEM:  string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		NotAfter: leaf.NotAfter,
		P12:      p12,
		Password: pw,
	}, nil
}

func randSerial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	return n.Add(n, big.NewInt(1))
}

// password 生成 16 位随机密码（约 93 位熵），去掉容易看错的字符，每 4 位一组方便手机上输入。
func password() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789"
	var sb strings.Builder
	for i := range 16 {
		if i > 0 && i%4 == 0 {
			sb.WriteByte('-')
		}
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		sb.WriteByte(alphabet[n.Int64()])
	}
	return sb.String()
}
