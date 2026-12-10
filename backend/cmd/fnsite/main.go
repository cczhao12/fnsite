// 命令入口：fnsite run|admin|core|version|doctor
//
// 进程模型（对应委托书 4.1「管理面与转发面分离」）：
//
//	run   监督进程：分别拉起 core 与 admin，崩了自动重启（有退避）
//	admin 控制面：app.sock 上的管理 API、ACME、状态与密钥
//	core  数据面：监听用户端口，进程内跑 Caddy，只读证书文件
//
// 三者同一个二进制、同一个非 root uid；core 与 admin 只经 core.sock（0600）通信。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"fnsite/internal/acme"
	"fnsite/internal/admin"
	"fnsite/internal/core"
	"fnsite/internal/platform"
	"fnsite/internal/platform/dev"
	"fnsite/internal/platform/fnos"
	"fnsite/internal/secret"
	"fnsite/internal/store"
	"fnsite/internal/webui"
)

// 构建期注入（见 scripts/build.sh 的 -ldflags）。
var (
	version   = "dev"
	buildTime = "unknown"
	commit    = "unknown"
	channel   = ""
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch os.Args[1] {
	case "version", "--version", "-v":
		fmt.Printf("fnSite %s\n  build   %s\n  commit  %s\n  channel %s\n", version, buildTime, commit, channel)
	case "doctor":
		doctor()
	case "run":
		err = run(ctx)
	case "admin":
		err = runAdmin(ctx, os.Args[2:])
	case "core":
		err = runCore(ctx, os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误："+err.Error())
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `fnSite - fnOS 原生 HTTPS 网关

用法：
  fnsite run                  启动 core 与 admin（由 fpk 启停脚本调用）
  fnsite admin [--data 目录] [--addr 127.0.0.1:8787]
                              只启动控制面（--addr 仅本地调试用）
  fnsite core  [--data 目录]   只启动数据面
  fnsite version              打印版本
  fnsite doctor               打印运行环境自检信息
`)
}

// ---- 监督进程 ----

func run(ctx context.Context) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("无法定位自身可执行文件：%w", err)
	}
	backoff := time.Second
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		coreCmd := exec.Command(self, "core")
		coreCmd.Stdout, coreCmd.Stderr = os.Stdout, os.Stderr
		if err := coreCmd.Start(); err != nil {
			return fmt.Errorf("启动转发进程失败：%w", err)
		}
		// 等数据面把端口绑上再起控制面，避免 UI 打开时 core 还没就绪
		time.Sleep(800 * time.Millisecond)

		adminCmd := exec.Command(self, "admin")
		adminCmd.Stdout, adminCmd.Stderr = os.Stdout, os.Stderr
		if err := adminCmd.Start(); err != nil {
			coreCmd.Process.Kill()
			return fmt.Errorf("启动管理进程失败：%w", err)
		}

		done := make(chan error, 2)
		go func() { done <- coreCmd.Wait() }()
		go func() { done <- adminCmd.Wait() }()

		select {
		case <-ctx.Done():
			stopChildren(coreCmd, adminCmd, done)
			return nil
		case <-done:
			// 任一进程退出：另一个也停掉，退避后整体重启
			stopChildren(coreCmd, adminCmd, done)
			fmt.Fprintf(os.Stderr, "子进程退出，%s 后重启\n", backoff)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(backoff):
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
		}
	}
}

func stopChildren(coreCmd, adminCmd *exec.Cmd, done <-chan error) {
	_ = adminCmd.Process.Signal(syscall.SIGTERM)
	_ = coreCmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = coreCmd.Process.Kill()
		_ = adminCmd.Process.Kill()
	}
}

// ---- 控制面 ----

func runAdmin(ctx context.Context, args []string) error {
	fl := flag.NewFlagSet("admin", flag.ExitOnError)
	dataDir := fl.String("data", "", "数据目录（默认取 TRIM_PKGVAR，再退回 ./data）")
	addr := fl.String("addr", "", "本地调试监听地址，例如 127.0.0.1:8787")
	_ = fl.Parse(args)

	dir, err := resolveDataDir(*dataDir)
	if err != nil {
		return err
	}
	sec, err := secret.New(filepath.Join(dir, "secrets"))
	if err != nil {
		return err
	}
	st, err := store.New(dir, sec)
	if err != nil {
		return err
	}
	plat, err := platformFor(dir, *addr)
	if err != nil {
		return err
	}
	newACME := func(email string, staging bool) (*acme.Manager, error) {
		return acme.New(acme.Options{
			CertRoot:  st.CertsDir(),
			Email:     email,
			Staging:   staging,
			UserAgent: "fnsite/" + version,
			Secrets:   sec,
		})
	}
	srv, err := admin.New(admin.Config{
		Store:   st,
		Secrets: sec,
		NewACME: newACME,
		Plat:    plat,
		Core:    &core.Client{Path: coreEndpoint(dir)},
		UI:      webui.FS(),
		Version: version,
	})
	if err != nil {
		return err
	}

	ln, err := plat.Listen()
	if err != nil {
		return err
	}
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	srv.StartBackground(ctx)

	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.Serve(ln) }()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutCtx)
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// ---- 数据面 ----

func runCore(ctx context.Context, args []string) error {
	fl := flag.NewFlagSet("core", flag.ExitOnError)
	dataDir := fl.String("data", "", "数据目录（默认取 TRIM_PKGVAR，再退回 ./data）")
	_ = fl.Parse(args)

	dir, err := resolveDataDir(*dataDir)
	if err != nil {
		return err
	}
	sec, err := secret.New(filepath.Join(dir, "secrets"))
	if err != nil {
		return err
	}
	st, err := store.New(dir, sec)
	if err != nil {
		return err
	}
	return core.Run(ctx, st, coreEndpoint(dir))
}

// coreEndpoint 返回 core 的控制通道地址：生产是 unix socket，本地调试可用 TCP。
func coreEndpoint(dir string) string {
	if v := os.Getenv("FNSITE_CORE_ADDR"); v != "" {
		return v
	}
	return filepath.Join(dir, "core.sock")
}

// ---- 环境探测 ----

func resolveDataDir(flagVal string) (string, error) {
	if flagVal != "" {
		return filepath.Abs(flagVal)
	}
	if v := os.Getenv("TRIM_PKGVAR"); v != "" {
		return v, nil
	}
	return filepath.Abs("./data")
}

// platformFor 优先用 fnOS 网关实现；没有 fnOS 环境变量时退回开发实现。
func platformFor(dir, addr string) (platform.Platform, error) {
	if os.Getenv("TRIM_APPDEST") != "" {
		return fnos.New()
	}
	return dev.New(addr, dir)
}

// doctor 用于现场排障：把“我们依赖的平台事实”一次性打出来。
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
	fmt.Printf("%-22s %d\n", "uid:", os.Getuid())
}
