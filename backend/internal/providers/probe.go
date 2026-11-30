package providers

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/libdns/cloudflare"
)

var httpClient = &http.Client{Timeout: 20 * time.Second}

// probeAlidns 调用阿里云 DescribeDomains（只读），签名方式见阿里云 RPC 风格 API 文档。
func probeAlidns(ctx context.Context, v map[string]string) ([]string, error) {
	nonce := make([]byte, 16)
	rand.Read(nonce)
	p := map[string]string{
		"Format": "JSON", "Version": "2015-01-09", "AccessKeyId": v["access_key_id"],
		"SignatureMethod": "HMAC-SHA1", "SignatureVersion": "1.0", "SignatureNonce": hex.EncodeToString(nonce),
		"Timestamp": time.Now().UTC().Format("2006-01-02T15:04:05Z"), "Action": "DescribeDomains", "PageSize": "100",
	}
	keys := make([]string, 0, len(p))
	for k := range p {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	enc := func(s string) string {
		return strings.NewReplacer("+", "%20", "*", "%2A", "%7E", "~").Replace(url.QueryEscape(s))
	}
	var canon []string
	for _, k := range keys {
		canon = append(canon, enc(k)+"="+enc(p[k]))
	}
	toSign := "GET&%2F&" + enc(strings.Join(canon, "&"))
	mac := hmac.New(sha1.New, []byte(v["access_key_secret"]+"&"))
	mac.Write([]byte(toSign))
	p["Signature"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	q := url.Values{}
	for k, val := range p {
		q.Set(k, val)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://alidns.aliyuncs.com/?"+q.Encode(), nil)
	var out struct {
		Code    string
		Message string
		Domains struct {
			Domain []struct{ DomainName string }
		}
	}
	if err := doJSON(req, &out); err != nil {
		return nil, err
	}
	if out.Code != "" {
		return nil, fmt.Errorf("阿里云返回 %s：%s", out.Code, out.Message)
	}
	var zones []string
	for _, d := range out.Domains.Domain {
		zones = append(zones, d.DomainName)
	}
	return zones, nil
}

// probeTencent 调用 DNSPod DescribeDomainList（只读），签名方式 TC3-HMAC-SHA256。
func probeTencent(ctx context.Context, v map[string]string) ([]string, error) {
	const host, service, action, version = "dnspod.tencentcloudapi.com", "dnspod", "DescribeDomainList", "2021-03-23"
	body := []byte(`{}`)
	now := time.Now().UTC()
	ts := fmt.Sprint(now.Unix())
	date := now.Format("2006-01-02")
	sum := func(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
	hm := func(key []byte, s string) []byte {
		m := hmac.New(sha256.New, key)
		m.Write([]byte(s))
		return m.Sum(nil)
	}
	canonReq := "POST\n/\n\ncontent-type:application/json\nhost:" + host + "\n\ncontent-type;host\n" + sum(body)
	scope := date + "/" + service + "/tc3_request"
	toSign := "TC3-HMAC-SHA256\n" + ts + "\n" + scope + "\n" + sum([]byte(canonReq))
	key := hm(hm(hm([]byte("TC3"+v["secret_key"]), date), service), "tc3_request")
	sig := hex.EncodeToString(hm(key, toSign))
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+host, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Host", host)
	req.Header.Set("X-TC-Action", action)
	req.Header.Set("X-TC-Version", version)
	req.Header.Set("X-TC-Timestamp", ts)
	req.Header.Set("Authorization", "TC3-HMAC-SHA256 Credential="+v["secret_id"]+"/"+scope+", SignedHeaders=content-type;host, Signature="+sig)
	var out struct {
		Response struct {
			Error      *struct{ Code, Message string }
			DomainList []struct{ Name string }
		}
	}
	if err := doJSON(req, &out); err != nil {
		return nil, err
	}
	if e := out.Response.Error; e != nil {
		if e.Code == "ResourceNotFound.NoDataOfDomain" {
			return nil, nil
		}
		return nil, fmt.Errorf("腾讯云返回 %s：%s", e.Code, e.Message)
	}
	var zones []string
	for _, d := range out.Response.DomainList {
		zones = append(zones, d.Name)
	}
	return zones, nil
}

func probeCloudflare(ctx context.Context, v map[string]string) ([]string, error) {
	p := &cloudflare.Provider{APIToken: v["api_token"]}
	zs, err := p.ListZones(ctx)
	if err != nil {
		return nil, fmt.Errorf("Cloudflare：%w", err)
	}
	var zones []string
	for _, z := range zs {
		zones = append(zones, strings.TrimSuffix(z.Name, "."))
	}
	return zones, nil
}

func doJSON(req *http.Request, out any) error {
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("连接服务商失败：%w", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("服务商返回了无法识别的内容（HTTP %d）", resp.StatusCode)
	}
	return nil
}
