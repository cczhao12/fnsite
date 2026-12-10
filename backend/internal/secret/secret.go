// Package secret 负责凭据与私钥材料的加密落盘。
//
// 威胁模型：攻击者拿到 @appdata/fnsite 整个目录（备份泄露、误打包、文件管理器导出），
// 但不掌握 master.key 之外的任何信息。因此：
//   - 明文只出现在内存；
//   - 每条密文用独立 nonce，AAD 绑定逻辑 ID（防止把 A 的密文搬到 B 名下）；
//   - master.key 与密文分目录存放（secrets/master.key vs secrets/cred/*.bin），
//     备份策略可以只备份密文；
//   - 磁盘写失败绝不留半成品（tmp + fsync + rename + 同步目录）。
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// keyLen 是 AES-256 的密钥长度。
const keyLen = 32

// magic 用于版本前导，方便以后换算法而不误读旧文件。
var magic = []byte("FNS1")

// idPattern 限定逻辑 ID 的字符集，杜绝路径穿越。
var idPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// Manager 持有主密钥与存储目录。
type Manager struct {
	dir  string
	aead cipher.AEAD
}

// New 打开（或初始化）一个密钥库。目录不存在时会创建，权限 0700。
func New(dir string) (*Manager, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("创建密钥目录失败：%w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("设置密钥目录权限失败：%w", err)
	}
	key, err := loadOrCreateKey(filepath.Join(dir, "master.key"))
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("初始化 AES 失败：%w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("初始化 GCM 失败：%w", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "cred"), 0o700); err != nil {
		return nil, fmt.Errorf("创建凭据目录失败：%w", err)
	}
	return &Manager{dir: dir, aead: aead}, nil
}

// Dir 返回密钥库根目录。
func (m *Manager) Dir() string { return m.dir }

func loadOrCreateKey(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err == nil {
		if len(b) != keyLen {
			return nil, fmt.Errorf("master.key 长度异常（%d 字节，应为 %d），请从备份恢复或删除后重新录入凭据", len(b), keyLen)
		}
		return b, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("读取 master.key 失败：%w", err)
	}
	key := make([]byte, keyLen)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("生成主密钥失败：%w", err)
	}
	if err := writeFile(path, key, 0o600); err != nil {
		return nil, fmt.Errorf("写入 master.key 失败：%w", err)
	}
	return key, nil
}

// Seal 加密任意明文，aad 用于上下文绑定。
func (m *Manager) Seal(plain []byte, aad string) ([]byte, error) {
	nonce := make([]byte, m.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("生成随机数失败：%w", err)
	}
	out := make([]byte, 0, len(magic)+len(nonce)+len(plain)+m.aead.Overhead())
	out = append(out, magic...)
	out = append(out, nonce...)
	return m.aead.Seal(out, nonce, plain, []byte(aad)), nil
}

// Unseal 解密 Seal 的输出。
func (m *Manager) Unseal(sealed []byte, aad string) ([]byte, error) {
	if len(sealed) < len(magic)+m.aead.NonceSize() {
		return nil, errors.New("密文长度异常")
	}
	if string(sealed[:len(magic)]) != string(magic) {
		return nil, errors.New("密文格式不识别（可能是更早版本的数据）")
	}
	rest := sealed[len(magic):]
	nonce, body := rest[:m.aead.NonceSize()], rest[m.aead.NonceSize():]
	plain, err := m.aead.Open(nil, nonce, body, []byte(aad))
	if err != nil {
		return nil, errors.New("解密失败：密钥不匹配或数据被改动")
	}
	return plain, nil
}

func (m *Manager) credPath(id string) (string, error) {
	if !idPattern.MatchString(id) {
		return "", fmt.Errorf("非法的凭据 ID：%q", id)
	}
	return filepath.Join(m.dir, "cred", id+".bin"), nil
}

// PutCredential 加密保存一份凭据字段。
func (m *Manager) PutCredential(id string, fields map[string]string) error {
	p, err := m.credPath(id)
	if err != nil {
		return err
	}
	plain, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("序列化凭据失败：%w", err)
	}
	sealed, err := m.Seal(plain, "cred:"+id)
	if err != nil {
		return err
	}
	return writeFile(p, sealed, 0o600)
}

// GetCredential 读取并解密一份凭据。
func (m *Manager) GetCredential(id string) (map[string]string, error) {
	p, err := m.credPath(id)
	if err != nil {
		return nil, err
	}
	sealed, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("读取凭据失败：%w", err)
	}
	plain, err := m.Unseal(sealed, "cred:"+id)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if err := json.Unmarshal(plain, &out); err != nil {
		return nil, fmt.Errorf("凭据内容损坏：%w", err)
	}
	return out, nil
}

// DeleteCredential 删除一份凭据；不存在不算错。
func (m *Manager) DeleteCredential(id string) error {
	p, err := m.credPath(id)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// PutBlob 保存一段受保护的二进制材料（如自签 CA 私钥）。
func (m *Manager) PutBlob(name string, data []byte) error {
	p, err := m.credPath(name)
	if err != nil {
		return err
	}
	sealed, err := m.Seal(data, "blob:"+name)
	if err != nil {
		return err
	}
	return writeFile(p, sealed, 0o600)
}

// GetBlob 读取一段受保护的二进制材料。
func (m *Manager) GetBlob(name string) ([]byte, bool, error) {
	p, err := m.credPath(name)
	if err != nil {
		return nil, false, err
	}
	sealed, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	plain, err := m.Unseal(sealed, "blob:"+name)
	if err != nil {
		return nil, false, err
	}
	return plain, true, nil
}

// Mask 把敏感值改成“前 6 位 + 省略号 + 后 4 位”，用于 API 回显与日志。
func Mask(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if len(v) <= 10 {
		return strings.Repeat("•", len(v))
	}
	return v[:6] + strings.Repeat("•", 6) + v[len(v)-4:]
}

// writeFile 原子写：临时文件 → chmod → fsync → rename → 同步目录。
func writeFile(path string, data []byte, perm os.FileMode) error {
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
	return syncDir(dir)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		// Linux 可以 fsync 目录（保证 rename 落盘）；Windows 打开目录句柄做 Sync 会返回
		// Access denied / invalid handle，属于平台能力差异，不是错误。
		if runtime.GOOS == "windows" || errors.Is(err, os.ErrInvalid) {
			return nil
		}
		return err
	}
	return nil
}
