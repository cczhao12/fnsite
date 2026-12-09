// Package fnos 是 fnOS 平台的适配层：通过统一网关接入，socket 只接受网关（root）连接。
package fnos

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"sitestation/internal/platform"
)

const (
	socketName = "app.sock"
	// gatewayUID 是统一网关（trim_http_cgi）连接 socket 时的 uid，实测为 root。
	gatewayUID = 0
)

type FnOS struct {
	appName  string
	appDest  string
	dataDir  string
	logFile  string
	shareDir string
}

func New() (*FnOS, error) {
	f := &FnOS{
		// manifest 的 appname；网关前缀按 /app/{appname} 注册（app/ui/config 的 gatewayPrefix）
		appName: os.Getenv("TRIM_APPNAME"),
		appDest: os.Getenv("TRIM_APPDEST"),
		dataDir: os.Getenv("TRIM_PKGVAR"),
		logFile: os.Getenv("TRIM_TEMP_LOGFILE"),
		// config/resource 的 data-share 声明的共享目录（文件管理 › 应用文件 › sitestation › certs）
		// 声明了多个共享目录时以冒号分隔，我们只声明了一个
		shareDir: strings.Split(os.Getenv("TRIM_DATA_SHARE_PATHS"), ":")[0],
	}
	if f.appName == "" || f.appDest == "" || f.dataDir == "" {
		return nil, errors.New("缺少 TRIM_APPNAME、TRIM_APPDEST 或 TRIM_PKGVAR，需要由 fnOS 应用中心启动")
	}
	return f, nil
}

func (f *FnOS) DataDir() string  { return f.dataDir }
func (f *FnOS) ShareDir() string { return f.shareDir }
func (f *FnOS) BasePath() string { return "/app/" + f.appName }

// Listen：网关链路是 nginx(www-data) → trim_http_cgi(root) → app.sock，实测对端 uid 0。
// socket 权限放开让网关能连，访问控制靠只接受 root 对端；root 本可直接读应用数据，放行不降低安全性。
func (f *FnOS) Listen() (net.Listener, error) {
	path := filepath.Join(f.appDest, socketName)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("清理旧 socket 失败：%w", err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("监听 %s 失败：%w", path, err)
	}
	if err := os.Chmod(path, 0o666); err != nil {
		ln.Close()
		return nil, fmt.Errorf("设置 socket 权限失败：%w", err)
	}
	return &peerFilter{Listener: ln, allowUID: gatewayUID}, nil
}

// Identify：X-Trim-*（含是否管理员的 X-Trim-Isadmin）由网关注入并覆盖客户端带的同名头；缺头说明没经过网关，拒绝。
func (f *FnOS) Identify(r *http.Request) (platform.User, error) {
	// Isadmin 取不到或出现互相冲突的值时按非管理员处理，不因为多了一个值就放行
	u := platform.User{
		ID:    trimHeader(r.Header, "X-Trim-Userid"),
		Name:  trimHeader(r.Header, "X-Trim-Username"),
		Admin: trimHeader(r.Header, "X-Trim-Isadmin") == "true",
	}
	if u.ID == "" || u.Name == "" {
		return platform.User{}, errors.New("请求缺少统一网关注入的用户信息")
	}
	return u, nil
}

// trimHeader 取同名头的值；出现多个不同的值时返回空。
// 网关是"覆盖"客户端带的同名头，万一某些版本改成"追加"，客户端自己的 true 就会和网关的 false 并存，
// 而 Header.Get 只取第一个——这里把冲突当成没有值，避免普通用户靠多带一个头变成管理员。
func trimHeader(h http.Header, name string) string {
	var v string
	for _, line := range h.Values(name) {
		for _, part := range strings.Split(line, ",") {
			if part = strings.TrimSpace(part); part == "" {
				continue
			}
			if v != "" && part != v {
				return ""
			}
			v = part
		}
	}
	return v
}

// ReportStartupError 写入 TRIM_TEMP_LOGFILE，fnOS 会把内容展示给用户。
func (f *FnOS) ReportStartupError(err error) {
	if f.logFile == "" {
		return
	}
	fh, e := os.OpenFile(f.logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if e != nil {
		return
	}
	defer fh.Close()
	fmt.Fprintln(fh, err.Error())
}
