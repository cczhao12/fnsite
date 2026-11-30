package server

import (
	"bufio"
	"encoding/json"
	"log"
	"os"
	"sync"
	"time"
)

// 日志级别和分类（和前端 LogEntry 一致）。
const (
	lvInfo  = "info"
	lvWarn  = "warn"
	lvError = "error"

	catCert    = "cert"
	catConfig  = "config"
	catExport  = "export"
	catService = "service"
)

const keepLogs = 500

// LogEntry 不能写入任何密钥或 Cookie。
type LogEntry struct {
	Time     time.Time `json:"time"`
	Level    string    `json:"level"`
	Category string    `json:"category"`
	Message  string    `json:"message"`
}

// eventLog 保存最近的操作和证书事件：内存里一份，数据目录下 events.jsonl 一份（重启后还在）。
type eventLog struct {
	mu      sync.Mutex
	path    string
	entries []LogEntry
}

func newEventLog(path string) *eventLog {
	l := &eventLog{path: path}
	if f, err := os.Open(path); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			var e LogEntry
			if json.Unmarshal(sc.Bytes(), &e) == nil {
				l.entries = append(l.entries, e)
			}
		}
		f.Close()
		if len(l.entries) > keepLogs {
			l.entries = l.entries[len(l.entries)-keepLogs:]
			l.rewrite()
		}
	}
	return l
}

func (l *eventLog) rewrite() {
	tmp := l.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	enc := json.NewEncoder(f)
	for _, e := range l.entries {
		enc.Encode(e)
	}
	f.Close()
	os.Rename(tmp, l.path)
}

func (l *eventLog) add(level, category, msg string) {
	e := LogEntry{Time: time.Now(), Level: level, Category: category, Message: msg}
	log.Printf("[%s/%s] %s", category, level, msg)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, e)
	if len(l.entries) > keepLogs*2 {
		l.entries = l.entries[len(l.entries)-keepLogs:]
		l.rewrite()
		return
	}
	if f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		json.NewEncoder(f).Encode(e)
		f.Close()
	}
}

func (l *eventLog) clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = nil
	l.rewrite()
}

// list 返回最近的 n 条，新的在前。
func (l *eventLog) list(n int) []LogEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]LogEntry, 0, n)
	for i := len(l.entries) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, l.entries[i])
	}
	return out
}
