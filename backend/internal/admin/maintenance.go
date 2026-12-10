package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"fnsite/internal/model"
)

// StartBackground 启动后台任务：启动时同步共享目录，之后定期检查续期。
func (s *Server) StartBackground(ctx context.Context) {
	s.SyncShare()
	s.resumePending()
	go func() {
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		// 启动后稍等一会儿再查一次，避免和应用启动抢 IO
		first := time.NewTimer(2 * time.Minute)
		pruneTicker := time.NewTicker(6 * time.Hour)
		defer pruneTicker.Stop()
		defer first.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-first.C:
			case <-ticker.C:
			case <-pruneTicker.C:
				s.pruneLogs()
			}
			s.renewDue(ctx)
		}
	}()
}

// resumePending 把上次进程被杀时"卡在签发中"的证书重新入队。
//
// 现场场景：签发到一半被 OOM/强杀杀掉 → 记录停在 pending，
// 而 renewDue 明确跳过 pending，于是这张证书永远不会自动重试。
func (s *Server) resumePending() {
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		return
	}
	now := time.Now()
	for _, c := range st.Certificates {
		if c.Source != model.SourceACME || c.Status != model.CertPending {
			continue
		}
		// 刚创建的可能还在跑，给 2 分钟宽限
		if !c.UpdatedAt.IsZero() && now.Sub(c.UpdatedAt) < 2*time.Minute {
			continue
		}
		s.jobsMu.Lock()
		_, running := s.jobs[c.ID]
		s.jobsMu.Unlock()
		if running {
			continue
		}
		s.events.Add(Event{Actor: "system", Action: "certificate.resume", Target: c.Name,
			Detail: "上次签发被中断，自动重新入队", Result: "pending"})
		go s.runIssue(c.ID, "system")
	}
}

// renewDue 检查到期时间，触发续期。
func (s *Server) renewDue(ctx context.Context) {
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		return
	}
	days := st.Settings.RenewDays
	if days < 7 {
		days = 30
	}
	deadline := time.Now().Add(time.Duration(days) * 24 * time.Hour)
	for _, c := range st.Certificates {
		if c.Source != model.SourceACME || c.Status == model.CertPending {
			continue
		}
		if c.Status == model.CertValid && c.NotAfter.After(deadline) {
			continue
		}
		if c.Status == model.CertError {
			// 失败后由用户点“重试”，或下次到期时再试；这里只在还剩不到 RenewDays/2 时重试一次
			if c.NotAfter.After(time.Now().Add(time.Duration(days/2) * 24 * time.Hour)) {
				continue
			}
		}
		if !c.NotAfter.IsZero() && c.NotAfter.Before(time.Now().Add(-24*time.Hour)) && c.Status == model.CertError {
			continue // 已过期很久且失败过，避免无限重试打爆 CA
		}
		s.events.Add(Event{Actor: "system", Action: "certificate.renew.start", Target: c.Name, Result: "pending"})
		go s.runIssue(c.ID, "system")
	}
}

// SyncShare 把开启了共享的证书同步到「文件管理 › 应用文件 › fnsite › certs」下，
// 方便其它容器 bind mount 读取。只管理自己创建的目录（带 .fnsite 标记），不碰用户目录。
func (s *Server) SyncShare() {
	share := s.cfg.Plat.ShareDir()
	if share == "" {
		return
	}
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		return
	}
	want := map[string]bool{}
	if st.Settings.PublishShare {
		for _, c := range st.Certificates {
			if !c.PublishShare || c.Status != model.CertValid || len(c.Names) == 0 {
				continue
			}
			certFile, keyFile, ok := s.cfg.Store.CertFiles(c.ID)
			if !ok {
				continue
			}
			certPEM, err := os.ReadFile(certFile)
			if err != nil {
				continue
			}
			keyPEM, err := os.ReadFile(keyFile)
			if err != nil {
				continue
			}
			dir := filepath.Join(share, safeFileName(c.Names[0]))
			if err := os.MkdirAll(dir, 0o700); err != nil {
				continue
			}
			if err := os.WriteFile(filepath.Join(dir, ".fnsite"), []byte(c.ID+"\n"), 0o600); err != nil {
				continue
			}
			if err := os.WriteFile(filepath.Join(dir, "fullchain.pem"), certPEM, 0o600); err != nil {
				continue
			}
			if err := os.WriteFile(filepath.Join(dir, "privkey.pem"), keyPEM, 0o600); err != nil {
				continue
			}
			want[dir] = true
		}
	}
	// 清理过期副本
	entries, err := os.ReadDir(share)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(share, e.Name())
		if want[dir] {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, ".fnsite")); err != nil {
			continue // 不是我们建的，不动
		}
		os.RemoveAll(dir)
	}
}

// pruneLogs 按设置里的保留天数清理滚动出来的访问日志。
func (s *Server) pruneLogs() {
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		return
	}
	days := st.Settings.LogKeepDays
	if days < 1 {
		days = 14
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	entries, err := os.ReadDir(s.cfg.Store.LogsDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "access") || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		full := filepath.Join(s.cfg.Store.LogsDir(), e.Name())
		info, err := os.Stat(full)
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			os.Remove(full)
		}
	}
}

// notify 把事件推送到用户配置的渠道。失败只记事件，不影响主流程。
func (s *Server) notify(topic, text string) {
	st, _, err := s.cfg.Store.Load()
	if err != nil {
		return
	}
	n := st.Settings.Notify
	client := &http.Client{Timeout: 10 * time.Second}
	if n.Webhook != "" {
		body, _ := json.Marshal(map[string]string{"topic": topic, "text": text})
		if resp, err := client.Post(n.Webhook, "application/json", bytes.NewReader(body)); err == nil {
			resp.Body.Close()
		}
	}
	if n.Bark != "" {
		base := strings.TrimRight(n.Bark, "/")
		url := base + "/" + topic + "/" + urlEscape(text)
		if resp, err := client.Get(url); err == nil {
			resp.Body.Close()
		}
	}
	if n.Telegram != "" {
		parts := strings.SplitN(n.Telegram, "|", 2)
		if len(parts) == 2 {
			api := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", parts[0])
			p := map[string]string{"chat_id": parts[1], "text": topic + "\n" + text}
			body, _ := json.Marshal(p)
			if resp, err := client.Post(api, "application/json", bytes.NewReader(body)); err == nil {
				resp.Body.Close()
			}
		}
	}
}

func urlEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		case r == ' ':
			b.WriteString("%20")
		case r == '\n':
			b.WriteString("%0A")
		case r < 0x80:
			fmt.Fprintf(&b, "%%%02X", r)
		default:
			b.WriteRune(r) // 中文直接交给浏览器/服务端按 UTF-8 处理
		}
	}
	return b.String()
}
