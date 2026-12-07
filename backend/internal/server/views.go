package server

import (
	"errors"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"sitestation/internal/caddycfg"
	"sitestation/internal/engine"
	"sitestation/internal/model"
)

// 证书申请状态来自 Caddy 事件，只在内存里。

type nameStatus struct {
	obtaining time.Time
	obtained  time.Time
	failed    time.Time
	err       string
}

type tracker struct {
	mu sync.Mutex
	m  map[string]*nameStatus
}

func (t *tracker) record(ev engine.CertEvent) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m == nil {
		t.m = map[string]*nameStatus{}
	}
	k := strings.ToLower(ev.Identifier)
	st := t.m[k]
	if st == nil {
		st = &nameStatus{}
		t.m[k] = st
	}
	now := time.Now()
	switch ev.Name {
	case "cert_obtaining":
		st.obtaining = now
	case "cert_obtained":
		st.obtained, st.err = now, ""
	case "cert_failed":
		st.failed, st.err = now, ev.Err
	}
}

func (t *tracker) get(name string) nameStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	if s := t.m[strings.ToLower(name)]; s != nil {
		return *s
	}
	return nameStatus{}
}

type progress struct {
	Step  int       `json:"step"`
	Since time.Time `json:"since"`
}

type certView struct {
	ID           string     `json:"id"`
	Source       string     `json:"source"`
	Names        []string   `json:"names"`
	State        string     `json:"state"`                // ok pending failed expiring expired
	NotBefore    *time.Time `json:"not_before,omitempty"` // 和 not_after 来自同一张证书，界面画有效期进度
	NotAfter     *time.Time `json:"not_after,omitempty"`
	Issuer       string     `json:"issuer,omitempty"`
	CredentialID string     `json:"credential_id,omitempty"`
	CA           string     `json:"ca,omitempty"`
	Error        string     `json:"error,omitempty"`
	Progress     *progress  `json:"progress,omitempty"`
	Sites        []string   `json:"sites"`
	Share        bool       `json:"share,omitempty"`
	ShareDirs    []string   `json:"share_dirs,omitempty"`
	ShareError   string     `json:"share_error,omitempty"`
	ShareRoot    string     `json:"share_root,omitempty"`
}

// expiringDays：上传的证书剩余天数小于等于这个值时提醒更换。
const expiringDays = 30

// snapshot 是一次计算出的派生状态：证书视图、站点问题。
type snapshot struct {
	issued   []caddycfg.Issued
	certs    map[string]*certView
	busyPort int // 最近一次加载因这个端口被占用而失败
}

func (s *Server) snapshot(st *model.State) *snapshot {
	sn := &snapshot{issued: caddycfg.LoadIssued(st, s.store.LoadSecret, s.store.CaddyDir()), certs: map[string]*certView{}}
	_, _, sn.busyPort = s.loadStatus()
	byCert := map[string][]caddycfg.Issued{}
	for _, is := range sn.issued {
		byCert[is.CertID] = append(byCert[is.CertID], is)
	}
	now := time.Now()
	for _, c := range st.Certificates {
		v := &certView{ID: c.ID, Source: c.Source, Names: c.Names, CredentialID: c.CredentialID, CA: c.CA, Sites: []string{}, Share: c.Share}
		if c.Share {
			sh := s.shareOf(c.ID)
			v.ShareDirs, v.ShareError, v.ShareRoot = sh.dirs, sh.err, s.p.ShareDir()
		}
		files := byCert[c.ID]
		if c.Source == model.SourceUpload {
			if len(files) > 0 {
				leaf := files[0].Leaf
				v.NotBefore, v.NotAfter = &leaf.NotBefore, &leaf.NotAfter
				if len(leaf.Issuer.Organization) > 0 {
					v.Issuer = leaf.Issuer.Organization[0]
				} else {
					v.Issuer = leaf.Issuer.CommonName
				}
				v.State = expiryState(leaf.NotAfter, now, true)
			} else {
				v.State, v.Error = "failed", "证书文件读不出来"
			}
			sn.certs[c.ID] = v
			continue
		}
		have := map[string]caddycfg.Issued{}
		for _, f := range files {
			have[f.Name] = f
		}
		var pending, failed bool
		var since time.Time
		var minNotAfter, minNotBefore time.Time
		for _, n := range c.Names {
			ts := s.track.get(n)
			if f, ok := have[n]; ok {
				if minNotAfter.IsZero() || f.Leaf.NotAfter.Before(minNotAfter) {
					minNotAfter, minNotBefore = f.Leaf.NotAfter, f.Leaf.NotBefore
				}
				continue
			}
			if !ts.failed.IsZero() && !ts.failed.Before(ts.obtaining) {
				failed = true
				if v.Error == "" {
					v.Error = ts.err
				}
			} else {
				pending = true
				if !ts.obtaining.IsZero() && (since.IsZero() || ts.obtaining.Before(since)) {
					since = ts.obtaining
				}
			}
		}
		switch {
		case failed:
			v.State = "failed"
		case pending:
			v.State = "pending"
			step := 2
			if since.IsZero() {
				since, step = now, 1
			}
			v.Progress = &progress{Step: step, Since: since}
		default:
			v.NotBefore, v.NotAfter = &minNotBefore, &minNotAfter
			v.State = expiryState(minNotAfter, now, false)
		}
		sn.certs[c.ID] = v
	}
	for _, site := range st.Sites {
		if !site.Enabled || !site.HTTPS() {
			continue
		}
		seen := map[string]bool{}
		for _, is := range caddycfg.Pick(site, sn.issued) {
			if v := sn.certs[is.CertID]; v != nil && !seen[is.CertID] {
				seen[is.CertID] = true
				v.Sites = append(v.Sites, site.ID)
			}
		}
	}
	return sn
}

