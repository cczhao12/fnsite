package fnos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path"
	"strings"
	"time"
)

// fnOS 开放 API：应用服务端通过 unix socket 调用，鉴权用系统注入的 TRIM_API_TOKEN。
// 见 https://developer.fnnas.com/api/calling/ 和 /api/authorization/shared-access/。
const openAPISocket = "/var/run/trim_open_gateway_apiscope.socket"

var openAPIClient = &http.Client{
	Timeout: 10 * time.Second,
	Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", openAPISocket)
		},
	},
}

// callOpenAPI 把响应的 data 解到 out；token 每次从环境变量读，不保存。
func callOpenAPI(req string, data, out any) error {
	token := os.Getenv("TRIM_API_TOKEN")
	if token == "" {
		return errors.New("缺少 TRIM_API_TOKEN")
	}
	name := os.Getenv("TRIM_APPNAME")
	if name == "" {
		name = appName
	}
	body, err := json.Marshal(map[string]any{"req": req, "appName": name, "data": data})
	if err != nil {
		return err
	}
	r, err := http.NewRequest(http.MethodPost, "http://localhost/api/v1/trimapp", bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+token)
	resp, err := openAPIClient.Do(r)
	if err != nil {
		return fmt.Errorf("%s：%w", req, err)
	}
	defer resp.Body.Close()
	var res struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return fmt.Errorf("%s：HTTP %d，响应无法解析", req, resp.StatusCode)
	}
	if res.Code != 0 {
		return fmt.Errorf("%s：%s（code %d）", req, res.Msg, res.Code)
	}
	if out != nil && len(res.Data) > 0 {
		return json.Unmarshal(res.Data, out)
	}
	return nil
}

// CheckDir 不允许用 fnOS 的应用目录（@appdata、@appcenter、@appmeta）做站点目录。
func (f *FnOS) CheckDir(dir string) error {
	for _, p := range strings.Split(dir, "/") {
		if p == "@appdata" || p == "@appcenter" || p == "@appmeta" {
			return errors.New("不能使用应用数据目录")
		}
	}
	return nil
}

// ReleaseDirs 只撤销经目录选择器授给应用且不再使用的目录，管理员手动加的不动。
func (f *FnOS) ReleaseDirs(inUse func(dir string) bool) ([]string, error) {
	var list struct {
		Paths []string `json:"paths"`
	}
	if err := callOpenAPI("trim.file.getSharedAccessibleFolders", map[string]any{}, &list); err != nil {
		return nil, err
	}
	var done []string
	for _, p := range list.Paths {
		if inUse(path.Clean(p)) {
			continue
		}
		if err := callOpenAPI("trim.file.delSharedAccessibleFolder", map[string]any{"path": p}, nil); err != nil {
			return done, err
		}
		done = append(done, p)
	}
	return done, nil
}
