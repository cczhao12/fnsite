package store

import (
	"os"
	"path/filepath"
	"testing"

	"fnsite/internal/model"
	"fnsite/internal/secret"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	sec, err := secret.New(filepath.Join(dir, "secrets"))
	if err != nil {
		t.Fatalf("secret.New: %v", err)
	}
	st, err := New(dir, sec)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	return st
}

func sampleState() *model.State {
	st := model.Default()
	st.Sites = append(st.Sites, model.Site{
		ID: "s1", Name: "vw", Enabled: true, Host: "vv.cczhao12.cc.cd", Port: 443,
		Upstreams: []model.Upstream{{URL: "http://127.0.0.1:8000", Weight: 1}},
	})
	return st
}

func TestLoadEmptyReturnsDefault(t *testing.T) {
	s := newStore(t)
	st, usedBackup, err := s.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if usedBackup {
		t.Fatal("空目录不应标记为使用了备份")
	}
	if st.SchemaVersion != model.SchemaVersion || len(st.Sites) != 0 {
		t.Fatalf("默认状态不正确: %#v", st)
	}
}

func TestSaveSnapshotAndRestore(t *testing.T) {
	s := newStore(t)
	st := sampleState()
	if err := s.Save(st, "创建站点 vw", "tester"); err != nil {
		t.Fatalf("first Save: %v", err)
	}
	if snaps, _ := s.Snapshots(); len(snaps) != 0 {
		t.Fatalf("首次保存不应产生快照，实际 %d 条", len(snaps))
	}

	st2 := sampleState()
	st2.Sites[0].Port = 8443
	if err := s.Save(st2, "改端口 8443", "tester"); err != nil {
		t.Fatalf("second Save: %v", err)
	}
	snaps, err := s.Snapshots()
	if err != nil {
		t.Fatalf("Snapshots: %v", err)
	}
	if len(snaps) != 1 {
		t.Fatalf("应有 1 条快照，实际 %d", len(snaps))
	}
	// 快照保存的是变更「前」的内容，note 是导致这次变更的操作 → 展示为「改端口 8443 之前的版本」
	if snaps[0].Note != "改端口 8443" || snaps[0].Actor != "tester" {
		t.Fatalf("快照元信息不对: %#v", snaps[0])
	}
	if snaps[0].Sites != 1 {
		t.Fatalf("快照应记录 1 个站点，实际 %d", snaps[0].Sites)
	}

	cur, _, err := s.Load()
	if err != nil || cur.Sites[0].Port != 8443 {
		t.Fatalf("当前状态应已更新: %v %#v", err, cur)
	}

	back, err := s.Restore(snaps[0].ID, "tester")
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if back.Sites[0].Port != 443 {
		t.Fatalf("回滚后端口应为 443，实际 %d", back.Sites[0].Port)
	}
	if n, _ := s.Snapshots(); len(n) != 2 {
		t.Fatalf("回滚本身也应产生快照，实际共 %d 条", len(n))
	}
}

func TestSaveRejectsInvalidState(t *testing.T) {
	s := newStore(t)
	st := sampleState()
	st.Sites = append(st.Sites, model.Site{
		ID: "s2", Name: "dup", Enabled: true, Host: "vv.cczhao12.cc.cd", Port: 443,
		Upstreams: []model.Upstream{{URL: "http://127.0.0.1:8001"}},
	})
	if err := s.Save(st, "", ""); err == nil {
		t.Fatal("host:port 冲突应被拒绝")
	}
	if _, err := os.Stat(filepath.Join(s.Dir(), "state.json")); !os.IsNotExist(err) {
		t.Fatal("校验失败不应落盘")
	}
}

func TestLoadFallsBackToSnapshotWhenCorrupted(t *testing.T) {
	s := newStore(t)
	st := sampleState()
	if err := s.Save(st, "初始", "t"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	st2 := sampleState()
	st2.Sites[0].Name = "vw2"
	if err := s.Save(st2, "改名", "t"); err != nil {
		t.Fatalf("Save2: %v", err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir(), "state.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatalf("write corrupt: %v", err)
	}
	got, usedBackup, err := s.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !usedBackup {
		t.Fatal("应标记为使用快照兜底")
	}
	if got.Sites[0].Name != "vw" {
		t.Fatalf("应回退到改名前的快照，实际 %q", got.Sites[0].Name)
	}
}

func TestSnapshotPrune(t *testing.T) {
	s := newStore(t)
	for i := 0; i < maxSnapshots+5; i++ {
		st := sampleState()
		st.Sites[0].Name = "vw"
		st.Settings.LogKeepDays = 10 + i
		if err := s.Save(st, "批量", "t"); err != nil {
			t.Fatalf("Save %d: %v", i, err)
		}
	}
	snaps, _ := s.Snapshots()
	if len(snaps) != maxSnapshots {
		t.Fatalf("快照应被裁剪到 %d，实际 %d", maxSnapshots, len(snaps))
	}
}
