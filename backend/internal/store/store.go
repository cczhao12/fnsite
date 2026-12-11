// Package store 负责 state.json 的读写与多版本快照。
//
// 与上游的关键差异：上游只保留一份 .bak 供读失败兜底，无法“回滚到某个历史点”；
// 本实现每次写入前把当前文件存成带时间与说明的快照（保留 20 份），
// UI 可以列出并一键回滚——这是委托书 4.2「配置修改前自动快照、一键回滚」的实现。
package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"fnsite/internal/model"
	"fnsite/internal/secret"
)

// maxSnapshots 是保留的快照数量（与 M0 §5.3「滚动保留 10 份」对齐）。
// 每次写入前存一份，超出后按时间从旧到新裁剪；20 只是早期实现的值，已改回 10。
const maxSnapshots = 10

// Snapshot 是一条历史记录（快照文件的元信息）。
type Snapshot struct {
	ID    string    `json:"id"`
	At    time.Time `json:"at"`
	Note  string    `json:"note"`
	Actor string    `json:"actor"`
	Bytes int       `json:"bytes"`
	Sites int       `json:"sites"`
	Certs int       `json:"certs"`
}

// Store 串行读写数据目录。
type Store struct {
	dir     string
	secrets *secret.Manager
	mu      sync.Mutex

	// rawShadow 是最近一次 Load 读到的 state.json 原始字节。
	// 保存时用它做「丢弃检测」：模型不认识或已移除的条目（手工注入的内部主机名站点等）
	// 会被这次保存抹掉——现场出过「localhost 站点被 UI 保存静默抹掉」的事故，
	// 现在至少留下告警，而不是无声无息。
	rawShadow []byte
	// OnDiscard 在保存将抹掉 rawShadow 里存在、新状态里没有的条目时被调用。
	OnDiscard func(removed []string)
}

// New 准备数据目录结构。dir 一般是 @appdata/fnsite。
func New(dir string, sec *secret.Manager) (*Store, error) {
	for _, sub := range []string{"", "certs", "logs", "caddy", "snapshots"} {
		p := filepath.Join(dir, sub)
		if err := os.MkdirAll(p, 0o700); err != nil {
			return nil, fmt.Errorf("创建目录 %s 失败：%w", p, err)
		}
	}
	return &Store{dir: dir, secrets: sec}, nil
}

// Dir 返回数据根目录。
func (s *Store) Dir() string { return s.dir }

// Secrets 返回密钥库。
func (s *Store) Secrets() *secret.Manager { return s.secrets }

// CertsDir 存放各证书的 fullchain/privkey。
func (s *Store) CertsDir() string { return filepath.Join(s.dir, "certs") }

// LogsDir 存放访问日志与事件日志。
func (s *Store) LogsDir() string { return filepath.Join(s.dir, "logs") }

// CaddyDir 作为内嵌 Caddy 的 HOME/XDG 目录（降权后 HOME 可能不可写）。
func (s *Store) CaddyDir() string { return filepath.Join(s.dir, "caddy") }

// snapshotsDir 存放历史快照。
func (s *Store) snapshotsDir() string { return filepath.Join(s.dir, "snapshots") }

func (s *Store) statePath() string { return filepath.Join(s.dir, "state.json") }

// Load 读取状态。正式文件损坏时退回最近一次快照，并告知调用方。
func (s *Store) Load() (*model.State, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *Store) loadLocked() (*model.State, bool, error) {
	raw, err := os.ReadFile(s.statePath())
	if err == nil {
		st, derr := decodeState(raw)
		if derr == nil {
			st.Normalize()
			return st, false, nil
		}
		// 解析失败不堵死回退路径：继续往下走快照兜底
		err = derr
	}
	if errors.Is(err, os.ErrNotExist) {
		return model.Default(), false, nil
	}
	snaps, _ := s.listSnapshotsLocked()
	if len(snaps) > 0 {
		bst, berr := readState(s.snapshotPath(snaps[0].ID))
		if berr == nil {
			bst.Normalize()
			return bst, true, nil
		}
	}
	return nil, false, fmt.Errorf("state.json 读取失败且没有可用快照：%w", err)
}

