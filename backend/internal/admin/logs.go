package admin

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Event 是一条审计/事件记录。
type Event struct {
	TS     time.Time `json:"ts"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Target string    `json:"target,omitempty"`
	Detail string    `json:"detail,omitempty"`
	Result string    `json:"result,omitempty"`
}

// EventLog 追加写 logs/events.jsonl。
type EventLog struct {
	path string
	mu   sync.Mutex
}

// OpenEventLog 打开（或创建）事件日志。
func OpenEventLog(dir string) (*EventLog, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &EventLog{path: filepath.Join(dir, "events.jsonl")}, nil
}

// Add 追加一条事件；失败只返回错误，不影响主流程。
func (l *EventLog) Add(ev Event) error {
	if ev.TS.IsZero() {
		ev.TS = time.Now().UTC()
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		return err
	}
	return nil
}

// Tail 返回最近 n 条事件（可过滤 action 前缀）。
func (l *EventLog) Tail(n int, actionPrefix string) ([]Event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.Open(l.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var all []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		var ev Event
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			continue
		}
		if actionPrefix != "" && !strings.HasPrefix(ev.Action, actionPrefix) {
			continue
		}
		all = append(all, ev)
	}
	if n > 0 && len(all) > n {
		all = all[len(all)-n:]
	}
	// 最新的在前
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	return all, nil
}

// AccessEntry 是给 UI 用的访问日志条目（已从 Caddy 原始 JSON 归一）。
type AccessEntry struct {
	TS       time.Time `json:"ts"`
	Host     string    `json:"host"`
	Method   string    `json:"method"`
	URI      string    `json:"uri"`
	Status   int       `json:"status"`
	Duration float64   `json:"duration_ms"`
	Size     int64     `json:"size"`
	RemoteIP string    `json:"remote_ip"`
	UA       string    `json:"ua,omitempty"`
}

// readAccess 读取最近的访问日志。
//
// Caddy 的 file writer 会滚动成 access-<时间戳>.jsonl，所以按修改时间倒序读多个文件，
// 只从每个文件尾部读一段（够填满 limit 即可），避免把 20MB 全读进内存。
func readAccess(dir string, limit int, hostFilter, statusFilter string) ([]AccessEntry, error) {
	if limit <= 0 || limit > 2000 {
		limit = 200
	}
	paths, err := filepath.Glob(filepath.Join(dir, "access*.jsonl"))
	if err != nil {
		return nil, err
	}
	sort.Slice(paths, func(i, j int) bool {
		si, _ := os.Stat(paths[i])
		sj, _ := os.Stat(paths[j])
		if si == nil || sj == nil {
			return paths[i] < paths[j]
		}
		return si.ModTime().After(sj.ModTime())
	})

	var out []AccessEntry
	for _, p := range paths {
		lines, err := tailLines(p, 4096)
		if err != nil {
			continue
		}
		for i := len(lines) - 1; i >= 0 && len(out) < limit; i-- {
			e, ok := parseAccessLine(lines[i])
			if !ok {
				continue
			}
			if hostFilter != "" && !strings.EqualFold(e.Host, hostFilter) {
				continue
			}
			if statusFilter != "" && !statusMatch(e.Status, statusFilter) {
				continue
			}
			out = append(out, e)
		}
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func statusMatch(status int, filter string) bool {
	switch filter {
	case "2xx":
		return status >= 200 && status < 300
	case "3xx":
		return status >= 300 && status < 400
	case "4xx":
		return status >= 400 && status < 500
	case "5xx":
		return status >= 500
	default:
		var want int
		for _, c := range filter {
			if c < '0' || c > '9' {
				return true
			}
			want = want*10 + int(c-'0')
		}
		return status == want
	}
}

func parseAccessLine(line string) (AccessEntry, bool) {
	if !strings.Contains(line, "http.log.access") {
		return AccessEntry{}, false
	}
	var raw struct {
		TS      float64 `json:"ts"`
		Request struct {
			RemoteIP string `json:"remote_ip"`
			Host     string `json:"host"`
			Method   string `json:"method"`
			URI      string `json:"uri"`
			Headers  struct {
				UserAgent []string `json:"User-Agent"`
			} `json:"headers"`
		} `json:"request"`
		Status   int     `json:"status"`
		Size     int64   `json:"size"`
		Duration float64 `json:"duration"`
	}
	if err := json.Unmarshal([]byte(line), &raw); err != nil {
		return AccessEntry{}, false
	}
	e := AccessEntry{
		Host: raw.Request.Host, Method: raw.Request.Method, URI: raw.Request.URI,
		Status: raw.Status, Size: raw.Size, RemoteIP: raw.Request.RemoteIP,
		Duration: raw.Duration * 1000,
	}
	if len(raw.Request.Headers.UserAgent) > 0 {
		e.UA = raw.Request.Headers.UserAgent[0]
	}
	sec := int64(raw.TS)
	e.TS = time.Unix(sec, int64((raw.TS-float64(sec))*1e9)).UTC()
	return e, true
}

// tailLines 只读文件尾部（最多 maxLines 行），避免整文件载入。
func tailLines(path string, maxLines int) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	const chunk = 512 * 1024
	size := st.Size()
	readSize := int64(chunk)
	if size < readSize {
		readSize = size
	}
	buf := make([]byte, readSize)
	if _, err := f.ReadAt(buf, size-readSize); err != nil {
		// 末尾读取可能返回 EOF，忽略
	}
	s := string(buf)
	if size > readSize {
		if idx := strings.IndexByte(s, '\n'); idx >= 0 {
			s = s[idx+1:]
		}
	}
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return lines, nil
}

// ClearAccess 清空访问日志。
//
// 只截断不删除：Caddy 的 file writer 拿着已打开的 fd 一直在追加，
// 删掉文件后它会继续往那个已 unlink 的 inode 里写，界面上就会「清了还是空的」直到下次滚动。
// 截断到 0 字节后，O_APPEND 的写入会从文件头继续，新记录正常可见。
func ClearAccess(dir string) (int, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "access*.jsonl"))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range paths {
		if err := os.Truncate(p, 0); err != nil && !os.IsNotExist(err) {
			return n, err
		}
		n++
	}
	return n, nil
}

// Clear 清空事件日志，返回被清掉的字节数（同样只截断）。
func (l *EventLog) Clear() (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var size int64
	if st, err := os.Stat(l.path); err == nil {
		size = st.Size()
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return size, err
	}
	return size, f.Close()
}
