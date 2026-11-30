package caddycfg

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/caddyserver/certmagic"

	"sitestation/internal/model"
)

type Issued struct {
	CertID  string
	Name    string // 申请时的名字，可能是 *.example.com；上传的证书是证书里的 SAN
	Leaf    *x509.Certificate
	CertKey string // 存储里的证书文件（相对 storageDir，上传的为空）
	KeyKey  string
}

// IssuerKey 返回证书在 Caddy 存储里的 issuer 目录名；上传的证书不在存储里，返回空。
func IssuerKey(c model.Certificate, staging bool) string {
	switch c.Source {
	case model.SourceSelf:
		return SelfCA
	case model.SourceACME:
		ca, err := CAURL(c, staging)
		if err != nil {
			return ""
		}
		return (&certmagic.ACMEIssuer{CA: ca}).IssuerKey()
	}
	return ""
}

// LoadIssued：Caddy 按名字各管一张证书，所以一条 Certificate 可能对应多张；还没签发的名字跳过。
func LoadIssued(st *model.State, secrets SecretFunc, storageDir string) []Issued {
	var out []Issued
	for _, c := range st.Certificates {
		if c.Source == model.SourceUpload {
			v, err := secrets(c.SecretKey())
			if err != nil {
				continue
			}
			leaf, err := ParseLeaf([]byte(v["cert_pem"]))
			if err != nil {
				continue
			}
			for _, n := range LeafNames(leaf) {
				out = append(out, Issued{CertID: c.ID, Name: n, Leaf: leaf})
			}
			continue
		}
		ik := IssuerKey(c, st.ACMEStaging)
		if ik == "" {
			continue
		}
		for _, name := range c.Names {
			ck := certmagic.StorageKeys.SiteCert(ik, name)
			b, err := os.ReadFile(filepath.Join(storageDir, filepath.FromSlash(ck)))
			if err != nil {
				continue
			}
			leaf, err := ParseLeaf(b)
			if err != nil {
				continue
			}
			out = append(out, Issued{CertID: c.ID, Name: name, Leaf: leaf, CertKey: ck, KeyKey: certmagic.StorageKeys.SitePrivateKey(ik, name)})
		}
	}
	return out
}

// PruneStorage 只删不属于任何现存证书的 certificates/<issuer>/<name>，staging 和正式目录都算现存。
func PruneStorage(st *model.State, storageDir string) ([]string, error) {
	keep := map[string]bool{}
	for _, c := range st.Certificates {
		for _, staging := range []bool{false, true} {
			ik := IssuerKey(c, staging)
			if ik == "" {
				continue
			}
			for _, name := range c.Names {
				keep[certmagic.StorageKeys.CertsSitePrefix(ik, name)] = true
			}
		}
	}
	root := filepath.Join(storageDir, "certificates")
	issuers, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, is := range issuers {
		if !is.IsDir() {
			continue
		}
		sites, err := os.ReadDir(filepath.Join(root, is.Name()))
		if err != nil {
			return removed, err
		}
		for _, site := range sites {
			key := "certificates/" + is.Name() + "/" + site.Name()
			if !site.IsDir() || keep[key] {
				continue
			}
			if err := os.RemoveAll(filepath.Join(storageDir, filepath.FromSlash(key))); err != nil {
				return removed, err
			}
			removed = append(removed, key)
		}
	}
	return removed, nil
}

func ParseLeaf(b []byte) (*x509.Certificate, error) {
	for {
		var blk *pem.Block
		blk, b = pem.Decode(b)
		if blk == nil {
			return nil, errors.New("没有找到 PEM 格式的证书")
		}
		if blk.Type == "CERTIFICATE" {
			return x509.ParseCertificate(blk.Bytes)
		}
	}
}

func LeafNames(c *x509.Certificate) []string {
	names := append([]string(nil), c.DNSNames...)
	for _, ip := range c.IPAddresses {
		names = append(names, ip.String())
	}
	if len(names) == 0 && c.Subject.CommonName != "" {
		names = append(names, c.Subject.CommonName)
	}
	return names
}

// Covers 返回匹配级别：0 完全匹配，1 泛域名（只匹配一级），-1 不覆盖。
func Covers(name, host string) int {
	name, host = strings.ToLower(name), strings.ToLower(host)
	if name == host {
		return 0
	}
	if net.ParseIP(host) != nil {
		return -1
	}
	if rest, ok := strings.CutPrefix(name, "*."); ok {
		if _, parent, ok := strings.Cut(host, "."); ok && parent == rest {
			return 1
		}
	}
	return -1
}

// Pick 返回空表示没有可用证书。指定时用其中覆盖该主机的那几张，都不覆盖仍按指定使用；
// 自动时完全匹配优先于泛域名，同级取到期最晚。
func Pick(site model.Site, all []Issued) []Issued {
	if site.CertID != "" {
		var hit, any []Issued
		for _, is := range all {
			if is.CertID != site.CertID {
				continue
			}
			any = append(any, is)
			if Covers(is.Name, site.Host) >= 0 {
				hit = append(hit, is)
			}
		}
		if len(hit) > 0 {
			return hit
		}
		return any
	}
	var best *Issued
	bestLevel := 2
	for i := range all {
		lv := Covers(all[i].Name, site.Host)
		if lv < 0 {
			continue
		}
		if lv < bestLevel || (lv == bestLevel && all[i].Leaf.NotAfter.After(best.Leaf.NotAfter)) {
			best, bestLevel = &all[i], lv
		}
	}
	if best == nil {
		return nil
	}
	return []Issued{*best}
}

func serialsOf(is []Issued) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range is {
		s := x.Leaf.SerialNumber.String()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
