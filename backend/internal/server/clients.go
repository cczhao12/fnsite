package server

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"sitestation/internal/clientca"
	"sitestation/internal/model"
)

// 客户端证书（mTLS）：只有吊销证书，没有吊销 CA 的操作；CA 在第一次需要时自动生成，界面上看不到。

type clientView struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	State     string     `json:"state"` // ok / revoked / expired
	IssuedAt  time.Time  `json:"issued_at"`
	NotAfter  time.Time  `json:"not_after"`
	Forever   bool       `json:"forever"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	Sites     []string   `json:"sites"` // 空表示所有开启了 mTLS 的站点
}

func newClientView(c model.ClientCert, now time.Time) clientView {
	v := clientView{ID: c.ID, Name: c.Name, State: "ok", IssuedAt: c.IssuedAt, NotAfter: c.NotAfter, Forever: !c.NotAfter.Before(clientca.Forever), RevokedAt: c.RevokedAt, Sites: c.Sites}
	if v.Sites == nil {
		v.Sites = []string{}
	}
	switch {
	case c.RevokedAt != nil:
		v.State = "revoked"
	case !now.Before(c.NotAfter):
		v.State = "expired"
	}
	return v
}

func (s *Server) listClients(w http.ResponseWriter, r *http.Request) error {
	st := s.current()
	now := time.Now()
	out := make([]clientView, 0, len(st.ClientCerts))
	for _, c := range st.ClientCerts {
		out = append(out, newClientView(c, now))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// clientCA 取客户端 CA；还没有时生成一个，随这次修改一起保存。已有但读不出来时报错，不重新生成（否则所有已签发的证书都会失效）。
func (s *Server) clientCA(c *change) (*clientca.CA, error) {
	v, ok := c.put[model.ClientCASecret]
	if !ok {
		var err error
		v, err = s.store.LoadSecret(model.ClientCASecret)
		if errors.Is(err, os.ErrNotExist) {
			certPEM, keyPEM, gerr := clientca.New()
			if gerr != nil {
				return nil, fmt.Errorf("生成客户端 CA 失败：%w", gerr)
			}
			v = map[string]string{"cert_pem": certPEM, "key_pem": keyPEM}
			c.put[model.ClientCASecret] = v
		} else if err != nil {
			return nil, fmt.Errorf("读取客户端 CA 失败：%w", err)
		}
	}
	return clientca.Load(v["cert_pem"], v["key_pem"])
}

var clientYears = map[int]bool{0: true, 1: true, 2: true, 5: true, 10: true}

// issueClient 签发客户端证书。.p12（含私钥）只在这次响应里返回，不保存。
func (s *Server) issueClient(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name  string `json:"name"`
		Years int      `json:"years"` // 0 表示永久
		Sites []string `json:"sites"` // 空表示所有开启了 mTLS 的站点
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return badRequest("请填写名称")
	}
	if utf8.RuneCountInString(in.Name) > 64 {
		return badRequest("名称太长")
	}
	if !clientYears[in.Years] {
		return badRequest("不支持的有效期")
	}
	now := time.Now()
	notAfter := clientca.Forever
	valid := "永久"
	if in.Years > 0 {
		notAfter = now.AddDate(in.Years, 0, 0)
		valid = fmt.Sprintf("%d 年", in.Years)
	}
	var iss *clientca.Issued
	cc := model.ClientCert{ID: newID(), Name: in.Name, IssuedAt: now}
	err := s.mutate(func(c *change) error {
		sites, err := checkClientSites(c.st, in.Sites)
		if err != nil {
			return err
		}
		cc.Sites = sites
		ca, err := s.clientCA(c)
		if err != nil {
			return err
		}
		if iss, err = ca.Issue(in.Name, notAfter); err != nil {
			return fmt.Errorf("签发失败：%w", err)
		}
		cc.CertPEM, cc.NotAfter = iss.CertPEM, iss.NotAfter
		c.st.ClientCerts = append([]model.ClientCert{cc}, c.st.ClientCerts...)
		c.logMsg = fmt.Sprintf("%s 签发客户端证书“%s”（%s）", userOf(r).Name, in.Name, valid)
		c.logCat = catCert
		return nil
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"client":   newClientView(cc, now),
		"p12":      base64.StdEncoding.EncodeToString(iss.P12),
		"password": iss.Password,
	})
	return nil
}

// checkClientSites：指定的站点必须存在且开着 mTLS；去重。
func checkClientSites(st *model.State, ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		if slices.Contains(out, id) {
			continue
		}
		site := findSite(st, id)
		if site == nil || !site.HTTPS() || !site.MTLS {
			return nil, badRequest("站点不存在或没有开启 mTLS")
		}
		out = append(out, id)
	}
	return out, nil
}

// setClientSites 修改证书能访问的站点，立即生效，不用重新签发。
func (s *Server) setClientSites(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Sites []string `json:"sites"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	id := r.PathValue("id")
	var view clientView
	err := s.mutate(func(c *change) error {
		for i := range c.st.ClientCerts {
			cc := &c.st.ClientCerts[i]
			if cc.ID != id {
				continue
			}
			sites, err := checkClientSites(c.st, in.Sites)
			if err != nil {
				return err
			}
			cc.Sites = sites
			scope := "所有开启了 mTLS 的站点"
			if len(sites) > 0 {
				hosts := make([]string, 0, len(sites))
				for _, sid := range sites {
					hosts = append(hosts, findSite(c.st, sid).Host)
				}
				scope = strings.Join(hosts, ", ")
			}
			c.logMsg = fmt.Sprintf("%s 修改客户端证书“%s”可访问的站点：%s", userOf(r).Name, cc.Name, scope)
			c.logCat = catCert
			view = newClientView(*cc, time.Now())
			return nil
		}
		return notFound("客户端证书")
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

func (s *Server) revokeClient(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	var view clientView
	err := s.mutate(func(c *change) error {
		for i := range c.st.ClientCerts {
			cc := &c.st.ClientCerts[i]
			if cc.ID != id {
				continue
			}
			if cc.RevokedAt == nil {
				now := time.Now()
				cc.RevokedAt = &now
				c.logMsg = fmt.Sprintf("%s 吊销客户端证书“%s”", userOf(r).Name, cc.Name)
				c.logCat = catCert
			}
			view = newClientView(*cc, time.Now())
			return nil
		}
		return notFound("客户端证书")
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

// deleteClient 删除记录。只有已吊销或已过期的才能删除，有效的要先吊销（用户决定）。
func (s *Server) deleteClient(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	err := s.mutate(func(c *change) error {
		for i, cc := range c.st.ClientCerts {
			if cc.ID == id {
				if cc.Valid(time.Now()) {
					return conflict("有效的客户端证书要先吊销才能删除")
				}
				c.st.ClientCerts = append(c.st.ClientCerts[:i], c.st.ClientCerts[i+1:]...)
				c.logMsg = fmt.Sprintf("%s 删除客户端证书“%s”", userOf(r).Name, cc.Name)
				c.logCat = catCert
				return nil
			}
		}
		return notFound("客户端证书")
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