// Save 校验后写入。
//
// 快照语义：快照保存的是「变更前」的文件内容，note 记录导致这次变更的操作用途是什么。
// UI 因此把它展示成「<note> 之前的版本」，点击即可回到那一刻。
func (s *Store) Save(st *model.State, note, actor string) error {
	st.Normalize()
	if err := st.Validate(); err != nil {
		return err
	}
	st.UpdatedAt = time.Now().UTC()
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化状态失败：%w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var removed []string
	if old, err := os.ReadFile(s.statePath()); err == nil {
		// 只有「语义上真的改了」才留快照：last_test、updated_at 这类差异不算。
		// 现场出现过一次 PUT 凭据留下 3 条内容相同的快照。
		if !sameSemanticState(old, b) {
			if err := s.writeSnapshotLocked(old, note, actor); err != nil {
				return err
			}
		}
		// 丢弃检测：磁盘上有、新状态里没有、且应用从未认识过（不在最近一次 Load 的
		// 快照里）的条目——典型是「运行期间被手工注入 state.json 的条目」，保存时会
		// 被抹掉。正常删除的条目在 rawShadow 里，不算丢弃。
		removed = discardedEntries(old, s.rawShadow, st)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("读取旧状态失败：%w", err)
	}
	if len(removed) > 0 && s.OnDiscard != nil {
		s.OnDiscard(removed)
	}
	if err := writeAtomic(s.statePath(), b, 0o600); err != nil {
		return err
	}
	// 记录「我们写出的状态」作为下次比较的基准
	s.rawShadow = b
	return nil
}

// discardedEntries 对比「磁盘上的旧 JSON」与「即将写入的新状态」，
// 返回旧文件里有、新状态里没有的站点 host / 证书名。
// 只用于告警：模型不认识或手工注入的条目会在保存时被抹掉，这里把被抹掉的列出来。
func discardedEntries(disk, shadow []byte, st *model.State) []string {
	if len(disk) == 0 {
		return nil
	}
	var old, known struct {
		Sites []struct {
			Host string `json:"host"`
		} `json:"sites"`
		Certificates []struct {
			Name  string   `json:"name"`
			Names []string `json:"names"`
		} `json:"certificates"`
	}
	if err := json.Unmarshal(disk, &old); err != nil {
		return nil
	}
	if len(shadow) > 0 {
		// shadow 解析失败就当没有已知集合：宁可误报也不漏报
		_ = json.Unmarshal(shadow, &known)
	}
	knownHosts := map[string]bool{}
	for _, s := range known.Sites {
		knownHosts[strings.ToLower(s.Host)] = true
	}
	knownCerts := map[string]bool{}
	for _, c := range known.Certificates {
		for _, n := range c.Names {
			knownCerts[strings.ToLower(n)] = true
		}
	}

	var removed []string
	kept := map[string]bool{}
	for _, s := range st.Sites {
		kept[strings.ToLower(s.Host)] = true
	}
	for _, s := range old.Sites {
		h := strings.ToLower(s.Host)
		if kept[h] || knownHosts[h] {
			continue
		}
		removed = append(removed, "站点 "+s.Host)
	}
	keptCert := map[string]bool{}
	for _, c := range st.Certificates {
		for _, n := range c.Names {
			keptCert[strings.ToLower(n)] = true
		}
	}
	for _, c := range old.Certificates {
		for _, n := range c.Names {
			lc := strings.ToLower(n)
			if keptCert[lc] || knownCerts[lc] {
				continue
			}
			removed = append(removed, "证书 "+c.Name+" 的名称 "+n)
		}
	}
	return removed
}

// Snapshots 返回历史快照（最新在前）。
func (s *Store) Snapshots() ([]Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listSnapshotsLocked()
}

// Restore 把指定快照写回 state.json；回滚本身也产生一条新快照，可再回滚。
func (s *Store) Restore(id, actor string) (*model.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.snapshotPath(id))
	if err != nil {
		return nil, fmt.Errorf("快照 %s 不存在或不可读：%w", id, err)
	}
	st, err := decodeState(raw)
	if err != nil {
		return nil, fmt.Errorf("快照 %s 内容损坏：%w", id, err)
	}
	if cur, err := os.ReadFile(s.statePath()); err == nil {
		if err := s.writeSnapshotLocked(cur, "回滚前自动快照", actor); err != nil {
			return nil, err
		}
	}
	if err := writeAtomic(s.statePath(), raw, 0o600); err != nil {
		return nil, err
	}
	st.Normalize()
	return st, nil
}

func (s *Store) writeSnapshotLocked(content []byte, note, actor string) error {
	st, err := decodeState(content)
	if err != nil {
		// 旧文件本身坏了也要留档，标记为“无法解析”，避免丢失现场
		note = strings.TrimSpace(note + "（旧文件解析失败）")
	}
	now := time.Now().UTC()
	sum := sha256.Sum256(content)
	id := now.Format("20060102T150405.000Z") + "-" + hex.EncodeToString(sum[:3])
	snap := Snapshot{ID: id, At: now, Note: note, Actor: actor, Bytes: len(content)}
	if st != nil {
		snap.Sites, snap.Certs = len(st.Sites), len(st.Certificates)
	}
	if err := writeAtomic(s.snapshotPath(id), content, 0o600); err != nil {
		return fmt.Errorf("写快照失败：%w", err)
	}
	if err := writeAtomic(s.snapPath(id), mustJSON(snap), 0o600); err != nil {
		return err
	}
	return s.pruneLocked()
}

