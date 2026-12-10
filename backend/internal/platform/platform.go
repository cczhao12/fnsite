// Package platform 定义内核依赖的平台能力。内核只通过这个接口获取平台相关的东西，
// 不直接读取 fnOS 的环境变量、请求头或用户组。
package platform

import (
	"net"
	"net/http"
)

type User struct {
	ID    string
	Name  string
	Admin bool
	// Agent 为 true 表示这是经本机 token 认证的 agent 通道（不是 fnOS 登录用户）。
	// 部分高危接口（例如导出私钥）会对它直接拒绝。
	Agent bool
}

type Platform interface {
	DataDir() string
	// BasePath 例如 "/app/fnsite"，不带结尾斜杠。
	BasePath() string
	// Listen 的实现方负责限制谁能连接。
	Listen() (net.Listener, error)
	// Identify 拿不到可信身份时返回错误；内核用身份拒绝非管理员，并记日志。
	Identify(r *http.Request) (User, error)
	ReportStartupError(err error)
	// CheckDir 检查平台专有目录（例如应用数据目录），通用系统目录由内核检查。
	CheckDir(dir string) error
	// ReleaseDirs 撤销经应用授权（例如目录选择器）且 inUse 为 false 的目录，管理员另外授权的不动。
	ReleaseDirs(inUse func(dir string) bool) ([]string, error)
	// ShareDir 是用户和其他程序能访问的目录，用来提供证书文件；平台没有时返回空。
	ShareDir() string
}
