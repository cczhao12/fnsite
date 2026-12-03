package server

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/caddyserver/certmagic"

	"sitestation/internal/caddycfg"
	"sitestation/internal/model"
)

// 证书共享：把勾选的证书写到平台提供的共享目录（fnOS 文件管理的“应用文件”），供其他程序读取。
// 只写不读：共享目录别人能改，我们自己用的始终是内部存储里的那份。

const (
	shareChain = "fullchain.pem"
	shareKey   = "privkey.pem"
)

var errNotIssued = errors.New("这张证书还没有签发")

type certFile struct {
	dir        string // 每个域名一个文件夹，名字同 Caddy 的存储（*. 换成 wildcard_.）
	chain, key []byte
}

// certFiles 返回证书链和私钥，导出和共享共用。
func (s *Server) certFiles(st *model.State, c *model.Certificate) ([]certFile, error) {
	if c.Source == model.SourceUpload {
		v, err := s.store.LoadSecret(c.SecretKey())
		if err != nil {
			return nil, err
		}
		return []certFile{{certmagic.StorageKeys.Safe(c.Names[0]), []byte(v["cert_pem"]), []byte(v["key_pem"])}}, nil
	}
	var files []certFile
	for _, is := range caddycfg.LoadIssued(st, s.store.LoadSecret, s.store.CaddyDir()) {
		if is.CertID != c.ID {
			continue
		}
		chain, err1 := os.ReadFile(filepath.Join(s.store.CaddyDir(), filepath.FromSlash(is.CertKey)))
		key, err2 := os.ReadFile(filepath.Join(s.store.CaddyDir(), filepath.FromSlash(is.KeyKey)))
		if err1 != nil || err2 != nil {
			continue
		}
		files = append(files, certFile{certmagic.StorageKeys.Safe(is.Name), chain, key})
	}
	if len(files) == 0 {
		return nil, errNotIssued
	}
	return files, nil
}

type shareResult struct {
	dirs []string
	err  string
}

type shareState struct {
	mu  sync.Mutex
	res map[string]shareResult
}

func (s *Server) shareOf(id string) shareResult {
	s.shares.mu.Lock()
	defer s.shares.mu.Unlock()
	return s.shares.res[id]
}

// syncShares 让共享目录和勾选的证书一致：内容变了才重写；不再共享的文件夹只删我们写的两个文件。
// 调用方持有 s.mu。
func (s *Server) syncShares(st *model.State) {
	root := s.p.ShareDir()
	res := map[string]shareResult{}
	defer func() {
		s.shares.mu.Lock()
		s.shares.res = res
		s.shares.mu.Unlock()
	}()
	if root == "" {
		return
	}
	want := map[string]certFile{}
	keep := map[string]bool{} // 勾选了共享的证书的所有文件夹：这次没读到证书也不删，免得续期途中文件被清掉
	for i := range st.Certificates {
		c := &st.Certificates[i]
		if !c.Share {
			continue
		}
		for _, n := range c.Names {
			keep[certmagic.StorageKeys.Safe(n)] = true
		}
		files, err := s.certFiles(st, c)
		if err != nil {
			if !errors.Is(err, errNotIssued) {
				res[c.ID] = shareResult{err: err.Error()}
			}
			continue
		}
		r := shareResult{}
		for _, f := range files {
			if _, taken := want[f.dir]; taken {
				// 两张证书有同一个域名时，先到先得
				r.err = fmt.Sprintf("%s 已由另一张证书提供", strings.Replace(f.dir, "wildcard_.", "*.", 1))
				continue
			}
			if err := writeShare(root, f); err != nil {
				r.err = err.Error()
				s.logs.add(lvError, catCert, fmt.Sprintf("写入应用文件 %s 失败：%s", f.dir, err))
				continue
			}
			want[f.dir] = f
			r.dirs = append(r.dirs, f.dir)
		}
		// 和证书的域名顺序一致（泛域名在前时文件夹也在前）
		order := map[string]int{}
		for i, n := range c.Names {
			order[certmagic.StorageKeys.Safe(n)] = i
		}
		sort.SliceStable(r.dirs, func(i, j int) bool { return order[r.dirs[i]] < order[r.dirs[j]] })
		res[c.ID] = r
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if !e.IsDir() || keep[e.Name()] {
			continue
		}
		removeShare(filepath.Join(root, e.Name()))
	}
}

func writeShare(root string, f certFile) error {
	dir := filepath.Join(root, f.dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := writeIfChanged(filepath.Join(dir, shareChain), f.chain, 0o644); err != nil {
		return err
	}
	return writeIfChanged(filepath.Join(dir, shareKey), f.key, 0o600)
}

func writeIfChanged(path string, data []byte, mode os.FileMode) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// removeShare 只删我们写的文件；用户自己放进去的东西不动，文件夹空了才删。
func removeShare(dir string) {
	for _, n := range []string{shareChain, shareKey, shareChain + ".tmp", shareKey + ".tmp"} {
		os.Remove(filepath.Join(dir, n))
	}
	os.Remove(dir)
}

func shareLogName(c *model.Certificate) string { return strings.Join(c.Names, ", ") }
