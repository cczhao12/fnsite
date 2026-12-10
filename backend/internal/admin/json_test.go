package admin

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadJSONRejectsUnknownField(t *testing.T) {
	// 现场写法：{"provider":"cloudflare","api_token":"..."} —— api_token 不在结构体里
	body := `{"name":"cf","provider":"cloudflare","api_token":"cfat_x"}`
	req := httptest.NewRequest("POST", "/api/v1/credentials", strings.NewReader(body))
	var v credBody
	err := readJSON(req, &v)
	if err == nil {
		t.Fatal("顶层未知字段应被拒绝，而不是静默忽略")
	}
	if !strings.Contains(err.Error(), "fields") {
		t.Fatalf("错误应提示字段要放进 fields，实际：%v", err)
	}
}

func TestReadJSONAcceptsNestedFields(t *testing.T) {
	body := `{"name":"cf","provider":"cloudflare","fields":{"api_token":"cfat_x"},"domain":"example.com"}`
	req := httptest.NewRequest("POST", "/api/v1/credentials", strings.NewReader(body))
	var v credBody
	if err := readJSON(req, &v); err != nil {
		t.Fatalf("正确写法不应报错：%v", err)
	}
	if v.Fields["api_token"] != "cfat_x" {
		t.Fatalf("字段没解出来：%#v", v)
	}
}
