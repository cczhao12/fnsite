// Package store 负责 state.json 和 secrets/ 的读写。
//
// 写入要求（设计文档 7.1）：先写临时文件并 fsync，再 rename 替换，最后 fsync 目录；
// 替换前把上一份保存为 .bak；读取失败时改用 .bak；所有写操作串行。
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"sitestation/internal/model"
)

type Store struct {
	dir string
	mu  sync.Mutex
}

// New 创建 Store，并确保 secrets/ 目录存在且权限为 0700。
func New(dir string) (*Store, error) {
	sec := filepath.Join(dir, "secrets")
	if err := os.MkdirAll(sec, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(sec, 0o700); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

func (s *Store) CaddyDir() string { return filepath.Join(s.dir, "caddy") }

func (s *Store) statePath() string { return filepath.Join(s.dir, "state.json") }

func (s *Store) secretPath(id string) (string, error) {
	if id == "" || filepath.Base(id) != id || id == "." || id == ".." {
		return "", fmt.Errorf("非法的凭据 ID：%q", id)
	}
	return filepath.Join(s.dir, "secrets", id+".json"), nil
}

// LoadState：文件不存在时返回默认配置；正式文件读不出来时改用 .bak，usedBackup 为 true。
func (s *Store) LoadState() (st *model.State, usedBackup bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err = readState(s.statePath())
	if err == nil {
		return st, false, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		if _, berr := os.Stat(s.statePath() + ".bak"); errors.Is(berr, os.ErrNotExist) {
			return model.Default(), false, nil
		}
	}
	bst, berr := readState(s.statePath() + ".bak")
	if berr != nil {
		return nil, false, fmt.Errorf("state.json 和 state.json.bak 都读不出来：%v；%v", err, berr)
	}
	return bst, true, nil
}

func readState(path string) (*model.State, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	st := &model.State{}
	if err := json.Unmarshal(b, st); err != nil {
		return nil, fmt.Errorf("%s 格式错误：%w", filepath.Base(path), err)
	}
	if st.SchemaVersion < 1 || st.SchemaVersion > model.SchemaVersion {
		return nil, fmt.Errorf("%s 的 schema_version=%d 不受支持", filepath.Base(path), st.SchemaVersion)
	}
	return st, nil
}

func (s *Store) SaveState(st *model.State) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeAtomic(s.statePath(), b, 0o600)
}

func (s *Store) LoadSecret(id string) (map[string]string, error) {
	p, err := s.secretPath(id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(p)
	if err != nil {
		if bb, berr := os.ReadFile(p + ".bak"); berr == nil {
			b, err = bb, nil
		} else {
			return nil, err
		}
	}
	v := map[string]string{}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("凭据 %s 格式错误：%w", id, err)
	}
	return v, nil
}

// SaveSecret 原子写入一份凭据，文件权限 0600。
func (s *Store) SaveSecret(id string, v map[string]string) error {
	p, err := s.secretPath(id)
	if err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeAtomic(p, b, 0o600)
}

// writeAtomic：写临时文件 → fsync → 把现有文件复制为 .bak → rename → fsync 目录。
func writeAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if old, err := os.ReadFile(path); err == nil {
		if err := writeReplace(path+".bak", old, perm); err != nil {
			return fmt.Errorf("保存 .bak 失败：%w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := writeReplace(path, data, perm); err != nil {
		return err
	}
	return syncDir(dir)
}

func writeReplace(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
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
	return syncDir(filepath.Dir(path))
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil && !errors.Is(err, os.ErrInvalid) {
		return err
	}
	return nil
}

// DeleteSecret 删除一份机密（连同 .bak）。不存在不算错。
func (s *Store) DeleteSecret(id string) error {
	p, err := s.secretPath(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range []string{p, p + ".bak"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return syncDir(filepath.Dir(p))
}

func (s *Store) Path(name string) string { return filepath.Join(s.dir, name) }