func expiryState(notAfter, now time.Time, manual bool) string {
	switch {
	case now.After(notAfter):
		return "expired"
	case manual && notAfter.Sub(now) <= expiringDays*24*time.Hour:
		return "expiring"
	default:
		return "ok"
	}
}

func (sn *snapshot) certList(st *model.State) []*certView {
	out := make([]*certView, 0, len(st.Certificates))
	for _, c := range st.Certificates {
		out = append(out, sn.certs[c.ID])
	}
	return out
}

type siteIssue struct {
	Code string `json:"code"`
	Days int    `json:"days,omitempty"`
	Port int    `json:"port,omitempty"`
}

type siteView struct {
	model.Site
	Issues []siteIssue `json:"issues"`
}

func (sn *snapshot) siteView(st *model.State, site model.Site) siteView {
	v := siteView{Site: site, Issues: []siteIssue{}}
	if !site.Enabled {
		return v
	}
	if p := sn.busyPort; p > 0 && (site.Port == p || site.RedirectFrom() == p) {
		v.Issues = append(v.Issues, siteIssue{Code: "port_busy", Port: p})
	}
	if site.Kind == model.KindDir && !dirReadable(site.Dir) {
		v.Issues = append(v.Issues, siteIssue{Code: "dir_denied"})
	}
	if !site.HTTPS() {
		return v
	}
	if picked := caddycfg.Pick(site, sn.issued); len(picked) > 0 {
		leaf := picked[0].Leaf
		now := time.Now()
		if now.After(leaf.NotAfter) {
			v.Issues = append(v.Issues, siteIssue{Code: "cert_expired"})
		} else if c := findCert(st, picked[0].CertID); c != nil && c.Source == model.SourceUpload {
			if d := int(leaf.NotAfter.Sub(now).Hours() / 24); d <= expiringDays {
				v.Issues = append(v.Issues, siteIssue{Code: "cert_expiring", Days: d})
			}
		}
		return v
	}
	// 没有可用的证书：看看是在申请中、失败了，还是根本没有覆盖它的证书
	var states []string
	for _, c := range st.Certificates {
		if site.CertID != "" && c.ID != site.CertID {
			continue
		}
		if site.CertID == "" && !coversHost(c, site.Host) {
			continue
		}
		if cv := sn.certs[c.ID]; cv != nil {
			states = append(states, cv.State)
		}
	}
	code := "no_cert"
	for _, want := range []string{"pending", "failed", "expired"} {
		if contains(states, want) {
			code = map[string]string{"pending": "cert_pending", "failed": "cert_failed", "expired": "cert_expired"}[want]
			break
		}
	}
	v.Issues = append(v.Issues, siteIssue{Code: code})
	return v
}

func coversHost(c model.Certificate, host string) bool {
	for _, n := range c.Names {
		if caddycfg.Covers(n, host) >= 0 {
			return true
		}
	}
	return false
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// dirReadable 以应用用户的身份试着列一下目录。
func dirReadable(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer f.Close()
	_, err = f.Readdirnames(1)
	return err == nil || errors.Is(err, io.EOF)
}

func ports(st *model.State) []int {
	set := map[int]bool{}
	for _, s := range st.Sites {
		if s.Enabled {
			for _, e := range s.Entries() {
				set[e.Port] = true
			}
		}
	}
	out := make([]int, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Ints(out)
	return out
}
