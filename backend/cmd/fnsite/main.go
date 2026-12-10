package main

import (
	"flag"
	"fmt"
	"os"
)

// 构建期注入（见 scripts/build.sh 的 -ldflags）。
var (
	version   = "dev"
	buildTime = "unknown"
	commit    = "unknown"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "version", "--version", "-v":
		fmt.Printf("fnSite %s\n  build   %s\n  commit  %s\n", version, buildTime, commit)
	case "admin":
		fs := flag.NewFlagSet("admin", flag.ExitOnError)
		dataDir := fs.String("data", "", "数据目录（默认取 TRIM_PKGVAR）")
		_ = fs.Parse(os.Args[2:])
		fmt.Fprintf(os.Stderr, "admin 控制面尚未实现（M1 进行中）。data=%q\n", *dataDir)
		os.Exit(1)
	case "core":
		fmt.Fprintln(os.Stderr, "core 数据面尚未实现（M2 计划）")
		os.Exit(1)
	case "doctor":
		doctor()
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `fnSite - fnOS 原生 HTTPS 网关

用法：
  fnsite admin  --data <目录>   控制面：管理 API（app.sock）、证书、状态
  fnsite core   --data <目录>   数据面：监听端口，按域名反代
  fnsite version                打印版本
  fnsite doctor                 打印运行环境自检信息
`)
}

// doctor 用于现场排障：把“我们依赖的平台事实”一次性打出来，
// 避免每次都要让用户敲一堆命令。
func doctor() {
	fmt.Printf("fnSite %s (commit %s, built %s)\n\n", version, buildTime, commit)
	for _, k := range []string{
		"TRIM_APPNAME", "TRIM_APPDEST", "TRIM_PKGVAR", "TRIM_PKGMETA",
		"TRIM_USERNAME", "TRIM_GROUPNAME", "TRIM_DATA_SHARE_PATHS", "TRIM_TEMP_LOGFILE",
	} {
		v := os.Getenv(k)
		if v == "" {
			v = "(未设置)"
		}
		fmt.Printf("%-22s %s\n", k+":", v)
	}
}
