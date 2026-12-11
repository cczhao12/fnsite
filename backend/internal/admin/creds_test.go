package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"fnsite/internal/model"
)

func doReq(srv *Server, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.mux.ServeHTTP(w, r)
	return w
}

// 没填测试域名时：应保存成功、标记"未测试"，而不是记一条假的失败。
func TestCredentialWithoutDomainIsUntestedNotFailed(t *testing.T) {
	srv, _, _ := newTestServer(t)

	w := doReq(srv, "POST", "/api/v1/credentials",
		`{"name":"cf","provider":"cloudflare","fields":{"api_token":"dummy"}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("创建应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	var created map[string]any
	json.Unmarshal(w.Body.Bytes(), &created)
	if created["tested"] != false {
		t.Fatalf("未给域名时 tested 应为 false，实际 %v", created["tested"])
	}
	if created["test"] != nil {
		t.Fatalf("未测试时不应有 test 结果，实际 %v", created["test"])
	}
	id, _ := created["id"].(string)

	// 编辑保存（同样不带域名）：不应把状态改成"失败"
	w2 := doReq(srv, "PUT", "/api/v1/credentials/"+id,
		`{"name":"cf2","provider":"cloudflare","fields":{"api_token":"dummy2"}}`)
	if w2.Code != http.StatusOK {
		t.Fatalf("更新应 200，实际 %d：%s", w2.Code, w2.Body.String())
	}
	var updated map[string]any
	json.Unmarshal(w2.Body.Bytes(), &updated)
	if updated["tested"] != false {
		t.Fatalf("未给域名时 tested 应为 false，实际 %v", updated["tested"])
	}
	if _, ok := updated["test_ok"]; ok {
		t.Fatal("未测试时不应返回 test_ok（前端会据此显示失败徽章）")
	}

	w3 := doReq(srv, "GET", "/api/v1/credentials", "")
	var list struct {
		Credentials []struct {
			LastTest any `json:"last_test"`
		} `json:"credentials"`
	}
	json.Unmarshal(w3.Body.Bytes(), &list)
	if len(list.Credentials) != 1 {
		t.Fatalf("应有 1 个凭据，实际 %d", len(list.Credentials))
	}
	if list.Credentials[0].LastTest != nil {
		t.Fatalf("未测试的凭据 last_test 应为 null，实际 %v", list.Credentials[0].LastTest)
	}
}

// 同端口不同 host 的两个站点：关掉一个应能重新打开（Caddy 按 Host 分流，同端口不冲突）。
// 现场：localhost 站点（18000）与 dav 站点（18000）互斥，关掉 localhost 后开不回来。
func TestSamePortDifferentHostCanReenable(t *testing.T) {
	srv, st, _ := newTestServer(t)
	state, _, _ := st.Load()
	state.Sites = append(state.Sites,
		model.Site{ID: "s1", Name: "dav", Host: "dav.example.com", Port: 18000, Enabled: true,
			Upstreams: []model.Upstream{{URL: "http://127.0.0.1:5006", Weight: 1}},
			TLS:       model.TLSBinding{Mode: "auto"}, ClientIPHeader: model.IPHeaderNone,
			WS: model.WSAuto, LB: model.LBDefault, BodyLimitMB: 10},
		model.Site{ID: "s2", Name: "local", Host: "localhost", Port: 18000, Enabled: true,
			Upstreams: []model.Upstream{{URL: "http://127.0.0.1:5006", Weight: 1}},
			TLS:       model.TLSBinding{Mode: "auto"}, ClientIPHeader: model.IPHeaderNone,
			WS: model.WSAuto, LB: model.LBDefault, BodyLimitMB: 10},
	)
	if err := st.Save(state, "init", "t"); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// 关掉 localhost 站点
	if w := doReq(srv, "POST", "/api/v1/sites/s2/toggle", `{"enabled":false}`); w.Code != 200 {
		t.Fatalf("停用应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	// 重新启用：同端口被 dav（不同 host）占用，不应再报冲突
	if w := doReq(srv, "POST", "/api/v1/sites/s2/toggle", `{"enabled":true}`); w.Code != 200 {
		t.Fatalf("重新启用应 200，实际 %d：%s", w.Code, w.Body.String())
	}
	got, _, _ := st.Load()
	for _, s := range got.Sites {
		if s.ID == "s2" && !s.Enabled {
			t.Fatal("localhost 站点未重新启用")
		}
	}
}