func (s *Store) snapshotPath(id string) string { return filepath.Join(s.snapshotsDir(), id+".json") }
func (s *Store) snapPath(id string) string     { return filepath.Join(s.snapshotsDir(), id+".meta") }

func (s *Store) listSnapshotsLocked() ([]Snapshot, error) {
	entries, err := os.ReadDir(s.snapshotsDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []Snapshot
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".meta") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.snapshotsDir(), e.Name()))
		if err != nil {
			continue
		}
		var snap Snapshot
		if err := json.Unmarshal(b, &snap); err != nil {
			continue
		}
		out = append(out, snap)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, nil
}

func sameSemanticState(a, b []byte) bool {
	var sa, sb model.State
	if json.Unmarshal(a, &sa) != nil || json.Unmarshal(b, &sb) != nil {
		return false
	}
	sa.UpdatedAt, sb.UpdatedAt = time.Time{}, time.Time{}
	// last_test 只是运行时观测结果（含时间戳），不代表配置变化；
	// 不排除它的话，每次"测试凭据"都会挤掉一份真正有用的历史快照。
	for i := range sa.Credentials {
		sa.Credentials[i].LastTest = nil
	}
	for i := range sb.Credentials {
		sb.Credentials[i].LastTest = nil
	}
	ja, err1 := json.Marshal(sa)
	jb, err2 := json.Marshal(sb)
	if err1 != nil || err2 != nil {
		return false
	}
	return bytes.Equal(ja, jb)
}

// SaveQuiet 写状态但不留快照，用于 last_test / 进度这类不影响生成配置的运行时字段。
func (s *Store) SaveQuiet(st *model.State, note, actor string) error {
	st.Normalize()
	if err := st.Validate(); err != nil {
		return err
	}
	st.UpdatedAt = time.Now().UTC()
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化状态失败：%w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeAtomic(s.statePath(), b, 0o600)
}

func (s *Store) pruneLocked() error {
	snaps, err := s.listSnapshotsLocked()
	if err != nil || len(snaps) <= maxSnapshots {
		return err
	}
	for _, old := range snaps[maxSnapshots:] {
		os.Remove(s.snapshotPath(old.ID))
		os.Remove(s.snapPath(old.ID))
	}
	return nil
}

func readState(path string) (*model.State, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return decodeState(b)
}

func decodeState(b []byte) (*model.State, error) {
	st := &model.State{}
	if err := json.Unmarshal(b, st); err != nil {
		return nil, err
	}
	if st.SchemaVersion > model.SchemaVersion {
		return nil, fmt.Errorf("state.json 的版本 %d 高于本程序支持的 %d，请升级应用", st.SchemaVersion, model.SchemaVersion)
	}
	return st, nil
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// writeAtomic 写临时文件 → fsync → rename → 同步目录。
func writeAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(name)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	ok = true
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		// Windows 不支持对目录句柄 fsync；Linux 下才是真正的落盘保证。
		if runtime.GOOS == "windows" || errors.Is(err, os.ErrInvalid) {
			return nil
		}
		return err
	}
	return nil
}

// RollbackLast 把最新快照写回 state.json（用于“配置生效失败自动回滚”）。
// 与 Restore 的差别：不额外生成快照（回滚本身是一次错误恢复，不需要历史记录噪声）。
func (s *Store) RollbackLast(actor string) (*model.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snaps, err := s.listSnapshotsLocked()
	if err != nil {
		return nil, err
	}
	if len(snaps) == 0 {
		return nil, errors.New("没有可用快照")
	}
	raw, err := os.ReadFile(s.snapshotPath(snaps[0].ID))
	if err != nil {
		return nil, fmt.Errorf("读取快照失败：%w", err)
	}
	st, err := decodeState(raw)
	if err != nil {
		return nil, fmt.Errorf("快照内容损坏：%w", err)
	}
	if err := writeAtomic(s.statePath(), raw, 0o600); err != nil {
		return nil, err
	}
	st.Normalize()
	return st, nil
}

// CertDir 返回某张证书的落盘目录。
func (s *Store) CertDir(certID string) string { return filepath.Join(s.CertsDir(), certID) }

// CertFiles 返回证书文件的绝对路径与是否就绪。
func (s *Store) CertFiles(certID string) (certFile, keyFile string, ok bool) {
	dir := s.CertDir(certID)
	certFile = filepath.Join(dir, "fullchain.pem")
	keyFile = filepath.Join(dir, "privkey.pem")
	if _, err := os.Stat(certFile); err != nil {
		return certFile, keyFile, false
	}
	if _, err := os.Stat(keyFile); err != nil {
		return certFile, keyFile, false
	}
	return certFile, keyFile, true
}
