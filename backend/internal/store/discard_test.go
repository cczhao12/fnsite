package store

import (
	"encoding/json"
	"testing"

	"fnsite/internal/model"
)

func stateJSON(t *testing.T, st *model.State) []byte {
	t.Helper()
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

// 运行期间被手工注入的条目（shadow 里没有、磁盘上有、新状态里没有）→ 必须报告。
func TestDiscardedEntriesInjectedAfterLoad(t *testing.T) {
	known := model.Default()
	known.Sites = append(known.Sites, model.Site{
		ID: "s1", Name: "dav", Host: "dav.example.com", Port: 18000, Enabled: true,
		Upstreams: []model.Upstream{{URL: "http://127.0.0.1:5006", Weight: 1}},
		TLS:       model.TLSBinding{Mode: "auto"}, ClientIPHeader: model.IPHeaderNone,
		WS: model.WSAuto, LB: model.LBDefault, BodyLimitMB: 10,
	})
	shadow := stateJSON(t, known)

	// 磁盘上多了一条手工注入的 localhost 站点（应用没重启，shadow 里没有）
	disk := stateJSON(t, known)
	diskRaw := model.Default()
	diskRaw.Sites = append(diskRaw.Sites,
		model.Site{ID: "s9", Name: "local", Host: "localhost", Port: 18000, Enabled: true,
			Upstreams: []model.Upstream{{URL: "http://127.0.0.1:5006", Weight: 1}},
			TLS:       model.TLSBinding{Mode: "auto"}, ClientIPHeader: model.IPHeaderNone,
			WS: model.WSAuto, LB: model.LBDefault, BodyLimitMB: 10})
	b, _ := json.Marshal(diskRaw)
	disk = b

	// 新状态 = 应用内存态（没有 localhost）→ 丢弃检测应报出 localhost
	got := discardedEntries(disk, shadow, known)
	if len(got) != 1 || got[0] != "站点 localhost" {
		t.Fatalf("应报告被抹掉的 localhost 站点，实际 %v", got)
	}
}

// 正常删除：shadow 里有的站点被删 → 不算丢弃，不报告。
func TestDiscardedEntriesKnownDelete(t *testing.T) {
	known := model.Default()
	known.Sites = append(known.Sites, model.Site{
		ID: "s1", Name: "a", Host: "a.example.com", Port: 18443, Enabled: true,
		Upstreams: []model.Upstream{{URL: "http://127.0.0.1:8000", Weight: 1}},
		TLS:       model.TLSBinding{Mode: "auto"}, ClientIPHeader: model.IPHeaderNone,
		WS: model.WSAuto, LB: model.LBDefault, BodyLimitMB: 10,
	})
	shadow := stateJSON(t, known)
	disk := stateJSON(t, known)

	// 新状态删掉了 a.example.com（正常删除）
	next := model.Default()
	got := discardedEntries(disk, shadow, next)
	for _, g := range got {
		if g == "站点 a.example.com" {
			t.Fatalf("已知站点的正常删除不应报告为丢弃：%v", got)
		}
	}
}

// 新状态包含磁盘全部条目 → 无丢弃。
func TestDiscardedEntriesNoop(t *testing.T) {
	known := model.Default()
	known.Sites = append(known.Sites, model.Site{
		ID: "s1", Name: "a", Host: "a.example.com", Port: 18443, Enabled: true,
		Upstreams: []model.Upstream{{URL: "http://127.0.0.1:8000", Weight: 1}},
		TLS:       model.TLSBinding{Mode: "auto"}, ClientIPHeader: model.IPHeaderNone,
		WS: model.WSAuto, LB: model.LBDefault, BodyLimitMB: 10,
	})
	shadow := stateJSON(t, known)
	disk := stateJSON(t, known)
	if got := discardedEntries(disk, shadow, known); len(got) != 0 {
		t.Fatalf("无变化不应报告丢弃：%v", got)
	}
}
