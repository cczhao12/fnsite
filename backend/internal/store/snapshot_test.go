package store

import (
	"os"
	"strings"
	"testing"

	"fnsite/internal/model"
)

// 语义相同的写入不应再产生快照（现场出现过同一秒 3 条）。
func TestSnapshotSemanticDedupe(t *testing.T) {
	st := newStore(t)
	s1, _, _ := st.Load()
	if err := st.Save(s1, "第一次", "t"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	n1, _ := st.Snapshots()
	if len(n1) != 0 {
		t.Fatalf("首次保存时没有旧状态，不应有快照，实际 %d", len(n1))
	}

	s2, _, _ := st.Load()
	s2.Sites = append(s2.Sites, model.Site{
		ID: "x", Name: "a", Host: "a.example.com", Port: 443, Enabled: true,
		Upstreams: []model.Upstream{{URL: "http://127.0.0.1:8000", Weight: 1}},
		TLS:       model.TLSBinding{Mode: "auto"}, ClientIPHeader: model.IPHeaderForwardedFor,
		WS: model.WSAuto, LB: model.LBDefault, BodyLimitMB: 10,
	})
	if err := st.Save(s2, "加站点", "t"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	n2, _ := st.Snapshots()
	if len(n2) != 1 {
		t.Fatalf("加站点应产生 1 条快照，实际 %d", len(n2))
	}

	// 只改了 UpdatedAt 的写入：不应新增快照
	s3, _, _ := st.Load()
	if err := st.Save(s3, "又一次", "t"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	n3, _ := st.Snapshots()
	if len(n3) != 1 {
		t.Fatalf("语义未变不应新增快照，实际 %d（去重失效）", len(n3))
	}
}

// 滚动上限：写满之后必须停在 10 份，且保留的是**最新**的 10 份。
func TestSnapshotRollingCap(t *testing.T) {
	st := newStore(t)
	for i := 0; i < 25; i++ {
		s := sampleState()
		s.Settings.LogKeepDays = 10 + i
		if err := st.Save(s, "批量", "t"); err != nil {
			t.Fatalf("Save %d: %v", i, err)
		}
	}
	snaps, err := st.Snapshots()
	if err != nil {
		t.Fatalf("Snapshots: %v", err)
	}
	if len(snaps) != 10 {
		t.Fatalf("应滚动保留 10 份，实际 %d", len(snaps))
	}
	// 最新一份快照的内容应是「倒数第二次写入」的状态（log_keep_days = 10+23）
	raw, err := os.ReadFile(st.snapshotPath(snaps[0].ID))
	if err != nil {
		t.Fatalf("读取最新快照失败：%v", err)
	}
	if !strings.Contains(string(raw), `"log_keep_days": 33`) {
		t.Fatalf("裁剪保留了旧快照（最新快照内容不对）")
	}
}

// SaveQuiet 用于 last_test 这类运行时字段：不产生快照。
func TestSaveQuietDoesNotSnapshot(t *testing.T) {
	st := newStore(t)
	s, _, _ := st.Load()
	if err := st.Save(s, "初始化", "t"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	s2, _, _ := st.Load()
	s2.Settings.AgentPort = 18999
	if err := st.Save(s2, "改设置", "t"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	before, _ := st.Snapshots()

	s3, _, _ := st.Load()
	if err := st.SaveQuiet(s3, "测试结果", "t"); err != nil {
		t.Fatalf("SaveQuiet: %v", err)
	}
	after, _ := st.Snapshots()
	if len(after) != len(before) {
		t.Fatalf("SaveQuiet 不应产生快照：%d → %d", len(before), len(after))
	}
	// 但状态必须真的写进去
	got, _, _ := st.Load()
	if got.Settings.AgentPort != 18999 {
		t.Fatal("SaveQuiet 没把状态写进磁盘")
	}
}

// last_test 变化不算配置变更：不应产生新快照（否则测试一次就挤掉一份历史）。
func TestLastTestDoesNotCreateSnapshot(t *testing.T) {
	st := newStore(t)
	s, _, _ := st.Load()
	s.Credentials = append(s.Credentials, model.Credential{ID: "c1", Name: "cf", Provider: "cloudflare"})
	if err := st.Save(s, "加凭据", "t"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	before, _ := st.Snapshots()

	s2, _, _ := st.Load()
	s2.Credentials[0].LastTest = &model.TestResult{OK: false, Message: "假的失败"}
	if err := st.Save(s2, "记录测试结果", "t"); err != nil {
		t.Fatalf("Save: %v", err)
	}
	after, _ := st.Snapshots()
	if len(after) != len(before) {
		t.Fatalf("last_test 变化不应产生快照：%d → %d", len(before), len(after))
	}
}
