package secret

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCredentialRoundTrip(t *testing.T) {
	dir := t.TempDir()
	m, err := New(dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	in := map[string]string{"token": "cfat_1234567890abcdef", "zone_id": "abc"}
	if err := m.PutCredential("cred1", in); err != nil {
		t.Fatalf("PutCredential: %v", err)
	}
	out, err := m.GetCredential("cred1")
	if err != nil {
		t.Fatalf("GetCredential: %v", err)
	}
	if out["token"] != in["token"] || out["zone_id"] != in["zone_id"] {
		t.Fatalf("roundtrip mismatch: %#v", out)
	}
}

func TestCiphertextOnDiskHidesPlaintext(t *testing.T) {
	dir := t.TempDir()
	m, _ := New(dir)
	if err := m.PutCredential("cred1", map[string]string{"token": "supersecrettoken"}); err != nil {
		t.Fatalf("PutCredential: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "cred", "cred1.bin"))
	if err != nil {
		t.Fatalf("read ciphertext: %v", err)
	}
	if strings.Contains(string(raw), "supersecrettoken") {
		t.Fatal("明文出现在落盘文件里")
	}
	if !strings.HasPrefix(string(raw), string(magic)) {
		t.Fatal("缺少版本前导")
	}
}

func TestKeyPersistsAcrossOpen(t *testing.T) {
	dir := t.TempDir()
	m1, _ := New(dir)
	if err := m1.PutCredential("cred1", map[string]string{"token": "t"}); err != nil {
		t.Fatalf("PutCredential: %v", err)
	}
	m2, err := New(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if _, err := m2.GetCredential("cred1"); err != nil {
		t.Fatalf("重新打开后应能解密: %v", err)
	}
}

func TestAADBindingRejectsSwappedCiphertext(t *testing.T) {
	dir := t.TempDir()
	m, _ := New(dir)
	if err := m.PutCredential("a", map[string]string{"token": "secret-a"}); err != nil {
		t.Fatalf("Put: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "cred", "a.bin"))
	// 把 a 的密文搬到 b 名下：AAD 不匹配必须失败
	if err := os.WriteFile(filepath.Join(dir, "cred", "b.bin"), raw, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := m.GetCredential("b"); err == nil {
		t.Fatal("密文被搬到别的 ID 下仍能解密，AAD 绑定失效")
	}
}

func TestTamperDetected(t *testing.T) {
	dir := t.TempDir()
	m, _ := New(dir)
	sealed, err := m.Seal([]byte("hello"), "x")
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	sealed[len(sealed)-1] ^= 0xFF
	if _, err := m.Unseal(sealed, "x"); err == nil {
		t.Fatal("篡改后未报错")
	}
}

func TestBadIDRejected(t *testing.T) {
	m, _ := New(t.TempDir())
	if err := m.PutCredential("../escape", map[string]string{}); err == nil {
		t.Fatal("路径穿越 ID 未被拒绝")
	}
}

func TestMask(t *testing.T) {
	cases := map[string]string{
		"cfat_1234567890abcdef": "cfat_1••••••cdef",
		"short":                 "•••••",
		"":                      "",
	}
	for in, want := range cases {
		if got := Mask(in); got != want {
			t.Errorf("Mask(%q)=%q want %q", in, got, want)
		}
	}
}
