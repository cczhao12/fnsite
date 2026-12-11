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

// 删除保护：内部主机名站点（localhost）不允许删除（409），停用可以。
func TestDeleteProtectedInternalHost(t *testing.T) {
	srv, st, _ := newTestServer(t)
	state, _, _ := st.Load()
	state.Sites = append(state.Sites, model.Site{
		ID: "s1", Name: "local", Host: "localhost", Port: 18000, Enabled: true,
		Upstreams: []model.Upstream{{URL: "http://127.0.0.1:5006", Weight: 1}},
		TLS:       model.TLSBinding{Mode: "auto"}, ClientIPHeader: model.IPHeaderNone,
		WS: model.WSAuto, LB: model.LBDefault, BodyLimitMB: 10,
	})
	if err := srv.cfg.Store.Save(state, "init", "t"); err != nil {
		t.Fatalf("Save: %v", err)
	}

	w := doReq(srv, "DELETE", "/api/v1/sites/s1", "")
	if w.Code != http.StatusConflict {
		t.Fatalf("删除 localhost 站点应 409，实际 %d：%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "不允许删除") {
		t.Fatalf("错误信息应说明不允许删除：%s", w.Body.String())
	}

	// 停用仍然可用
	w2 := doReq(srv, "POST", "/api/v1/sites/s1/toggle", `{"enabled":false}`)
	if w2.Code != http.StatusOK {
		t.Fatalf("停用应 200，实际 %d：%s", w2.Code, w2.Body.String())
	}
	got, _, _ := srv.cfg.Store.Load()
	if got.Sites[0].Enabled {
		t.Fatal("停用未生效")
	}
}
